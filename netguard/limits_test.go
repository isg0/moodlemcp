// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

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
	"strconv"
	"strings"
	"testing"
)

// MaxRedirects is the number of redirects a request follows: that many
// are followed, one more is refused.
func TestRedirectLimitIsExact(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/r"))
		if k <= 0 {
			_, _ = io.WriteString(w, "fine")
			return
		}
		http.Redirect(w, r, "/r"+strconv.Itoa(k-1), http.StatusFound)
	}))
	defer ts.Close()
	lookup := func(string) []netip.Addr { return []netip.Addr{loop} }
	base := "http://site.test:" + port(ts)
	for _, c := range []struct{ limit, hops int }{{1, 1}, {2, 2}, {0, DefaultMaxRedirects}} {
		cl := testClient(lookup, Options{MaxRedirects: c.limit})
		res, err := get(t, cl, base+"/r"+strconv.Itoa(c.hops))
		if err != nil {
			t.Errorf("limit %d: %d redirects: %v", c.limit, c.hops, err)
		} else {
			_ = res.Body.Close()
		}
		if err := getErr(t, cl, base+"/r"+strconv.Itoa(c.hops+1)); err == nil || !strings.Contains(err.Error(), "too many redirects") {
			t.Errorf("limit %d: %d redirects: %v", c.limit, c.hops+1, err)
		}
	}
}

// A body of exactly MaxBytes reads whole; one byte more fails with
// ErrTooLarge.
func TestBodyCapIsExact(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Chunked, without a length: the end comes as a read of its own.
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		_, _ = io.WriteString(w, strings.Repeat("x", n/2))
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, strings.Repeat("x", n-n/2))
	}))
	defer ts.Close()
	c := testClient(func(string) []netip.Addr { return []netip.Addr{loop} }, Options{MaxBytes: 1000})
	base := "http://site.test:" + port(ts)
	for _, n := range []int{999, 1000} {
		res, err := get(t, c, base+"/"+strconv.Itoa(n))
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || len(b) != n {
			t.Errorf("%d bytes: read %d, %v", n, len(b), err)
		}
	}
	res, err := get(t, c, base+"/1001")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("1001 bytes: %v", err)
	}
}

// Zero options mean the defaults.
func TestZeroOptionsHaveTheDefaults(t *testing.T) {
	t.Parallel()
	c := New(Options{})
	if c.http.Timeout != DefaultTimeout || c.maxBytes != DefaultMaxBytes {
		t.Errorf("timeout %v, max bytes %d", c.http.Timeout, c.maxBytes)
	}
}

// Requests carry moodlemcp's User-Agent unless they set their own.
func TestUserAgent(t *testing.T) {
	t.Parallel()
	got := make(chan string, 2)
	ts := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.UserAgent() }))
	defer ts.Close()
	c := testClient(func(string) []netip.Addr { return []netip.Addr{loop} }, Options{})
	for _, ua := range []string{"", "host-app/2"} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://site.test:"+port(ts)+"/", nil)
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		want := ua
		if want == "" {
			want = UserAgent
		}
		if g := <-got; g != want {
			t.Errorf("User-Agent %q, want %q", g, want)
		}
	}
}

// When the first address of a host refuses, the next one is tried.
func TestDialTriesTheNextAddress(t *testing.T) {
	t.Parallel()
	ts := okServer(t)
	refusing := netip.MustParseAddr("127.0.0.2")
	var d net.Dialer
	c := New(Options{
		AllowHTTP: true,
		AllowAddr: func(netip.Addr) bool { return true },
		LookupIP: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{refusing, loop}, nil
		},
		DialAddr: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if host, _, _ := net.SplitHostPort(addr); host == refusing.String() {
				return nil, errors.New("connection refused")
			}
			return d.DialContext(ctx, network, addr)
		},
	})
	res, err := get(t, c, "http://two.test:"+port(ts)+"/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
}

// Redact keeps scheme and host; a path or query is only marked.
func TestRedactMarksPathAndQuery(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"https://m.example.org":                "https://m.example.org",
		"https://m.example.org/":               "https://m.example.org",
		"https://m.example.org/cal/export.php": "https://m.example.org/…",
		"https://m.example.org?token=x":        "https://m.example.org/…",
	} {
		u, _ := url.Parse(raw)
		if got := Redact(u); got != want {
			t.Errorf("Redact(%q) = %q, want %q", raw, got, want)
		}
	}
}

// The cap holds whatever way the body ends: a reader that reports the
// end in a read of its own (a connection closed after the body) gives a
// body of exactly the cap whole too.
func TestBodyCapWithAnEndOfItsOwn(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]error{999: nil, 1000: nil, 1001: ErrTooLarge} {
		body := &limitedBody{rc: io.NopCloser(strings.NewReader(strings.Repeat("x", n))), left: 1000}
		b, err := io.ReadAll(body)
		if !errors.Is(err, want) || (want == nil && len(b) != n) {
			t.Errorf("%d bytes: read %d, %v", n, len(b), err)
		}
	}
}
