// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

package netguard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// No test reaches the real network: host names resolve through a fake
// lookup, and the only address that is "public" in a test is the loopback
// address of the httptest server.

func TestPublicAddr(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"8.8.8.8":                true,
		"2a00:1450:4001::200e":   true,
		"127.0.0.1":              false, // loopback
		"::1":                    false,
		"10.1.2.3":               false, // private
		"172.16.0.1":             false,
		"192.168.1.1":            false,
		"169.254.169.254":        false, // link-local: cloud metadata
		"fe80::1":                false,
		"100.64.0.1":             false, // CGNAT
		"224.0.0.1":              false, // multicast
		"ff02::1":                false,
		"0.0.0.0":                false, // unspecified
		"::":                     false,
		"0.1.2.3":                false, // this network
		"192.0.2.10":             false, // documentation
		"198.18.0.1":             false, // benchmarking
		"240.0.0.1":              false, // reserved
		"255.255.255.255":        false, // broadcast
		"fd00:ec2::254":          false, // unique local: AWS IPv6 metadata
		"fc00::1":                false,
		"::ffff:127.0.0.1":       false, // IPv4-mapped loopback
		"::ffff:169.254.169.254": false,
		"64:ff9b::a9fe:a9fe":     false, // NAT64 of the metadata address
		"2002:a9fe:a9fe::1":      false, // 6to4
		"2001:0:4136:e378::1":    false, // Teredo
		"2001:db8::1":            false, // documentation
		"::7f00:1":               false, // IPv4-compatible loopback
		"::a00:1":                false, // IPv4-compatible 10.0.0.1
		"::a9fe:a9fe":            false, // IPv4-compatible metadata address
		"100::1":                 false, // discard-only
		"2001:10::1":             false, // ORCHID
		"2001:20::1":             false, // ORCHIDv2
		"2001:2f:ffff::1":        false, // end of ORCHIDv2
		"2001:30::1":             false, // past ORCHIDv2, still in 2001::/23
		"100:0:0:1::1":           true,  // outside the discard-only /64
		"::ffff:0:7f00:1":        false, // IPv4-translated 127.0.0.1
		"::ffff:0:a9fe:a9fe":     false, // IPv4-translated metadata address
		"2001:2::1":              false, // benchmarking
		"2001:2:0:ffff::1":       false,
		"3fff::1":                false, // documentation (RFC 9637)
		"3fff:fff:ffff::1":       false,
		"2001:3::1":              false, // AMT, in 2001::/23
		"2001:200::1":            true,  // just past 2001::/23
		"3fff:1000::1":           true,  // just past 3fff::/20
	}
	for in, want := range cases {
		if got := PublicAddr(netip.MustParseAddr(in)); got != want {
			t.Errorf("PublicAddr(%s) = %v, want %v", in, got, want)
		}
	}
}

func TestCheckURL(t *testing.T) {
	t.Parallel()
	prod := New(Options{})
	for _, raw := range []string{
		"http://calendar.example.org/a.ics",        // plain http in production
		"ftp://calendar.example.org/a.ics",         // other scheme
		"https://user:secret@calendar.example.org", // credentials in the URL
		"https://user@calendar.example.org",
		"https:///no-host",
		"https://127.0.0.1/a.ics", // private literal
		"https://[::1]/a.ics",
		"https://169.254.169.254/latest/meta-data",
		"webcal://calendar.example.org/a.ics",
		"::not a url",
	} {
		if _, err := prod.CheckURL(raw); !errors.Is(err, ErrBlocked) {
			t.Errorf("CheckURL(%q) = %v, want blocked", raw, err)
		}
	}
	if _, err := prod.CheckURL("https://calendar.example.org/a.ics?token=x"); err != nil {
		t.Fatal(err)
	}
	if _, err := prod.CheckURL("https://8.8.8.8/a.ics"); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{AllowHTTP: true}).CheckURL("http://calendar.example.org/a.ics"); err != nil {
		t.Fatal(err)
	}
}

func TestRedact(t *testing.T) {
	t.Parallel()
	u, _ := url.Parse("https://cal.example.org/private/abc123/basic.ics?token=s3cret")
	if got := Redact(u); got != "https://cal.example.org/…" || strings.Contains(got, "s3cret") {
		t.Fatalf("redact = %q", got)
	}
	if got := RedactString("https://cal.example.org"); got != "https://cal.example.org" {
		t.Fatalf("bare host = %q", got)
	}
	if RedactString("::bad") != "" || Redact(nil) != "" {
		t.Fatal("bad input must redact to nothing")
	}
}

// testClient serves through a fake resolver in which only 127.0.0.1 counts
// as public.
func testClient(lookup func(host string) []netip.Addr, o Options) *Client {
	o.AllowHTTP = true
	o.AllowAddr = func(a netip.Addr) bool { return a == netip.MustParseAddr("127.0.0.1") }
	o.LookupIP = func(_ context.Context, host string) ([]netip.Addr, error) {
		addrs := lookup(host)
		if addrs == nil {
			return nil, errors.New("no such host")
		}
		return addrs, nil
	}
	return New(o)
}

func get(t *testing.T, c *Client, raw string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Close = true // no pooled connection: every request dials
	return c.Do(req)
}

// getErr is get for requests that must fail; a response is closed.
func getErr(t *testing.T, c *Client, raw string) error {
	t.Helper()
	res, err := get(t, c, raw)
	if res != nil {
		_ = res.Body.Close()
	}
	return err
}

func port(ts *httptest.Server) string {
	u, _ := url.Parse(ts.URL)
	return u.Port()
}

