// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Command moodlemcp is an MCP server that gives an AI live access to one
// user's Moodle through the Moodle web service (stdio by default,
// Streamable HTTP on request).
//
//	moodlemcp [serve] [flags]   serve MCP (stdio unless --http)
//	moodlemcp check [flags]     check the site and the token, print the site and the user
//	moodlemcp version           print the version
//
// Settings come from flags, then the environment (MOODLE_URL,
// MOODLE_TOKEN, MOODLE_TOKEN_FILE, MOODLEMCP_ALLOW_WRITE, MOODLEMCP_HTTP_TOKEN), then the config
// file (os.UserConfigDir()/moodlemcp/config.json), which may name a token
// file but never holds a token. The token is never logged or printed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// env reads an environment variable.
type env func(string) string

// run is the program; it returns the exit code.
func run(ctx context.Context, args []string, getenv env, stdin io.Reader, stdout, stderr io.Writer) int {
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "version":
		_, _ = fmt.Fprintln(stdout, "moodlemcp", version)
		return 0
	case "serve", "check":
	case "help":
		usage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "moodlemcp: unknown command %q\n", cmd)
		usage(stderr)
		return 2
	}
	cfg, err := loadConfig(args, getenv, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", err)
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.logLevel()}))
	app, err := newApp(cfg, log)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", err)
		return 2
	}
	if cmd == "check" {
		return app.check(ctx, stdout, stderr)
	}
	if cfg.HTTP != "" {
		return app.serveHTTP(ctx, stderr)
	}
	return app.serveStdio(ctx, stdin, stdout)
}

func usage(w io.Writer) {
	_, _ = fmt.Fprint(w, `usage: moodlemcp [serve|check|version] [flags]

  serve     serve MCP over stdio (default) or, with --http, Streamable HTTP
  check     check the Moodle site and token; prints the site, the user and the functions
  version   print the version

Run "moodlemcp serve -h" for the flags.
`)
}

type app struct {
	cfg  *config
	log  *slog.Logger
	reg  *tools.Registry
	sess *tools.StaticSession
	pol  *tools.StaticPolicy
	mc   *moodle.Client
}

func newApp(cfg *config, log *slog.Logger) (*app, error) {
	site, err := moodle.ParseSite(cfg.Site, cfg.AllowPrivateSite)
	if err != nil {
		return nil, err
	}
	token, err := cfg.token()
	if err != nil {
		return nil, err
	}
	nopts := netguard.Options{Timeout: 20 * time.Second, MaxBytes: 10 << 20}
	if cfg.AllowPrivateSite {
		nopts.AllowHTTP = true
		nopts.AllowAddr = func(a netip.Addr) bool { return a.IsValid() }
	}
	mc := moodle.New(netguard.New(nopts))
	reg, err := tools.New(mc, tools.Options{Log: log})
	if err != nil {
		return nil, err
	}
	pol := &tools.StaticPolicy{Write: cfg.AllowWrite, Courses: cfg.Courses, Log: log}
	if cfg.RatePerMinute > 0 {
		pol.Limit = tools.NewLimiter(cfg.RatePerMinute, time.Minute)
	}
	return &app{cfg: cfg, log: log, reg: reg, mc: mc, pol: pol,
		sess: &tools.StaticSession{SiteURL: site, TokenValue: token}}, nil
}

func (a *app) options() mcpserver.Options {
	return mcpserver.Options{Name: "moodlemcp", Version: version, Log: a.log}
}

func (a *app) serveStdio(ctx context.Context, stdin io.Reader, stdout io.Writer) int {
	a.log.Info("serving MCP over stdio", "site", a.sess.SiteURL.Host, "write", a.cfg.AllowWrite)
	srv := mcpserver.NewServer(a.reg, a.sess, a.pol, a.options())
	err := srv.Run(ctx, &stdioTransport{in: stdin, out: stdout})
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		a.log.Error("stdio server stopped", "err", tools.PublicError(err))
		return 1
	}
	return 0
}

