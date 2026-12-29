// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Command moodlemcp is an MCP server that gives an AI live access to one
// user's Moodle through the Moodle web service (stdio by default,
// Streamable HTTP on request).
//
//	moodlemcp [serve] [flags]   serve MCP (stdio unless --http)
//	moodlemcp check [flags]     check the site and the token, print the site and the user
//	moodlemcp download --to DIR save course files into a folder
//	moodlemcp login [flags]     ask Moodle for a token with your password and store it
//	moodlemcp login --browser   sign in in the browser (single sign-on), paste the app link
//	moodlemcp token set|status|delete [flags]
//	                            store, show the source of or remove the token
//	moodlemcp tools             list the tools and their groups
//	moodlemcp version           print the version
//
// Settings come from flags, then the environment (MOODLE_URL,
// MOODLE_TOKEN, MOODLE_TOKEN_FILE, MOODLEMCP_ALLOW_WRITE, MOODLEMCP_HTTP_TOKEN,
// MOODLEMCP_TOOLS, MOODLEMCP_DENY_TOOLS, MOODLEMCP_DATA_DIR), then the config file
// (os.UserConfigDir()/moodlemcp/config.json), which may name a token file
// but never holds a token. Without a token setting the token comes from
// the keyring or the default token file (tokenstore.go). The token is
// never logged or printed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	// The binary carries the time zone database: user zones work on
	// systems without one (Windows, minimal containers). The tools package
	// leaves this to its host.
	_ "time/tzdata"

	"github.com/isg0/moodlemcp/drift"
	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// errNoSite is a run with no site setting, no last site it may use
// (lastsite.go) and none detectSite found.
var errNoSite = errors.New("no Moodle site: pass --site, set MOODLE_URL or put \"site\" in the config file")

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
	case "tools":
		return listTools(stdout)
	case "login":
		return loginCommand(ctx, args, getenv, stdin, stdout, stderr)
	case "token":
		return tokenCommand(ctx, args, getenv, stdin, stdout, stderr)
	case "download":
		return downloadCommand(ctx, args, getenv, stdout, stderr)
	case "graph":
		return graphCommand(ctx, args, getenv, stdout, stderr)
	case "handle-url":
		// Hidden: the desktop runs it for a click on a moodlemcp:// link.
		return handleURLCommand(ctx, args, getenv, stdout, stderr)
	case "help":
		usage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "moodlemcp: unknown command %q (run \"moodlemcp help\")\n", cmd)
		return 2
	}
	releases := false
	var extra func(*flag.FlagSet)
	if cmd == "check" {
		extra = func(fs *flag.FlagSet) { fs.BoolVar(&releases, "releases", false, "") }
	}
	cfg, err := loadConfigWith(ctx, args, getenv, extra)
	if errors.Is(err, errNoSite) && cmd == "serve" && cfg.HTTP == "" {
		// moodle_login names the site (signin.go).
		err = nil
	}
	if errors.Is(err, flag.ErrHelp) {
		usage(stdout)
		return 0
	}
	var perr *parseError
	if errors.As(err, &perr) {
		_, _ = fmt.Fprintf(stderr, "moodlemcp: %v (run \"moodlemcp help\")\n", perr.err)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", err)
		return 2
	}
	// Serving over stdio, the server starts without a token too and
	// offers moodle_login (signin.go): the browser is the local user's.
	cfg.signIn = cmd == "serve" && cfg.HTTP == ""
	cfg.desk = newDesktop(getenv)
	if note := cfg.saveDetectedSite(); note != "" {
		_, _ = fmt.Fprintln(stderr, note)
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.logLevel()}))
	app, err := newApp(ctx, cfg, log)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", err)
		return 2
	}
	if cmd == "check" {
		code := app.check(ctx, stdout, stderr, releases)
		app.drift.Flush()
		return code
	}
	if cfg.HTTP != "" {
		return app.serveHTTP(ctx, stderr)
	}
	return app.serveStdio(ctx, stdin, stdout)
}

