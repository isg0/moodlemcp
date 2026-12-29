// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

func fileThere(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// otherMoodle is a site that answers like a Moodle and counts the
// requests that bring it the token.
func otherMoodle(t *testing.T, token string) (string, *atomic.Int32) {
	t.Helper()
	var got atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body)+r.URL.String(), token) {
			got.Add(1)
		}
		_, _ = io.WriteString(w, `[{"error":false,"data":{"wwwroot":"`+srv.URL+`"}}]`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &got
}

// A token that does not say its site never goes to the site another
// client used last: it goes to the config file's site, which no start and
// no token set changes, or nowhere.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestUnnamedTokenNeverGoesToAnotherClientsSite(t *testing.T) {
	const others = "another-clients-token"
	own := testmoodle.New(t).URL()
	for _, site := range []string{"", own} {
		for _, by := range []string{"MOODLE_TOKEN", "MOODLE_TOKEN_FILE", "tokenFile"} {
			t.Run(by+" "+site, func(t *testing.T) {
				dir := isolate(t)
				other, leaked := otherMoodle(t, testmoodle.Token)
				bare := filepath.Join(dir, "bare.token")
				if err := writeTokenFile(bare, testmoodle.Token, ""); err != nil {
					t.Fatal(err)
				}
				text := `{"allowPrivateSite": true`
				if site != "" {
					text += `, "site": ` + jsonText(site)
				}
				e := map[string]string{"PATH": t.TempDir()}
				switch by {
				case "MOODLE_TOKEN":
					e[by] = testmoodle.Token
				case "MOODLE_TOKEN_FILE":
					e[by] = bare
				default:
					text += `, "tokenFile": ` + jsonText(bare)
				}
				text += "}"
				p := configWith(t, dir, text)

				// The other client: a start, then a token set (which would
				// replace the config file's own token file).
				o := map[string]string{"PATH": e["PATH"], "MOODLE_URL": other, "MOODLE_TOKEN": others}
				if code, _, errs := runCmd(t, nil, o, ""); code != 0 {
					t.Fatalf("the other client: %d %s", code, errs)
				}
				if by != "tokenFile" {
					if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file"}, o, others); code != 0 {
						t.Fatalf("the other client's token set: %d %s", code, errs)
					}
				}
				if got := readText(t, p); got != text {
					t.Errorf("the config file changed: %s", got)
				}

				code, _, errs := runCmd(t, []string{"check"}, e, "")
				if n := leaked.Load(); n != 0 {
					t.Errorf("the other site got the token %d times", n)
				}
				if site != "" {
					if code != 0 {
						t.Errorf("the config file's site: %d %s", code, errs)
					}
					return
				}
				if code != 2 || !strings.Contains(errs, "no Moodle site:") || !strings.Contains(errs, "does not say which site it is for") {
					t.Errorf("no site: %d %s", code, errs)
				}
				// Serving, it starts and says why it has no site.
				if code, _, errs := runCmd(t, nil, e, ""); code != 0 || !strings.Contains(errs, "the last site is not used") {
					t.Errorf("serve: %d %s", code, errs)
				}
				if n := leaked.Load(); n != 0 {
					t.Errorf("serving, the other site got the token %d times", n)
				}
			})
		}
	}
}

// The config file's token file without a site line is for the config
// file's site, however that is written: a run for another site does not
// get its token.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestConfigTokenFileStaysWithTheConfigSite(t *testing.T) {
	dir := isolate(t)
	bare := filepath.Join(dir, "bare.token")
	if err := writeTokenFile(bare, testmoodle.Token, ""); err != nil {
		t.Fatal(err)
	}
	configWith(t, dir, `{"site": "Moodle.Example.org", "tokenFile": `+jsonText(bare)+`}`)
	for _, c := range []struct {
		url, file string
		ok        bool
	}{
		{url: "", ok: true},
		{url: "https://moodle.example.org:443/", ok: true},
		{url: "https://other.example.org"},
		{url: "https://other.example.org", file: bare, ok: true}, // named for this run
	} {
		cfg, err := loadConfig(t.Context(), nil, envOf(map[string]string{"PATH": dir, "MOODLE_URL": c.url, "MOODLE_TOKEN_FILE": c.file}), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		tok, err := cfg.token()
		if c.ok && (err != nil || tok != testmoodle.Token) {
			t.Errorf("%+v: %v", c, err)
		}
		if !c.ok && (tok != "" || err == nil || !strings.Contains(err.Error(), "is for the config file's site")) {
			t.Errorf("%+v: got a token: %v, %v", c, tok != "", err)
		}
	}
}