func (a *app) serveHTTP(ctx context.Context, stderr io.Writer) int {
	bearer := a.cfg.HTTPToken
	if len(bearer) < 24 {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: HTTP mode needs MOODLEMCP_HTTP_TOKEN, a bearer token of at least 24 characters (for example: openssl rand -hex 32)")
		return 2
	}
	host, _, err := net.SplitHostPort(a.cfg.HTTP)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: --http must be host:port, such as 127.0.0.1:8765")
		return 2
	}
	if ip, err := netip.ParseAddr(host); host != "localhost" && (err != nil || !ip.IsLoopback()) {
		a.log.Warn("listening beyond this computer: anyone who reaches the port and has the bearer token can use your Moodle", "addr", a.cfg.HTTP)
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpserver.HTTPHandler(a.reg, mcpserver.BearerResolver(bearer, a.sess, a.pol), a.options()))
	srv := &http.Server{Addr: a.cfg.HTTP, Handler: mux, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", a.cfg.HTTP)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: cannot listen on", a.cfg.HTTP)
		return 1
	}
	a.log.Info("serving MCP over HTTP", "url", "http://"+ln.Addr().String()+"/mcp", "site", a.sess.SiteURL.Host, "write", a.cfg.AllowWrite)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut) //nolint:contextcheck // the parent context has ended
		return 0
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return 0
		}
		a.log.Error("HTTP server stopped", "err", err)
		return 1
	}
}

func (a *app) check(ctx context.Context, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	info, err := a.mc.SiteInfo(ctx, a.sess.SiteURL, a.sess.TokenValue)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: check failed:", tools.PublicError(err))
		return 1
	}
	counts := map[moodle.Access]int{}
	for _, f := range info.Functions {
		counts[moodle.Classify(f.Name)]++
	}
	write := "off (start with --allow-write to enable)"
	if a.cfg.AllowWrite {
		write = "on: every write asks for confirmation"
	}
	clean := func(s string) string { return moodle.RedactString(s, a.sess.TokenValue) }
	_, _ = fmt.Fprintf(stdout, "Site:      %s (%s), Moodle %s\nUser:      %s (%s, id %d)\nFunctions: %d available: %d readable by the generic call, %d writable by the write tools, %d denied\nBatching:  %v\nWrites:    %s\n",
		clean(info.SiteName), a.sess.SiteURL.Host, clean(info.Release), clean(info.FullName), clean(info.Username), info.UserID,
		len(info.Functions), counts[moodle.AccessRead], counts[moodle.AccessWrite], counts[moodle.AccessDenied],
		info.Has(moodle.BatchFunction), write)
	return 0
}

// config is the resolved configuration.
type config struct {
	Site             string  `json:"site"`
	TokenFile        string  `json:"tokenFile"`
	AllowWrite       bool    `json:"allowWrite"`
	Courses          []int64 `json:"courses"`
	HTTP             string  `json:"http"`
	RatePerMinute    int     `json:"ratePerMinute"`
	AllowPrivateSite bool    `json:"allowPrivateSite"`
	LogLevel         string  `json:"logLevel"`

	tokenValue string // from MOODLE_TOKEN; never from a file setting
	HTTPToken  string `json:"-"`
}

