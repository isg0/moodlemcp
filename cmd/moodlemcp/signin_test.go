// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// stdioServer is "moodlemcp serve" in process, spoken to one request per
// line.
type stdioServer struct {
	t    *testing.T
	in   io.Writer
	out  *bufio.Reader
	errs *syncBuffer
	id   int
}

func startServer(t *testing.T, args []string, e map[string]string) *stdioServer {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errs := &syncBuffer{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		_ = run(ctx, args, envOf(e), inR, outW, errs)
		_ = outW.Close()
		close(done)
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		cancel()
		<-done
	})
	return &stdioServer{t: t, in: inW, out: bufio.NewReader(outR), errs: errs}
}

// call calls a tool and returns its answer line, with JSON's \u0026 as &.
func (s *stdioServer) call(name string) string {
	s.t.Helper()
	return s.callWith(name, "{}")
}

// callWith is call with arguments (a JSON object).
func (s *stdioServer) callWith(name, args string) string {
	s.t.Helper()
	s.id++
	line := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":`+args+`,`+
		`"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},`+
		`"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`+"\n", s.id, name)
	if _, err := io.WriteString(s.in, line); err != nil {
		s.t.Fatal(err)
	}
	out, err := s.out.ReadString('\n')
	if err != nil {
		s.t.Fatalf("%s: %v (stderr: %s)", name, err, s.errs.String())
	}
	return strings.ReplaceAll(out, `\u0026`, "&")
}

// Without a token the stdio server starts all the same: a tool says to
// sign in, moodle_login opens the sign-in page, the click on Moodle's
// link comes back, and every tool works without a restart. The token is
// stored as login stores it, and the site is saved.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMoodleLoginSignsInWhileServing(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the moodlemcp:// link handler of this test is the Linux one")
	}
	dir := isolate(t)
	f := testmoodle.New(t)
	f.Lock(func() { f.AlsoToken = browserToken })
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	if err := writeExecutable(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": bin, "DISPLAY": ":0",
		"XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": shortTempDir(t)}
	s := startServer(t, []string{"--allow-private-site"}, e)

	if out := s.call("moodle_list_functions"); !strings.Contains(out, `"isError":true`) || !strings.Contains(out, "sign in with moodle_login") {
		t.Fatalf("a tool before the sign-in: %s", out)
	}
	if !strings.Contains(s.errs.String(), "moodle_login signs in") {
		t.Errorf("the start does not say to sign in: %s", s.errs.String())
	}
	out := s.call(toolLogin)
	m := regexp.MustCompile(`launch\.php\?[^"]*passport=([0-9a-f]+)`).FindStringSubmatch(out)
	if m == nil || !strings.Contains(out, `"status":"waiting"`) || !strings.Contains(out, `"browserOpened":true`) {
		t.Fatalf("moodle_login: %s", out)
	}
	pass := m[1]
	// A call while it waits opens nothing new.
	if again := s.call(toolLogin); !strings.Contains(again, `"status":"waiting"`) || !strings.Contains(again, "passport="+pass) {
		t.Errorf("moodle_login while waiting: %s", again)
	}
	code, hout, herrs := runCmd(t, []string{"handle-url", appLink("moodlemcp", f.URL(), pass, browserToken, browserPrivate)}, e, "")
	if code != 0 || !strings.Contains(hout, "Sent to the waiting moodlemcp login") {
		t.Fatalf("handle-url: %d %s %s", code, hout, herrs)
	}
	var signed string
	waitFor(t, "the sign-in", func() bool {
		signed = s.call(toolLogin)
		return !strings.Contains(signed, `"status":"waiting"`)
	})
	if !strings.Contains(signed, `"status":"signed_in"`) || !strings.Contains(signed, "Saved the token in the token file") {
		t.Fatalf("moodle_login after the click: %s", signed)
	}
	if out := s.call("moodle_list_functions"); strings.Contains(out, `"isError":true`) || !strings.Contains(out, "Fake Moodle") {
		t.Errorf("a tool after the sign-in: %s", out)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "moodlemcp", "token")) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.HasPrefix(string(raw), browserToken+"\n") || strings.Contains(string(raw), browserPrivate) {
		t.Errorf("token file: %v", err)
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "moodlemcp", "config.last-site")) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.Contains(string(cfg), f.URL()) {
		t.Errorf("config file after the sign-in: %q %v", cfg, err)
	}
	// The next call starts a new sign-in (a token Moodle no longer takes).
	if out := s.call(toolLogin); !strings.Contains(out, `"status":"waiting"`) || strings.Contains(out, "passport="+pass) {
		t.Errorf("moodle_login after a sign-in: %s", out)
	}
	if all := s.errs.String(); strings.Contains(all, browserToken) || strings.Contains(all, browserPrivate) {
		t.Errorf("a token in the log: %s", all)
	}
}

// Where the link cannot come back (no link handler), moodle_login opens
// nothing and names the terminal command.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMoodleLoginWithoutALinkHandler(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	s := startServer(t, []string{"--allow-private-site"}, map[string]string{"MOODLE_URL": f.URL(), "PATH": t.TempDir()})
	out := s.call(toolLogin)
	if !strings.Contains(out, `"status":"use_terminal"`) || !strings.Contains(out, "moodlemcp login --browser --site "+f.URL()) || strings.Contains(out, "passport=") ||
		!strings.Contains(out, "no moodlemcp:// link handler") {
		t.Errorf("moodle_login without a link handler: %s", out)
	}
	// With a display but no xdg-mime, the answer says why.
	s = startServer(t, []string{"--allow-private-site"}, map[string]string{"MOODLE_URL": f.URL(), "PATH": t.TempDir(), "DISPLAY": ":0"})
	if out := s.call(toolLogin); !strings.Contains(out, `"status":"use_terminal"`) || !strings.Contains(out, "xdg-mime (xdg-utils) not found") {
		t.Errorf("moodle_login without xdg-mime: %s", out)
	}
}