// usage is the one help screen: "moodlemcp help", --help and -h.
func usage(w io.Writer) {
	_, _ = fmt.Fprintf(w, `usage: moodlemcp [serve|check|download|graph|login|token|tools|version|help] [flags]

Commands:
  serve     serve MCP over stdio (the default) or, with --http, Streamable HTTP
  check     check the Moodle site and the token; prints the site, the user, the functions
            and where the token came from; after an update of the site, what it changed;
            --releases asks GitHub for Moodle's releases and compares them with the site's
  download  save course files into a folder: --to DIR (else the data folder's downloads
            folder), --dry-run, and the selection --course ID, --term, --term-from,
            --term-to, --semester, --teacher, --subject, --kinds sheet,solution,script,slides,other,
            --sections 1,3,"week 2", --due week, --since YYYY-MM-DD, --into SUBFOLDER.
            Fetches only new or changed files and never overwrites a file you changed;
            writes <file>.md text beside PDF, pptx and docx files (--no-markdown: not)
  graph sync
            read courses into the course graph in the data folder (graph/moodle.db):
            --course ID, --term, --term-from, --term-to, --semester, --teacher,
            --no-outlines (skip the files' headings). What Moodle no longer has turns stale
  graph export
            write the graph into the data folder's graph/export: --format
            obsidian,graphml,cytoscape,mermaid (default all), --course ID, --stale.
            Never overwrites a file you changed
  login     ask Moodle for a token with your user name and password (asked, not shown,
            never stored) and store the token; flags --username, --store keyring|file, --force
  login --browser
            for sites with single sign-on (Shibboleth, SAML, Microsoft): opens Moodle's
            sign-in page in your browser (--no-open: only prints its address); sign in as
            the Moodle app does. On Linux, the BSDs and Windows moodlemcp registers itself for
            moodlemcp:// links (once; it says so), so the link Moodle's page then opens
            comes back to the login by itself; on macOS, or when the site sends the link
            to its own app, copy the address of that link and paste it (not shown). The
            token in it is stored the same way. --paste: register no handler and only
            take the pasted link (on a shared machine). Moodle's own errors (web services
            or the app service off, an account that may not have a token) show on that page
  login --unregister
            remove the moodlemcp:// link handler again
  token set     read a token from stdin (not shown) and store it; --store keyring|file;
                --force replaces a token file that holds another site's token
  token status  list where a token may come from and which one is used (never the token)
  token delete  remove the stored token; --store keyring|file|all (default all)
  tools     list the tools and their groups (for --tools and --deny-tools)
  version   print the version
  help      print this help

The token comes from the first of: --token-file, MOODLE_TOKEN, MOODLE_TOKEN_FILE,
the config file's tokenFile, the keyring (Linux: secret-tool; macOS: Keychain;
not on Windows), the default token file %s
(it names the site it was stored for and is used for that site only).

Flags (serve, check, download, graph, login and token):
`, tokenPathText())
	fs := flag.NewFlagSet("moodlemcp", flag.ContinueOnError)
	defineFlags(fs)
	fs.SetOutput(w)
	fs.PrintDefaults()
	_, _ = fmt.Fprintf(w, `
Environment (flags win over the environment, the environment over the config file):
  MOODLE_URL             the Moodle site URL (plugin: the Moodle site URL setting)
  MOODLE_TOKEN           the Moodle token (plugin: the Moodle token setting)
  MOODLE_TOKEN_FILE      a file that holds the token, readable only by you (plugin: the Moodle token file setting)
  MOODLEMCP_ALLOW_WRITE  true or false: offer the write tools (plugin: the Allow writes setting)
  MOODLEMCP_HTTP_TOKEN   the bearer token clients must send in HTTP mode (at least %d characters)
  MOODLEMCP_TOOLS        offer only these tools or groups, comma-separated (plugin: the Tools setting)
  MOODLEMCP_DENY_TOOLS   never offer these tools or groups; adds to --deny-tools and denyTools (plugin: the Denied tools setting)
  MOODLEMCP_DATA_DIR     the folder moodlemcp writes to without asking (moodle_download, the course graph; stdio only)
  MOODLEMCP_ACCOUNT      a name for a further login, such as tutor, with its own config file, token file and keyring entries (plugin: the Account setting)

Config file: %s
  JSON with the keys site, tokenFile, allowWrite, courses, http, allowRemote,
  ratePerMinute, allowPrivateSite, logLevel, tools, denyTools and dataDir. It
  never holds a token.
`, minBearer, configPathText())
}

// configPathText is the default config file path for the help screen.
func configPathText() string {
	if p := defaultConfigPath(); p != "" {
		return p
	}
	return "moodlemcp/config.json in the user config directory"
}

// defaultConfigPath is os.UserConfigDir()/moodlemcp/config.json, or "".
func defaultConfigPath() string {
	return configPathFor("")
}

// configPathFor is the config file of an account: config.json in
// accountDir, or "".
func configPathFor(account string) string {
	if dir := accountDir(account); dir != "" {
		return filepath.Join(dir, "config.json")
	}
	return ""
}

// accountDir is the folder of an account's config file and default token
// file: os.UserConfigDir()/moodlemcp for the default account,
// os.UserConfigDir()/moodlemcp/accounts/<name> for a named one; "" when
// there is no user config directory.
func accountDir(account string) string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	if account == "" {
		return filepath.Join(dir, "moodlemcp")
	}
	return filepath.Join(dir, "moodlemcp", "accounts", account)
}

// accountRE is an account name: a lowercase letter or digit, then up to
// 31 lowercase letters, digits, - or _. It becomes a folder name and part
// of the keyring's service name, so nothing else is allowed; lowercase
// only, so that two names never share a folder on a file system that
// ignores case (macOS, Windows).
var accountRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// windowsNames are the device names Windows reserves as file names.
var windowsNames = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)

// accountName is the account for messages: its name, or "default".
func (c *config) accountName() string {
	if c.account == "" {
		return "default"
	}
	return c.account
}

// checkAccount checks an account name ("" is the default account).
func checkAccount(name string) error {
	switch {
	case name == "":
		return nil
	case !accountRE.MatchString(name):
		return fmt.Errorf("the account name %q may hold only lowercase letters, digits, - and _ (at most 32, starting with a letter or digit)", name)
	case windowsNames.MatchString(name):
		return fmt.Errorf("the account name %q is a name Windows reserves for a device: pick another", name)
	}
	return nil
}

type app struct {
	cfg  *config
	log  *slog.Logger
	reg  *tools.Registry
	sess *hostSession
	pol  *filteredPolicy
	mc   *moodle.Client
	// tokenSource names where the token came from (never the token).
	tokenSource string
	// dataDir is the data folder in use as an absolute path ("" none).
	dataDir string
	// drift notices what updates of the site change (drift.go).
	drift *drift.Watch
	// bg is the background work of rememberStart.
	bg sync.WaitGroup
}