var loop = netip.MustParseAddr("127.0.0.1")

func TestDialPinsTheCheckedAddress(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "BEGIN:VCALENDAR")
	}))
	defer ts.Close()
	// "calendar.test" exists only in the fake resolver: reaching the server
	// proves the dial used the checked address, not a second lookup.
	c := testClient(func(string) []netip.Addr { return []netip.Addr{loop} }, Options{})
	res, err := get(t, c, "http://calendar.test:"+port(ts)+"/a.ics")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || string(body) != "BEGIN:VCALENDAR" {
		t.Fatalf("body = %q, %v", body, err)
	}
}

func TestBlockedAddresses(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer ts.Close()
	p := port(ts)
	cases := map[string][]netip.Addr{
		"private.test":   {netip.MustParseAddr("10.0.0.5")},
		"meta.test":      {netip.MustParseAddr("169.254.169.254")},
		"cgnat.test":     {netip.MustParseAddr("100.64.1.1")},
		"mixed.test":     {loop, netip.MustParseAddr("192.168.0.1")}, // one bad answer is enough
		"v6local.test":   {netip.MustParseAddr("::1")},
		"multicast.test": {netip.MustParseAddr("239.1.1.1")},
	}
	c := testClient(func(h string) []netip.Addr { return cases[h] }, Options{})
	for host := range cases {
		if err := getErr(t, c, "http://"+host+":"+p+"/"); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s = %v, want blocked", host, err)
		}
	}
	// A private IP literal is refused by the dialer too.
	if err := getErr(t, c, "http://10.0.0.1:"+p+"/"); !errors.Is(err, ErrBlocked) {
		t.Errorf("literal = %v", err)
	}
	// An unknown host is an error, not a crash.
	if err := getErr(t, c, "http://unknown.test:"+p+"/"); err == nil {
		t.Error("unknown host resolved")
	}
	// The production client refuses loopback even though it is reachable.
	prod := New(Options{AllowHTTP: true, LookupIP: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{loop}, nil
	}})
	if err := getErr(t, prod, "http://calendar.test:"+p+"/"); !errors.Is(err, ErrBlocked) {
		t.Errorf("production loopback = %v", err)
	}
}

func TestDNSRebinding(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()
	// First answer public, every later answer private.
	var lookups atomic.Int32
	c := testClient(func(string) []netip.Addr {
		if lookups.Add(1) == 1 {
			return []netip.Addr{loop}
		}
		return []netip.Addr{netip.MustParseAddr("10.0.0.7")}
	}, Options{})
	raw := "http://rebind.test:" + port(ts) + "/a.ics"
	res, err := get(t, c, raw)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if err := getErr(t, c, raw); !errors.Is(err, ErrBlocked) {
		t.Fatalf("second lookup = %v, want blocked", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("server hits = %d, want 1", hits.Load())
	}
}

func TestRedirects(t *testing.T) {
	t.Parallel()
	var target *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "fine") })
	mux.HandleFunc("/to-ok", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", http.StatusFound) })
	mux.HandleFunc("/to-private", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://internal.test:"+port(target)+"/ok", http.StatusFound)
	})
	mux.HandleFunc("/to-literal", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	mux.HandleFunc("/to-userinfo", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://u:p@calendar.test:"+port(target)+"/ok", http.StatusFound)
	})
	mux.HandleFunc("/to-ftp", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://calendar.test/ok", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	target = httptest.NewServer(mux)
	defer target.Close()
	c := testClient(func(h string) []netip.Addr {
		if h == "internal.test" {
			return []netip.Addr{netip.MustParseAddr("192.168.10.10")}
		}
		return []netip.Addr{loop}
	}, Options{})
	base := "http://calendar.test:" + port(target)
	res, err := get(t, c, base+"/to-ok")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	for _, p := range []string{"/to-private", "/to-literal", "/to-userinfo", "/to-ftp"} {
		if err := getErr(t, c, base+p); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s = %v, want blocked", p, err)
		}
	}
	if err := getErr(t, c, base+"/loop"); err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Errorf("loop = %v", err)
	}
	// Errors name the host only, never the path or query.
	err = getErr(t, c, base+"/loop?token=s3cret")
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error leaks the URL: %v", err)
	}
	// A request marked WithoutRedirects gets the 3xx itself.
	req, _ := http.NewRequestWithContext(WithoutRedirects(t.Context()), http.MethodGet, base+"/to-ok", nil)
	res, err = c.Do(req)
	if err != nil || res.StatusCode != http.StatusFound {
		t.Fatalf("no-redirect = %v, %v", res, err)
	}
	_ = res.Body.Close()
}

func TestLimits(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("x", 2000))
	}))
	defer ts.Close()
	c := testClient(func(string) []netip.Addr { return []netip.Addr{loop} }, Options{MaxBytes: 1000, Timeout: 200 * time.Millisecond})
	base := "http://calendar.test:" + port(ts)
	res, err := get(t, c, base+"/big")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("big = %v, want too large", err)
	}
	// The slow answer fails as a timeout, not as any other error.
	var ne net.Error
	if err := getErr(t, c, base+"/slow"); !errors.Is(err, context.DeadlineExceeded) && (!errors.As(err, &ne) || !ne.Timeout()) {
		t.Fatalf("slow = %v, want a timeout", err)
	}
	// Exactly at the limit is fine.
	c2 := testClient(func(string) []netip.Addr { return []netip.Addr{loop} }, Options{MaxBytes: 2000})
	res, err = get(t, c2, base+"/big")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || len(body) != 2000 {
		t.Fatalf("at limit = %d, %v", len(body), err)
	}
}