// A sign-in that gets no link ends after its wait and says so once.
func TestSignInWithoutALinkEnds(t *testing.T) {
	t.Parallel()
	ln, _ := clickListener(t)
	site, _ := url.Parse("https://moodle.example.org")
	var logs bytes.Buffer
	si := &signIn{ctx: t.Context(), wait: 50 * time.Millisecond, log: slog.New(slog.NewTextHandler(&logs, nil)), sess: &hostSession{site: site}, cfg: &config{}}
	si.waiting = true
	si.await(ln, clickCheck, &config{}, site, target{file: filepath.Join(t.TempDir(), "token")})
	res, err := si.handle(t.Context(), nil, nil, tools.Request{})
	if err != nil || !strings.Contains(fmt.Sprint(res.Value), "failed") || !strings.Contains(fmt.Sprint(res.Value), "No link came from the browser") {
		t.Errorf("after the wait: %v %+v", err, res)
	}
	if si.sess.token() != "" {
		t.Error("a token without a sign-in")
	}
}

// An allow list or a denied group never hides moodle_login; denying it by
// name does.
func TestToolFilterKeepsMoodleLogin(t *testing.T) {
	t.Parallel()
	login := &tools.Tool{Name: toolLogin, Group: tools.GroupLocal}
	for _, c := range []struct {
		f    toolFilter
		want bool
	}{
		{toolFilter{Allow: []string{"read"}}, true},
		{toolFilter{Deny: []string{"local"}}, true},
		{toolFilter{Deny: []string{toolLogin}}, false},
	} {
		p := &filteredPolicy{StaticPolicy: &tools.StaticPolicy{}, filter: c.f}
		if got := p.ToolAllowed(login); got != c.want {
			t.Errorf("%+v: %v, want %v", c.f, got, c.want)
		}
	}
}

// With no site at all the server starts; moodle_login asks for the site,
// signs in to the one the call names, saves it, and every tool works.
// Another site than the server's, or no Moodle address, is refused.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMoodleLoginTakesTheSite(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the moodlemcp:// link handler of this test is the Linux one")
	}
	dir := isolate(t)
	f := testmoodle.New(t)
	f.Lock(func() { f.AlsoToken = browserToken })
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	if err := writeExecutable(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"PATH": bin, "DISPLAY": ":0", "XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": shortTempDir(t)}
	s := startServer(t, []string{"--allow-private-site"}, e)
	if out := s.call("moodle_my_courses"); !strings.Contains(out, `"isError":true`) || !strings.Contains(out, "takes the Moodle's address") {
		t.Errorf("a tool before the sign-in: %s", out)
	}
	if !strings.Contains(s.errs.String(), "no Moodle site yet") {
		t.Errorf("the start does not name the missing site: %s", s.errs.String())
	}
	if out := s.call(toolLogin); !strings.Contains(out, `"status":"needs_site"`) {
		t.Fatalf("moodle_login without a site: %s", out)
	}
	if out := s.callWith(toolLogin, `{"site":"not a site"}`); !strings.Contains(out, `"status":"failed"`) || !strings.Contains(out, "not a Moodle address") {
		t.Errorf("moodle_login with no address: %s", out)
	}
	out := s.callWith(toolLogin, `{"site":"`+f.URL()+`"}`)
	m := regexp.MustCompile(`launch\.php\?[^"]*passport=([0-9a-f]+)`).FindStringSubmatch(out)
	if m == nil || !strings.Contains(out, `"status":"waiting"`) {
		t.Fatalf("moodle_login with the site: %s", out)
	}
	// The agent named the site: nothing is saved before the sign-in.
	if _, err := os.Stat(filepath.Join(dir, "moodlemcp", "config.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the site was saved before the sign-in: %v", err)
	}
	if code, hout, herrs := runCmd(t, []string{"handle-url", appLink("moodlemcp", f.URL(), m[1], browserToken, "")}, e, ""); code != 0 {
		t.Fatalf("handle-url: %d %s %s", code, hout, herrs)
	}
	var signed string
	waitFor(t, "the sign-in", func() bool {
		signed = s.call(toolLogin)
		return !strings.Contains(signed, `"status":"waiting"`)
	})
	if !strings.Contains(signed, `"status":"signed_in"`) {
		t.Fatalf("after the click: %s", signed)
	}
	if out := s.call("moodle_list_functions"); strings.Contains(out, `"isError":true`) || !strings.Contains(out, "Fake Moodle") {
		t.Errorf("a tool after the sign-in: %s", out)
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "moodlemcp", "config.last-site")) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.Contains(string(cfg), f.URL()) {
		t.Errorf("config file: %q %v", cfg, err)
	}
	if out := s.callWith(toolLogin, `{"site":"https://other.example.org"}`); !strings.Contains(out, `"status":"failed"`) || !strings.Contains(out, "set up for") {
		t.Errorf("moodle_login with another site: %s", out)
	}
}