// With no site, the server keeps no token, and moodle_login says why the
// last site does not serve.
func TestNoSiteKeepsNoToken(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := &config{cfgPath: filepath.Join(dir, "config.json"), tokenValue: testmoodle.Token, signIn: true}
	ask := func() string {
		_, a := (&signIn{cfg: c, sess: &hostSession{}}).siteFor("")
		if a == nil || a.Status != "needs_site" {
			t.Fatalf("no site: %+v", a)
		}
		return a.Message
	}
	if m := ask(); strings.Contains(m, "MOODLE_TOKEN") {
		t.Errorf("no last site: %s", m)
	}
	if ok, err := c.saveLastSite("https://moodle.example.org"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if m := ask(); !strings.Contains(m, "the token from MOODLE_TOKEN does not say which site it is for") {
		t.Errorf("a last site: %s", m)
	}
	a, err := newApp(t.Context(), c, slog.New(slog.DiscardHandler))
	if err != nil || a.sess.token() != "" || a.sess.TokenSource() != "" || a.sess.Site() != nil {
		t.Errorf("without a site: %v, a token kept: %v", err, a.sess.token() != "")
	}
}

// token set for another site than the config file's keeps the file and
// says so.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenSetKeepsTheConfigSite(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	text := `{"allowPrivateSite": true, "site": "https://moodle.example.org"}`
	p := configWith(t, dir, text)
	e := map[string]string{"PATH": t.TempDir(), "MOODLE_URL": f.URL()}
	code, out, errs := runCmd(t, []string{"token", "set", "--store", "file"}, e, testmoodle.Token)
	if code != 0 || !strings.Contains(out, errOtherFileSite.Error()) || readText(t, p) != text || fileThere(filepath.Join(dir, "moodlemcp", "config.last-site")) {
		t.Errorf("another site: %d %s %s", code, out, errs)
	}
}

// The last site's file holds one address moodlemcp can use; anything else
// counts as none and is written over, except what is no file.
func TestLastSiteFile(t *testing.T) {
	t.Parallel()
	const site = "https://moodle.example.org"
	c := &config{cfgPath: filepath.Join(t.TempDir(), "sub", "config.json")}
	if got := c.lastSite(); got != "" {
		t.Errorf("no file: %q", got)
	}
	for _, s := range []string{"", " \n", "http://moodle.example.org", site + "\nmore", site + strings.Repeat(" ", maxLastSite)} {
		if ok, err := c.saveLastSite(site); !ok || err != nil || c.lastSite() != site {
			t.Fatalf("saved: %v %v %q", ok, err, c.lastSite())
		}
		if ok, err := c.saveLastSite(site); ok || err != nil {
			t.Errorf("the same site again: %v %v", ok, err)
		}
		if err := os.WriteFile(c.lastSitePath(), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := c.lastSite(); got != "" {
			t.Errorf("%.40q read as %q", s, got)
		}
	}
	full := site + strings.Repeat(" ", maxLastSite-len(site))
	if err := os.WriteFile(c.lastSitePath(), []byte(full), 0o600); err != nil || c.lastSite() != site {
		t.Errorf("a file of the largest size: %v %q", err, c.lastSite())
	}
	if ok, err := c.saveLastSite(" "); ok || err != nil {
		t.Errorf("no site: %v %v", ok, err)
	}
	if ok, err := (&config{}).saveLastSite(site); ok || err != nil {
		t.Errorf("no config folder: %v %v", ok, err)
	}
	d := &config{cfgPath: filepath.Join(t.TempDir(), "config.json")}
	if err := os.Mkdir(d.lastSitePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if ok, err := d.saveLastSite(site); ok || err == nil || d.lastSite() != "" {
		t.Errorf("a folder in its place: %v %v", ok, err)
	}
	if ok, err := (&config{cfgPath: filepath.Join(c.lastSitePath(), "config.json")}).saveLastSite(site); ok || err == nil {
		t.Errorf("under a file: %v %v", ok, err)
	}
}

// The stored login of the last site works without any setting.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestStoredLoginUsesTheLastSite(t *testing.T) {
	isolate(t)
	const site = "https://moodle.example.org"
	c, err := loadConfig(t.Context(), nil, envOf(nil), io.Discard)
	if !errors.Is(err, errNoSite) || strings.Contains(err.Error(), "does not say") {
		t.Fatalf("no site yet: %v", err)
	}
	if ok, err := c.saveLastSite(site); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := writeTokenFile(c.defaultTokenPath(), testmoodle.Token, site); err != nil {
		t.Fatal(err)
	}
	if c, err = loadConfig(t.Context(), nil, envOf(nil), io.Discard); err != nil || c.Site != site || c.siteFrom != "" {
		t.Fatalf("the last site: %v %+v", err, c)
	}
	if tok, err := c.token(); err != nil || tok != testmoodle.Token {
		t.Errorf("its token: %v", err)
	}
}