// apiLimits are o with the time and size limits of a web service call.
func apiLimits(o netguard.Options) netguard.Options {
	o.Timeout, o.MaxBytes = 20*time.Second, 10<<20
	return o
}

// fileLimits are o with the limits of a download to disk: at least the
// default time, more when download asks for it, and a size cap above the
// largest file.
func fileLimits(o netguard.Options, download time.Duration) netguard.Options {
	o.Timeout = max(download, tools.DefaultDownloadTimeout)
	o.MaxBytes = tools.DefaultDownloadFileBytes + 1<<20
	return o
}

func newApp(ctx context.Context, cfg *config, log *slog.Logger) (*app, error) {
	var site *url.URL
	if cfg.Site != "" || !cfg.signIn {
		var err error
		site, err = moodle.ParseSite(cfg.Site, cfg.AllowPrivateSite)
		if err != nil {
			return nil, withHint(err, cfg.hint(cfg.siteFromEnv, pluginSite))
		}
	}
	sess := &hostSession{site: site}
	if site == nil {
		log.WarnContext(ctx, "no Moodle site yet: moodle_login takes the address and signs in")
		if why := cfg.noSiteWhy(); why != "" {
			log.WarnContext(ctx, "the last site is not used", "why", why)
		}
	}
	tctx, cancel := context.WithTimeout(ctx, keyringStartTimeout)
	token, source, err := cfg.tokenWithSource(tctx)
	cancel()
	if err != nil {
		if !cfg.signIn {
			return nil, err
		}
		// No token yet (or none that can be read): the tools say to sign
		// in, and moodle_login does it.
		log.WarnContext(ctx, "no Moodle token yet: moodle_login signs in", "why", err.Error())
		token, source = "", ""
	}
	if site == nil {
		// A token without a site goes nowhere: the tools say to sign in.
		token, source = "", ""
	}
	if runtime.GOOS == "windows" && cfg.tokenValue == "" {
		log.WarnContext(ctx, "on Windows the token file's permissions and owner are not checked: keep it in your own profile folder")
	}
	nopts := apiLimits(netOptionsFor(sess.Site, cfg.AllowPrivateSite, nil))
	watch := cfg.driftWatch()
	opts := tools.Options{Log: log, MaxOutputBytes: cfg.MaxOutput, Drift: watch}
	if cfg.signIn {
		opts.NoTokenHint = noTokenHintFor(cfg.account)
	}
	mc := moodle.New(netguard.New(nopts))
	dataDir := ""
	if cfg.DataDir != "" && cfg.HTTP != "" {
		// The folder is the local user's: an HTTP client never gets it.
		log.WarnContext(ctx, "the data folder is not used in HTTP mode: moodle_download and the graph tools are offered over stdio only")
	}
	if cfg.HTTP == "" {
		// Over stdio the one user sits at the client: moodle_download may
		// save into a folder that user approves there, and without asking
		// into the data folder when one is set.
		opts.FolderApproval, opts.DownloadTimeout = true, cfg.downloadTimeout
		if cfg.DataDir != "" {
			dir, err := dataFolder(cfg.DataDir)
			switch {
			case err == nil:
				dataDir = dir
				opts.DataDir, opts.DownloadFolder = dir, cfg.downloadFolder
			case cfg.signIn && cfg.dataDirFromFile:
				// An earlier start may have saved the folder
				// (rememberStart): one that is gone since, such as on a
				// drive that is not mounted, does not stop the server.
				log.WarnContext(ctx, "starting without the config file's data folder", "why", err.Error())
			default:
				return nil, err
			}
		}
		// Downloads to disk stream through a client of their own.
		fopts := fileLimits(netOptionsFor(sess.Site, cfg.AllowPrivateSite, nil), cfg.downloadTimeout)
		mc = moodle.NewWithFiles(netguard.New(nopts), netguard.New(fopts))
	}
	reg, err := tools.New(mc, opts)
	if err != nil {
		return nil, err
	}
	sess.set(token, source)
	if cfg.signIn {
		si := &signIn{cfg: cfg, log: log, sess: sess, ctx: ctx, desk: cfg.desk, wait: browserClickWait}
		if err := reg.Add(si.loginTool()); err != nil {
			return nil, err
		}
	}
	if err := cfg.Tools.check(reg, cfg.toolSources, cfg.plugin); err != nil {
		return nil, err
	}
	static := &tools.StaticPolicy{Write: cfg.AllowWrite, Courses: cfg.Courses, Log: log}
	if cfg.RatePerMinute > 0 {
		static.Limit = tools.NewLimiter(cfg.RatePerMinute, time.Minute)
	}
	pol := &filteredPolicy{StaticPolicy: static, filter: cfg.Tools}
	return &app{cfg: cfg, log: log, reg: reg, mc: mc, pol: pol, tokenSource: source, sess: sess, dataDir: dataDir, drift: watch}, nil
}

