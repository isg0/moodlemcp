// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Only typeoflogin 2 (browser) and 3 (embedded browser) make a site
// browser-only; 1 is the app's own login form. A site that takes the
// password in the app must not be told to the user as a single sign-on
// site, and a browser site must get the hint before the password prompt.
func TestPublicConfigBrowserOnly(t *testing.T) {
	t.Parallel()
	for typ, want := range map[int]bool{0: false, 1: false, loginViaBrowser: true, loginViaEmbeddedBrowser: true, 4: false} {
		if got := (publicConfig{TypeOfLogin: typ}).browserOnly(); got != want {
			t.Errorf("typeoflogin %d: %v, want %v", typ, got, want)
		}
	}
}

// The browser link is signed with the site's root, taken from an https or
// http address only: an https site (the usual case) must be used, and an
// address of another scheme must not become the root a link is checked
// against.
func TestPublicConfigRootSchemes(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		pc   publicConfig
		want string
	}{
		"https":         {publicConfig{HTTPSWWWRoot: "https://moodle.example.org/"}, "https://moodle.example.org"},
		"http":          {publicConfig{WWWRoot: "http://moodle.example.org"}, "http://moodle.example.org"},
		"ftp then http": {publicConfig{HTTPSWWWRoot: "ftp://moodle.example.org", WWWRoot: "http://moodle.example.org/m"}, "http://moodle.example.org/m"},
		"ftp only":      {publicConfig{WWWRoot: "ftp://moodle.example.org"}, ""},
	} {
		got := ""
		if u := c.pc.root(); u != nil {
			got = u.String()
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// paddedConfigSite answers the public configuration padded with blanks
// to exactly size bytes, with status code.
func paddedConfigSite(t *testing.T, size, code int) *url.URL {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		body := `[{"error":false,"data":{"wwwroot":"` + srv.URL + `","typeoflogin":1,"enablewebservices":1,"enablemobilewebservice":1}}]`
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body + strings.Repeat(" ", size-len(body))))
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// An answer of exactly the size cap is read, one byte more is not, and a
// full answer with an error status is not either: a site whose
// configuration just fits still gets its wwwroot and login type used,
// while an oversized or failed answer is treated as no configuration.
func TestPublicConfigSizeCap(t *testing.T) {
	t.Parallel()
	cfg := &config{AllowPrivateSite: true}
	site := paddedConfigSite(t, maxPublicConfig, http.StatusOK)
	if pc, err := fetchPublicConfig(t.Context(), cfg, site); err != nil || pc.root() == nil {
		t.Errorf("an answer of exactly %d bytes: %+v %v", maxPublicConfig, pc, err)
	}
	site = paddedConfigSite(t, maxPublicConfig+1, http.StatusOK)
	if _, err := fetchPublicConfig(t.Context(), cfg, site); !errors.Is(err, errNoConfig) {
		t.Errorf("an answer of %d bytes: %v", maxPublicConfig+1, err)
	}
	site = paddedConfigSite(t, 200, http.StatusInternalServerError)
	if _, err := fetchPublicConfig(t.Context(), cfg, site); !errors.Is(err, errNoConfig) {
		t.Errorf("status 500: %v", err)
	}
}

// The public configuration request waits at most 15 seconds: long enough
// for a slow site, short enough that a login against a site that never
// answers goes on as before rather than hanging. Zero would skip the
// configuration of every site.
func TestPublicConfigTimeout(t *testing.T) {
	t.Parallel()
	if publicConfigTimeout != 15*time.Second {
		t.Errorf("publicConfigTimeout = %v, want 15s", publicConfigTimeout)
	}
}