func (c *config) logLevel() slog.Level {
	switch strings.ToLower(c.LogLevel) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

func (c *config) String() string { return "moodlemcp config for " + c.Site }

// GoString keeps the tokens out of %#v.
func (c *config) GoString() string { return c.String() }

// courseList is the --courses flag.
type courseList []int64

func (l *courseList) String() string { return fmt.Sprint([]int64(*l)) }

func (l *courseList) Set(v string) error {
	for part := range strings.SplitSeq(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id < 1 {
			return errCourseIDs
		}
		*l = append(*l, id)
	}
	if len(*l) == 0 {
		return errNoCourses
	}
	return nil
}

var (
	errCourseIDs = errors.New("course ids are positive whole numbers, such as --courses 12,345")
	errNoCourses = errors.New("the course list is empty: name at least one course id, or leave the courses setting out for every course")
)

// checkCourses refuses a set but empty or invalid course restriction from
// the config file: an empty list would otherwise mean every course.
func checkCourses(ids []int64) error {
	if len(ids) == 0 {
		return errNoCourses
	}
	for _, id := range ids {
		if id < 1 {
			return errCourseIDs
		}
	}
	return nil
}

// loadConfig reads flags, then the environment, then the config file.
func loadConfig(args []string, getenv env, stderr io.Writer) (*config, error) {
	fs := flag.NewFlagSet("moodlemcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		site       = fs.String("site", "", "Moodle site URL, such as https://moodle.example.org (env MOODLE_URL)")
		tokenFile  = fs.String("token-file", "", "file holding the Moodle token, readable by you only (env MOODLE_TOKEN_FILE; or MOODLE_TOKEN)")
		allowWrite = fs.Bool("allow-write", false, "offer the write tools; each write still needs a confirmation (env MOODLEMCP_ALLOW_WRITE)")
		httpAddr   = fs.String("http", "", "serve Streamable HTTP on this address, such as 127.0.0.1:8765, instead of stdio (needs MOODLEMCP_HTTP_TOKEN)")
		rate       = fs.Int("rate", 0, "most tool calls per minute (default 60; config ratePerMinute)")
		private    = fs.Bool("allow-private-site", false, "allow a Moodle on plain http or a private address (a local test site only)")
		cfgPath    = fs.String("config", "", "config file (default: the user config dir's moodlemcp/config.json)")
		logLevel   = fs.String("log-level", "", "debug, info, warn or error (stderr)")
		courses    courseList
	)
	fs.Var(&courses, "courses", "only these Moodle course ids, comma-separated (turns the generic read-only call off)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	c := &config{}
	path, explicit := *cfgPath, *cfgPath != ""
	if !explicit {
		if dir, err := os.UserConfigDir(); err == nil {
			path = dir + string(os.PathSeparator) + "moodlemcp" + string(os.PathSeparator) + "config.json"
		}
	}
	if path != "" {
		if err := readConfigFile(path, c); err != nil && (explicit || !absent(err)) {
			return nil, err
		}
	}
	// The environment overrides the file; flags override both.
	if v := getenv("MOODLE_URL"); v != "" {
		c.Site = v
	}
	if v := getenv("MOODLE_TOKEN_FILE"); v != "" {
		c.TokenFile = v
	}
	switch strings.ToLower(strings.TrimSpace(getenv("MOODLEMCP_ALLOW_WRITE"))) {
	case "1", "true", "yes", "on":
		c.AllowWrite = true
	case "0", "false", "no", "off":
		c.AllowWrite = false
	}
	c.tokenValue = strings.TrimSpace(getenv("MOODLE_TOKEN"))
	c.HTTPToken = strings.TrimSpace(getenv("MOODLEMCP_HTTP_TOKEN"))
	if set["site"] {
		c.Site = *site
	}
	if set["token-file"] {
		c.TokenFile, c.tokenValue = *tokenFile, ""
	}
	if set["allow-write"] {
		c.AllowWrite = *allowWrite
	}
	if set["http"] {
		c.HTTP = *httpAddr
	}
	if set["rate"] {
		c.RatePerMinute = *rate
	}
	if set["allow-private-site"] {
		c.AllowPrivateSite = *private
	}
	if set["log-level"] {
		c.LogLevel = *logLevel
	}
	if set["courses"] {
		c.Courses = slices.Clone(courses)
	}
	if c.RatePerMinute == 0 {
		c.RatePerMinute = 60
	}
	if c.Site == "" {
		return nil, errors.New("no Moodle site: pass --site, set MOODLE_URL or put \"site\" in the config file")
	}
	return c, nil
}