// rememberStart saves the data folder the server started with in the
// account's config file (rememberSettings) and its site next to it as the
// last site (lastsite.go), so that a later start whose settings arrive
// empty still has them. A config file that names a site keeps it, and
// then no last site is needed. Both passed their
// checks in newApp. The data folder is saved at once; the site only once
// it answered like a Moodle (isMoodle), in the background, so a slow or
// unreachable site never holds up the start. a.bg waits for it. What the
// config file gave is not written back: the folder is saved as an
// absolute path, since the next start may run in another directory, and
// that must not rewrite the user's own "~/Uni".
func (a *app) rememberStart(ctx context.Context) {
	if !a.cfg.dataDirFromFile {
		a.remember(ctx, setting{"dataDir", a.dataDir})
	}
	site := a.sess.Site()
	if site == nil || a.cfg.fileSite != "" || a.cfg.siteSaved() {
		return
	}
	// A copy: a sign-in may set the site in a.cfg meanwhile.
	cfg := *a.cfg
	a.bg.Go(func() {
		if !isMoodle(ctx, &cfg, site) {
			return
		}
		switch saved, err := cfg.saveLastSite(cfg.Site); {
		case err != nil:
			a.log.WarnContext(ctx, "the site is not saved for later starts", "err", err.Error())
		case saved:
			a.log.InfoContext(ctx, "saved the site for starts whose settings arrive empty", "file", cfg.lastSitePath())
		}
	})
}

// rememberGrace is how long the end of a stdio run waits for the site's
// answer (rememberStart): enough for a run that ends at once to save its
// site, short enough that a client never waits for a site that hangs.
const rememberGrace = 2 * time.Second

// remember saves settings in the config file and logs what it saved.
func (a *app) remember(ctx context.Context, ss ...setting) {
	saved, err := rememberSettings(a.cfg.cfgPath, ss...)
	switch {
	case err != nil:
		a.log.WarnContext(ctx, "the settings are not saved in the config file", "err", err.Error())
	case len(saved) > 0:
		a.log.InfoContext(ctx, "saved settings in the config file for starts whose settings arrive empty", "keys", strings.Join(saved, ","), "file", a.cfg.cfgPath)
	}
}

func (a *app) options() mcpserver.Options {
	return mcpserver.Options{Name: "moodlemcp", Version: version, Log: a.log, Instructions: instructionsFor(a.cfg.account)}
}

// instructionsFor are the server instructions of an account: the default
// ones, and for a named account a note that tells this server apart from
// the user's other moodlemcp servers ("" keeps the default).
func instructionsFor(account string) string {
	if account == "" {
		return ""
	}
	return mcpserver.DefaultInstructions + " This server signs in as the user's Moodle account \"" + account +
		"\"; another moodlemcp server may serve another account, even on the same Moodle. Use the server of the account the user means, " +
		"and ask when that is unclear."
}

func (a *app) serveStdio(ctx context.Context, stdin io.Reader, stdout io.Writer) int {
	a.log.InfoContext(ctx, "serving MCP over stdio", "site", a.sess.ID(), "account", a.cfg.accountName(), "write", a.cfg.AllowWrite)
	bg, cancel := context.WithCancel(ctx)
	a.rememberStart(bg)
	defer func() {
		grace := time.AfterFunc(rememberGrace, cancel)
		a.bg.Wait()
		a.drift.Flush()
		grace.Stop()
		cancel()
	}()
	srv := mcpserver.NewServerContext(ctx, a.reg, a.sess, a.pol, a.options())
	err := srv.Run(ctx, &stdioTransport{in: stdin, out: stdout})
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		a.log.ErrorContext(ctx, "stdio server stopped", "err", tools.PublicError(err))
		return 1
	}
	return 0
}

// newHTTPServer is a server with every time limit set: net/http has none
// of its own, and a client that stalls would hold its connection for good.
func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute}
}

func (a *app) serveHTTP(ctx context.Context, stderr io.Writer) int {
	defer a.drift.Flush()
	bearer := a.cfg.HTTPToken
	if len(bearer) < minBearer {
		_, _ = fmt.Fprintf(stderr, "moodlemcp: HTTP mode needs MOODLEMCP_HTTP_TOKEN, a bearer token of at least %d characters (for example: openssl rand -hex 32)\n", minBearer)
		return 2
	}
	host, _, err := net.SplitHostPort(a.cfg.HTTP)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: --http must be host:port, such as 127.0.0.1:8765")
		return 2
	}
	if !loopbackHost(host) {
		if !a.cfg.AllowRemote {
			_, _ = fmt.Fprintln(stderr, "moodlemcp: --http on an address other computers can reach needs --allow-remote; use 127.0.0.1:port to stay on this computer")
			return 2
		}
		a.log.WarnContext(ctx, remoteWarning, "addr", a.cfg.HTTP)
	}
	opts := a.options()
	opts.AllowedHosts = hostAllowlist(a.cfg.HTTP, a.cfg.AllowedHosts)
	opts.HostHint = hostHint
	opts.FixedCaller = true // one bearer token, one session, a StaticPolicy
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpserver.HTTPHandler(a.reg, mcpserver.BearerResolver(bearer, a.sess, a.pol), opts))
	srv := newHTTPServer(a.cfg.HTTP, mux)
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", a.cfg.HTTP)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: cannot listen on", a.cfg.HTTP)
		return 1
	}
	a.log.InfoContext(ctx, "serving MCP over HTTP", "url", "http://"+ln.Addr().String()+"/mcp", "site", a.sess.ID(), "account", a.cfg.accountName(), "write", a.cfg.AllowWrite)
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
		a.log.ErrorContext(ctx, "HTTP server stopped", "err", err)
		return 1
	}
}

// remoteWarning is logged when --http listens beyond this computer.
const remoteWarning = "listening beyond this computer over plain HTTP: the bearer token and your Moodle data cross " +
	"the network in cleartext, and anyone who reaches the port with the bearer token can use your Moodle; put TLS " +
	"in front (a reverse proxy that terminates HTTPS)"

