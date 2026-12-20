// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// check reports writes as on, and the data folder by its path, when they
// are set: the user reads there what the server may do without asking.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheckReportsWritesAndDataFolder(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	data := filepath.Join(dir, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	code, out, errs := runCmd(t, []string{"check", "--allow-private-site", "--allow-write", "--data-dir", data}, e, "")
	if code != 0 || !strings.Contains(out, "on: every write asks for confirmation") || !strings.Contains(out, data+" (moodle_download saves") {
		t.Errorf("check with writes and a data folder: %d %s %s", code, out, errs)
	}
	code, out, _ = runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "off (turn on with --allow-write") || !strings.Contains(out, "none: moodle_download asks") {
		t.Errorf("check without them: %d %s", code, out)
	}
}

// An HTTP address another program holds ends the run with exit 1 and the
// address named, not a server that seems to run.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeHTTPAddressTaken(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().String()
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token, "MOODLEMCP_HTTP_TOKEN": "http-bearer-0123456789abcdef-0123456789"}
	code, _, errs := runCmd(t, []string{"--allow-private-site", "--http", addr}, e, "")
	if code != 1 || !strings.Contains(errs, "cannot listen on "+addr) || strings.Contains(errs, e["MOODLEMCP_HTTP_TOKEN"]) {
		t.Errorf("a taken address: %d %s", code, errs)
	}
}

// A stdin that fails (not an end of input) stops the stdio server with
// exit 1 and a log line: a client that went away in error is not a clean
// end.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeStdioInputFails(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	var out, errb bytes.Buffer
	code := run(t.Context(), []string{"--allow-private-site"}, envOf(e), iotest.ErrReader(errors.New("pipe broke")), &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "stdio server stopped") || strings.Contains(out.String()+errb.String(), testmoodle.Token) {
		t.Errorf("a failing stdin: %d %s", code, errb.String())
	}
}

// localhost in any case is this computer: --http on it needs no
// --allow-remote.
func TestLoopbackHostNames(t *testing.T) {
	t.Parallel()
	for _, h := range []string{"localhost", "LocalHost", "127.0.0.1", "::1"} {
		if !loopbackHost(h) {
			t.Errorf("%s is not loopback", h)
		}
	}
	for _, h := range []string{"localhost.example.org", "0.0.0.0", "10.0.0.1", ""} {
		if loopbackHost(h) {
			t.Errorf("%s is loopback", h)
		}
	}
}

// Before moodle_login names a site, a server allowed private sites still
// reaches public addresses only (plain http allowed, as the site may turn
// out to use it): no site yet is no license for the local network.
func TestNetOptionsWithoutASiteYet(t *testing.T) {
	t.Parallel()
	o := netOptionsFor(func() *url.URL { return nil }, true, fakeLookup)
	if !o.AllowHTTP {
		t.Error("plain http refused before there is a site")
	}
	for _, a := range []string{"10.1.2.3", "127.0.0.1", "192.168.0.1"} {
		if o.AllowAddr(netip.MustParseAddr(a)) {
			t.Errorf("%s allowed without a site", a)
		}
	}
	if !o.AllowAddr(netip.MustParseAddr("93.184.216.34")) {
		t.Error("a public address refused without a site")
	}
	// A lookup without a site records nothing as the site's address.
	if _, err := o.LookupIP(t.Context(), "moodle.local"); err != nil {
		t.Fatal(err)
	}
	if o.AllowAddr(netip.MustParseAddr("10.1.2.3")) {
		t.Error("a looked-up private address allowed without a site")
	}
}

// A login/token.php answer without a token, or a token in an answer that
// is not 200, is "not a Moodle": a token from a failed answer is never
// stored.
func TestLoginAnswerWithoutAToken(t *testing.T) {
	t.Parallel()
	for name, h := range map[string]http.HandlerFunc{
		"no token": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) },
		"status 500": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"token":"` + testmoodle.Token + `"}`))
		},
	} {
		srv := httptest.NewServer(h)
		u, _ := url.Parse(srv.URL)
		tok, err := requestToken(t.Context(), &config{AllowPrivateSite: true}, u, "student", "synthetic-password")
		srv.Close()
		if tok != "" || !errors.Is(err, errLoginNoMoodle) {
			t.Errorf("%s: %q %v", name, tok, err)
		}
	}
}

// A public configuration that names no wwwroot is no configuration: the
// app link's root could not be checked against it.
func TestPublicConfigWithoutARoot(t *testing.T) {
	t.Parallel()
	srv := configSite(t, map[string]any{"wwwroot": "", "httpswwwroot": ""}, "")
	u, _ := url.Parse(srv.URL)
	if _, err := fetchPublicConfig(t.Context(), &config{AllowPrivateSite: true}, u); !errors.Is(err, errNoConfig) {
		t.Errorf("no wwwroot: %v", err)
	}
}
