// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// A refused token names its likely cause and the next step; every kind
// stays an ErrAuth.
func TestAuthErrorsNameTheCause(t *testing.T) {
	if s := moodle.ErrAuth.Error(); !strings.Contains(s, "wrong, reset or expired") || !strings.Contains(s, "mobile app service") ||
		!strings.Contains(s, "Preferences, Security keys") {
		t.Errorf("ErrAuth = %q", s)
	}
	f := testmoodle.New(t)
	site, _ := moodle.ParseSite(f.URL(), true)
	_, err := client().Open(context.Background(), site, "wrong-token-123")
	if !errors.Is(err, moodle.ErrAuth) || !strings.Contains(err.Error(), "wrong, was reset or has expired") || !strings.Contains(err.Error(), "Security keys") {
		t.Errorf("wrong token: %v", err)
	}
	f.Offer(moodle.SiteInfoFunction, false) // the service does not offer even the site info
	_, err = client().Open(context.Background(), site, testmoodle.Token)
	if !errors.Is(err, moodle.ErrAuth) || !strings.Contains(err.Error(), "mobile app service") {
		t.Errorf("service off: %v", err)
	}
	ts := answer(t, http.StatusOK, `{"exception":"moodle_exception","errorcode":"usernotfullysetup","message":"x"}`)
	_, err = client().Open(context.Background(), siteOf(t, ts), "tok-0123456789")
	if !errors.Is(err, moodle.ErrAuth) || !strings.Contains(err.Error(), "profile") {
		t.Errorf("profile: %v", err)
	}
}

// answer is a site that answers every request with status and body.
func answer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if status >= 300 && status < 400 {
			w.Header().Set("Location", "/login/index.php")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func siteOf(t *testing.T, ts *httptest.Server) *url.URL {
	t.Helper()
	u, err := moodle.ParseSite(ts.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// An address that is not the Moodle base (a redirect, a missing page, a
// web page instead of JSON) says so.
func TestNotTheMoodleBase(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
	}{
		{http.StatusSeeOther, ""}, {http.StatusMovedPermanently, ""}, {http.StatusNotFound, "not found"},
		{http.StatusOK, "<!DOCTYPE html><html><body>Welcome</body></html>"},
	} {
		ts := answer(t, c.status, c.body)
		_, err := client().Open(context.Background(), siteOf(t, ts), "tok-0123456789")
		if !errors.Is(err, moodle.ErrNotMoodle) || !strings.Contains(err.Error(), "address of the Moodle home page") {
			t.Errorf("%d: %v", c.status, err)
		}
	}
	ts := answer(t, http.StatusInternalServerError, "")
	if _, err := client().Open(context.Background(), siteOf(t, ts), "tok-0123456789"); errors.Is(err, moodle.ErrNotMoodle) || err == nil {
		t.Errorf("500: %v", err)
	}
}

func TestParseSiteStripsPagesAndExplainsHTTPS(t *testing.T) {
	for raw, want := range map[string]string{
		"https://m.example.org/my/":                  "https://m.example.org",
		"https://m.example.org/my":                   "https://m.example.org",
		"https://m.example.org/lms/login/index.php":  "https://m.example.org/lms",
		"https://m.example.org/course/view.php?id=5": "https://m.example.org",
		"m.example.org/index.php":                    "https://m.example.org",
		"https://m.example.org/lms/":                 "https://m.example.org/lms",
	} {
		u, err := moodle.ParseSite(raw, false)
		if err != nil || u.String() != want {
			t.Errorf("ParseSite(%q) = %v, %v; want %s", raw, u, err, want)
		}
	}
	_, err := moodle.ParseSite("http://m.example.org", false)
	if err == nil || !strings.Contains(err.Error(), "must use https://") || !strings.Contains(err.Error(), "--allow-private-site") {
		t.Errorf("http: %v", err)
	}
	if _, err := moodle.ParseSite("https://m.example.org/lms?x=1", false); err == nil {
		t.Error("a query on a base address accepted")
	}
}

// A host that does not resolve asks to check the address; a private
// address says why it is refused.
func TestNetworkErrorsNameTheCause(t *testing.T) {
	site, _ := moodle.ParseSite("https://moodle.invalid", false)
	nx := moodle.New(netguard.New(netguard.Options{LookupIP: func(_ context.Context, host string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}}))
	_, err := nx.Open(context.Background(), site, "tok-0123456789")
	if err == nil || !strings.Contains(err.Error(), "check the address and your connection") || strings.Contains(err.Error(), "invalid") {
		t.Errorf("unknown host: %v", err)
	}
	private := moodle.New(netguard.New(netguard.Options{LookupIP: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
	}}))
	_, err = private.Open(context.Background(), site, "tok-0123456789")
	if !errors.Is(err, netguard.ErrBlocked) || !strings.Contains(err.Error(), "private or reserved") || strings.Contains(err.Error(), "10.0.0.5") {
		t.Errorf("private address: %v", err)
	}
	// A canceled call is not "check the address".
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := nx.Open(ctx, site, "tok-0123456789"); err == nil || strings.Contains(err.Error(), "check the address") {
		t.Errorf("canceled: %v", err)
	}
}