// hostHint is added to the HTTP server's refusal of an unknown Host header.
const hostHint = "start moodlemcp with --allowed-host <name> to answer to another host name"

// hostAllowlist is allowedHosts plus the --allowed-host names. Names
// given for a wildcard bind make it a list too (with the loopback names).
func hostAllowlist(addr string, extra []string) []string {
	out := allowedHosts(addr)
	if len(extra) == 0 {
		return out
	}
	if out == nil {
		out = append(slices.Clone(extra), "localhost", "127.0.0.1", "::1")
	} else {
		out = append(out, extra...)
	}
	var uniq []string
	for _, h := range out {
		if !slices.Contains(uniq, h) {
			uniq = append(uniq, h)
		}
	}
	return uniq
}

// hostList is the repeatable --allowed-host flag.
type hostList []string

func (l *hostList) String() string { return strings.Join(*l, ",") }

func (l *hostList) Set(v string) error {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(v), "[]"))
	if !reHostName.MatchString(h) {
		if _, err := netip.ParseAddr(h); err != nil {
			return errHostName
		}
	}
	*l = append(*l, h)
	return nil
}

var (
	reHostName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	errHostName = errors.New("--allowed-host takes a host name or IP address without scheme or port, such as mcp.example.org")
)

// loopbackHost tells a host that only this computer reaches.
func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// allowedHosts are the Host headers the HTTP server answers to: the bind
// host and the loopback names, against DNS rebinding. A wildcard bind
// (only with --allow-remote) has no fixed name, so no list.
func allowedHosts(addr string) []string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsUnspecified() {
		return nil
	}
	out := []string{strings.ToLower(host)}
	for _, h := range []string{"localhost", "127.0.0.1", "::1"} {
		if !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

func (a *app) check(ctx context.Context, stdout, stderr io.Writer, releases bool) int {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	info, err := a.mc.SiteInfo(ctx, a.sess.Site(), a.sess.token())
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: check failed:", tools.PublicError(err))
		return 1
	}
	counts := map[moodle.Access]int{}
	for _, f := range info.Functions {
		counts[moodle.Classify(f.Name)]++
	}
	write := "off (turn on with --allow-write, MOODLEMCP_ALLOW_WRITE=true or the plugin's Allow writes setting)"
	if a.cfg.AllowWrite {
		write = "on: every write asks for confirmation"
	}
	batching := "on"
	if !info.Has(moodle.BatchFunction) {
		batching = "off (slower)"
	}
	clean := func(s string) string { return moodle.RedactString(s, a.sess.token()) }
	data := "none: moodle_download asks the user to approve each folder (stdio only); --data-dir DIR or MOODLEMCP_DATA_DIR saves into DIR/downloads without asking"
	if a.cfg.DataDir != "" {
		data = a.cfg.DataDir + " (moodle_download saves course files into its downloads folder, the course graph lives in its graph folder; stdio only)"
	}
	_, _ = fmt.Fprintf(stdout, "Site:      %s (%s), Moodle %s\nSupport:   %s\nUser:      %s (%s, id %d)\nFunctions: %d available: %d readable by the generic call, %d writable by the write tools, %d denied\nBatching:  %s\nWrites:    %s\nData:      %s\nToken:     %s\n",
		clean(info.SiteName), a.sess.ID(), clean(info.Release), clean(moodle.SupportText(info.Release)),
		clean(info.FullName), clean(info.Username), info.UserID,
		len(info.Functions), counts[moodle.AccessRead], counts[moodle.AccessWrite], counts[moodle.AccessDenied],
		batching, write, data, a.tokenSource)
	a.printDrift(stdout, info)
	if releases {
		printReleases(ctx, stdout, netguard.New(netguard.Options{Timeout: 10 * time.Second, MaxBytes: 4 << 20}), moodle.ReleasesURL, info.Release)
	}
	missing := map[string][]string{}
	for _, t := range a.reg.AllowedContext(ctx, a.pol) {
		for _, f := range t.Functions {
			if info.Has(f) || slices.Contains(missing[f], t.Name) {
				continue
			}
			if alt := moodle.Fallback(f); alt != "" && info.Has(alt) {
				continue // the tools use the older function instead
			}
			missing[f] = append(missing[f], t.Name)
		}
	}
	for _, f := range slices.Sorted(maps.Keys(missing)) {
		// The zone reads: every tool with times still answers.
		switch f {
		case moodle.FnUserByField:
			_, _ = fmt.Fprintf(stdout, "Missing:   %s (the token cannot call it; times are in the site's time zone or UTC, not the user's own)\n", f)
			continue
		case moodle.FnMobileConfig:
			_, _ = fmt.Fprintf(stdout, "Missing:   %s (the token cannot call it; times are in the profile's time zone, or UTC; a zone the site forces is not seen)\n", f)
			continue
		}
		_, _ = fmt.Fprintf(stdout, "Missing:   %s (the token cannot call it; %s answer with less or not at all)\n", f, strings.Join(missing[f], ", "))
	}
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
	AllowRemote      bool    `json:"allowRemote"`
	LogLevel         string  `json:"logLevel"`
	// DataDir is the folder moodlemcp writes to without asking
	// (--data-dir, MOODLEMCP_DATA_DIR, dataDir): moodle_download saves
	// into its downloads folder. Over stdio only.
	DataDir string `json:"dataDir"`
	// downloadFolder and downloadTimeout: the download command's own
	// (see tools.Options); empty and 0 take the registry's defaults.
	downloadFolder  string
	downloadTimeout time.Duration
	// MaxOutput caps one tool answer in bytes (0: the registry's default).
	MaxOutput int `json:"-"`

	// AllowedHosts are the --allowed-host names.
	AllowedHosts []string `json:"-"`

	// Tools narrows the offered tools (--tools, --deny-tools);
	// toolSources are the lists it was made of, each with the setting it
	// came from, for errors.
	Tools         toolFilter `json:"-"`
	ToolNames     []string   `json:"tools"`
	DenyToolNames []string   `json:"denyTools"`
	toolSources   []toolSource

	tokenValue string // from MOODLE_TOKEN; never from a file setting
	HTTPToken  string `json:"-"`

	// plugin: run by the Claude Code plugin (CLAUDE_PLUGIN_ROOT set);
	// *FromEnv: the value came from the environment the plugin sets.
	plugin, siteFromEnv, tokenFileFromEnv bool
	// tokenFileFrom names the setting TokenFile came from; searchPath is
	// the run's PATH, where the keyring tool is looked for; busAddr and
	// runtimeDir tell whether there is a session bus for the keyring.
	tokenFileFrom, searchPath, busAddr, runtimeDir string
	// tokenGiven names every token setting the run was given, also one
	// that another setting overrides (token status shows those).
	tokenGiven []string
	// force: token set and login may replace a token file of another
	// site (--force).
	force bool
	// cfgPath is the config file this run reads (it may not exist yet).
	cfgPath string
	// fileSite is "site" as the config file has it; dataDirFromFile:
	// DataDir is the file's, no setting's.
	fileSite        string
	dataDirFromFile bool
	// account names the login this run uses when there are several
	// (--account, MOODLEMCP_ACCOUNT; "" is the default one): it picks the
	// config file, the default token file and the keyring entries
	// (accountDir).
	account string
	// signIn: serving over stdio, where a missing token does not stop the
	// start and moodle_login is offered; desk is its browser and link
	// handler.
	signIn bool
	desk   desktop
	// siteFrom names where detectSite found the site ("" when it was set).
	siteFrom string
}

func (c *config) logLevel() slog.Level {
	l, _ := parseLevel(c.LogLevel)
	return l
}

// parseLevel reads a log level: debug, info, warn or error ("" is info).
func parseLevel(s string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, true
	case "", "info":
		return slog.LevelInfo, true
	case "warn":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	}
	return slog.LevelInfo, false
}

// minMaxOutput is the smallest --max-output: below it most answers would
// be cut.
const minMaxOutput = 10_000

// minBearer is the shortest bearer token HTTP mode accepts.
const minBearer = mcpserver.MinBearerLength

// netOptions are the network guards for the site. Without allowPrivate
// they are netguard's defaults (https, public addresses). With it
// (--allow-private-site, a local test site) the site's own addresses may
// be private, as its name resolves when the client dials (or its IP
// literal); every other address must still be public, so a redirect or a
// second name never reaches a cloud metadata service or the local
// network. Plain http is allowed only for an http:// site, and then only
// to the site's own non-public addresses. lookup resolves names (nil: the
// system resolver).
func netOptions(site *url.URL, allowPrivate bool, lookup func(context.Context, string) ([]netip.Addr, error)) netguard.Options {
	return netOptionsFor(func() *url.URL { return site }, allowPrivate, lookup)
}

// netOptionsFor is netOptions for a site read at each request, nil until
// moodle_login names one (a server started without a site). Until then
// only public addresses are allowed, and plain http only when the site
// may still turn out to use it.
func netOptionsFor(site func() *url.URL, allowPrivate bool, lookup func(context.Context, string) ([]netip.Addr, error)) netguard.Options {
	if !allowPrivate {
		return netguard.Options{}
	}
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	hostOf := func() string {
		if u := site(); u != nil {
			return strings.Trim(u.Hostname(), "[]")
		}
		return ""
	}
	var mu sync.Mutex
	siteAddrs := map[netip.Addr]bool{}
	isSite := func(a netip.Addr) bool {
		if ip, err := netip.ParseAddr(hostOf()); err == nil && ip.Unmap() == a.Unmap() {
			return true
		}
		mu.Lock()
		defer mu.Unlock()
		return siteAddrs[a.Unmap()]
	}
	start := site()
	return netguard.Options{
		AllowHTTP: start == nil || start.Scheme == "http",
		LookupIP: func(ctx context.Context, name string) ([]netip.Addr, error) {
			addrs, err := lookup(ctx, name)
			if h := hostOf(); err == nil && h != "" && strings.EqualFold(name, h) {
				mu.Lock()
				for _, a := range addrs {
					siteAddrs[a.Unmap()] = true
				}
				mu.Unlock()
			}
			return addrs, err
		},
		AllowAddr: func(a netip.Addr) bool {
			u := site()
			switch {
			case u == nil:
				return netguard.PublicAddr(a)
			case u.Scheme == "http":
				return isSite(a) && !netguard.PublicAddr(a)
			}
			return netguard.PublicAddr(a) || isSite(a)
		},
	}
}

// hint is a plugin setting's name for an error, only when moodlemcp runs
// from the Claude Code plugin (CLAUDE_PLUGIN_ROOT) and the value came
// from the plugin's environment (fromEnv), or is missing everywhere.
func (c *config) hint(fromEnv bool, setting string) string {
	if c.plugin && fromEnv {
		return setting
	}
	return ""
}

// withHint adds a plugin hint to an error ("" adds nothing).
func withHint(err error, hint string) error {
	if hint == "" {
		return err
	}
	return fmt.Errorf("%w %s", err, hint)
}

// The plugin settings named in startup errors.
const (
	pluginSite       = "(plugin: the Moodle site URL setting)"
	pluginNoSite     = "(plugin: fill in the Moodle site URL setting, or run \"moodlemcp login --site URL\" once, which saves the site for every run)"
	pluginToken      = "(plugin: the Moodle token setting)"      //nolint:gosec // a setting's name, not a credential
	pluginTokenFile  = "(plugin: the Moodle token file setting)" //nolint:gosec // a setting's name, not a credential
	pluginAllowWrite = "(plugin: the Allow writes setting)"
	pluginAccount    = "(plugin: the Account setting)"
)

// parseError is a command-line error; run adds a pointer to the help.
type parseError struct{ err error }

func (e *parseError) Error() string { return e.err.Error() }
func (e *parseError) Unwrap() error { return e.err }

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

// flagValues are the command-line flags.
type flagValues struct {
	site, tokenFile, httpAddr, cfgPath, logLevel, dataDir, account *string
	allowWrite, private, remote                                    *bool
	rate, maxOutput                                                *int
	courses                                                        courseList
	hosts                                                          hostList
	tools, denyTools                                               toolList
}

func defineFlags(fs *flag.FlagSet) *flagValues {
	v := &flagValues{
		site:       fs.String("site", "", "Moodle site URL, such as https://moodle.example.org (env MOODLE_URL)"),
		tokenFile:  fs.String("token-file", "", "file holding the Moodle token, readable by you only (env MOODLE_TOKEN_FILE; or MOODLE_TOKEN)"),
		allowWrite: fs.Bool("allow-write", false, "offer the write tools; each write still needs a confirmation (env MOODLEMCP_ALLOW_WRITE)"),
		httpAddr:   fs.String("http", "", "serve Streamable HTTP on this address, such as 127.0.0.1:8765, instead of stdio (needs MOODLEMCP_HTTP_TOKEN)"),
		rate:       fs.Int("rate", 0, "most tool calls per minute, at least 1 (default 60; config ratePerMinute)"),
		private:    fs.Bool("allow-private-site", false, "allow a Moodle on plain http or a private address (a local test site only)"),
		remote:     fs.Bool("allow-remote", false, "let --http listen on an address other computers can reach (config allowRemote)"),
		cfgPath:    fs.String("config", "", "config file (default: "+configPathText()+")"),
		account: fs.String("account", "", "a name for a further login, such as tutor: its config file, token file and keyring entries are its own "+
			"(env MOODLEMCP_ACCOUNT; default: the one login)"),
		logLevel: fs.String("log-level", "", "debug, info, warn or error (stderr; default info)"),
		dataDir: fs.String("data-dir", "", "the folder moodlemcp writes to without asking: moodle_download saves course files into its downloads folder "+
			"(env MOODLEMCP_DATA_DIR, config dataDir; stdio only, off by default)"),
		maxOutput: fs.Int("max-output", 0, fmt.Sprintf("most bytes of one tool answer, at least %d (default %d); longer lists are cut and marked truncated",
			minMaxOutput, tools.DefaultMaxOutputBytes)),
	}
	fs.Var(&v.hosts, "allowed-host", "a further host name the HTTP server answers to, such as the name of a reverse proxy (repeatable)")
	fs.Var(&v.tools, "tools", "offer only these tools: tool names or the groups read, discovery, teach, write, local, graph, comma-separated or repeated (env MOODLEMCP_TOOLS, config tools; \"moodlemcp tools\" lists them)")
	fs.Var(&v.denyTools, "deny-tools", "never offer these tools or groups; wins over --tools and adds to MOODLEMCP_DENY_TOOLS and the config denyTools")
	fs.Var(&v.courses, "courses", "only these Moodle course ids, comma-separated (turns the generic read-only call off)")
	return v
}

// loadConfig reads flags, then the environment, then the config file.
func loadConfig(ctx context.Context, args []string, getenv env, _ io.Writer) (*config, error) {
	return loadConfigWith(ctx, args, getenv, nil)
}

// filled is e with a value that is its own unfilled placeholder, such as
// "${MOODLE_URL}" for MOODLE_URL, read as empty: a client may pass an
// extension's setting on like that when the user left it out.
func (e env) filled() env {
	return func(k string) string {
		v := e(k)
		if v == "${"+k+"}" {
			return ""
		}
		return v
	}
}

// loadConfigWith is loadConfig with a command's own further flags (extra
// defines them; nil: none).
func loadConfigWith(ctx context.Context, args []string, getenv env, extra func(*flag.FlagSet)) (*config, error) {
	fs := flag.NewFlagSet("moodlemcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	v := defineFlags(fs)
	if extra != nil {
		extra(fs)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, &parseError{err}
	}
	if fs.NArg() > 0 {
		return nil, &parseError{fmt.Errorf("unexpected argument %q", fs.Arg(0))}
	}
	site, tokenFile, allowWrite, httpAddr, rate := v.site, v.tokenFile, v.allowWrite, v.httpAddr, v.rate
	private, cfgPath, logLevel, courses := v.private, v.cfgPath, v.logLevel, v.courses
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	getenv = getenv.filled()
	c := &config{plugin: getenv("CLAUDE_PLUGIN_ROOT") != ""}
	c.account = strings.TrimSpace(getenv("MOODLEMCP_ACCOUNT"))
	if set["account"] {
		c.account = strings.TrimSpace(*v.account)
	}
	if err := checkAccount(c.account); err != nil {
		return nil, withHint(err, c.hint(!set["account"], pluginAccount))
	}
	path, explicit := *cfgPath, *cfgPath != ""
	if !explicit {
		path = configPathFor(c.account)
	}
	c.cfgPath = path
	if path != "" {
		err := readConfigFile(path, c)
		switch {
		case err == nil:
		case absent(err) && explicit:
			return nil, fmt.Errorf("the config file %s does not exist (--config)", path)
		case absent(err):
		case errors.Is(err, errConfigRead):
			return nil, fmt.Errorf("cannot read the config file %s", path)
		default:
			return nil, err
		}
	}
	c.fileSite, c.dataDirFromFile = c.Site, c.DataDir != ""
	// The environment overrides the file; flags override both.
	c.searchPath = getenv("PATH")
	c.busAddr, c.runtimeDir = getenv("DBUS_SESSION_BUS_ADDRESS"), getenv("XDG_RUNTIME_DIR")
	if c.TokenFile != "" {
		c.tokenFileFrom = srcConfigFile
		c.tokenGiven = append(c.tokenGiven, srcConfigFile)
	}
	if v := getenv("MOODLE_URL"); v != "" {
		c.Site, c.siteFromEnv = v, true
	}
	if v := getenv("MOODLE_TOKEN_FILE"); v != "" {
		c.TokenFile, c.tokenFileFromEnv, c.tokenFileFrom = v, true, srcEnvFile
		c.tokenGiven = append(c.tokenGiven, srcEnvFile)
	}
	switch strings.ToLower(strings.TrimSpace(getenv("MOODLEMCP_ALLOW_WRITE"))) {
	case "":
	case "1", "true":
		c.AllowWrite = true
	case "0", "false":
		c.AllowWrite = false
	default:
		return nil, withHint(errors.New("MOODLEMCP_ALLOW_WRITE must be true or false (or 1 or 0)"), c.hint(true, pluginAllowWrite))
	}
	c.tokenValue = strings.TrimSpace(getenv("MOODLE_TOKEN"))
	if c.tokenValue != "" {
		c.tokenGiven = append(c.tokenGiven, srcEnv)
	}
	c.HTTPToken = strings.TrimSpace(getenv("MOODLEMCP_HTTP_TOKEN"))
	if v := strings.TrimSpace(getenv("MOODLEMCP_DATA_DIR")); v != "" {
		c.DataDir, c.dataDirFromFile = v, false
	}
	if set["data-dir"] {
		c.DataDir, c.dataDirFromFile = *v.dataDir, false
	}
	if set["site"] {
		c.Site, c.siteFromEnv = *site, false
	}
	if set["token-file"] {
		c.TokenFile, c.tokenValue, c.tokenFileFromEnv, c.tokenFileFrom = *tokenFile, "", false, srcFlagFile
		c.tokenGiven = append(c.tokenGiven, srcFlagFile)
	}
	if set["allow-write"] {
		c.AllowWrite = *allowWrite
	}
	if set["http"] {
		c.HTTP = *httpAddr
	}
	if set["rate"] {
		if *rate < 1 {
			return nil, &parseError{errors.New("--rate must be at least 1 (tool calls per minute)")}
		}
		c.RatePerMinute = *rate
	}
	if set["max-output"] {
		if *v.maxOutput < minMaxOutput {
			return nil, &parseError{fmt.Errorf("--max-output must be at least %d (bytes)", minMaxOutput)}
		}
		c.MaxOutput = *v.maxOutput
	}
	if set["allow-private-site"] {
		c.AllowPrivateSite = *private
	}
	if set["allow-remote"] {
		c.AllowRemote = *v.remote
	}
	if set["log-level"] {
		c.LogLevel = *logLevel
	}
	if set["courses"] {
		c.Courses = slices.Clone(courses)
	}
	if set["allowed-host"] {
		c.AllowedHosts = slices.Clone(v.hosts)
	}
	if err := c.toolSettings(set, v, getenv); err != nil {
		return nil, err
	}
	if _, ok := parseLevel(c.LogLevel); !ok {
		return nil, errors.New("the log level must be debug, info, warn or error (--log-level, config logLevel)")
	}
	if c.RatePerMinute == 0 {
		c.RatePerMinute = 60
	}
	if c.Site == "" && c.tokenValue == "" && c.TokenFile == "" {
		c.Site = c.lastSite()
	}
	if c.Site == "" {
		// The site of a stored login (sitedetect.go).
		ctx, cancel := context.WithTimeout(ctx, keyringStartTimeout)
		site, from, err := c.detectSite(ctx)
		cancel()
		if err != nil {
			return nil, withHint(err, c.hint(true, pluginNoSite))
		}
		c.Site, c.siteFrom = site, from
	}
	if c.Site == "" {
		// The config comes with the error: serving over stdio starts
		// without a site, and moodle_login takes one (signin.go).
		err := errNoSite
		if why := c.noSiteWhy(); why != "" {
			err = fmt.Errorf("%w (%s)", err, why)
		}
		return c, withHint(err, c.hint(true, pluginNoSite))
	}
	return c, nil
}
