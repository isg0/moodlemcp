// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

// Package netguard makes outbound HTTP requests to URLs a user typed in (a
// Moodle site address) without letting them reach the server's own network
// (SSRF):
//
//   - https only (plain http only when a test asks for it), no user info
//     in the URL, a host name or a public IP literal;
//   - every resolved address must be public: no loopback, private,
//     link-local, CGNAT, multicast, unspecified, documentation, benchmark,
//     reserved or NAT64 range, which covers the cloud metadata address
//     169.254.169.254 and its IPv6 forms;
//   - the connection goes to the address that was checked (a custom
//     DialContext), so a second DNS answer cannot swap in a private one
//     (DNS rebinding); IPv6 and IPv4 race as in net.Dialer (IPv4 starts
//     300 ms later, or at once when IPv6 fails), each only to checked
//     addresses;
//   - redirects are checked again (scheme, user info, and the dial of the
//     new host), at most three;
//   - no environment proxy, no cookies, a time limit for the whole request
//     (15 s) and a size limit for the body (5 MB).
//
// Callers log URLs only through Redact, which keeps the scheme and host.
package netguard

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Errors the callers tell apart.
var (
	// ErrBlocked: the URL or an address it resolves to is not allowed.
	ErrBlocked = errors.New("address not allowed")
	// ErrPrivateAddress: the host is, or resolves to, a private or
	// reserved address (loopback, private network, link-local, ...). It
	// wraps ErrBlocked.
	ErrPrivateAddress = fmt.Errorf("%w: a private or reserved address", ErrBlocked)
	// ErrTooLarge: the response body is over the size limit.
	ErrTooLarge = errors.New("response too large")
)

// Defaults of a Client.
const (
	DefaultTimeout      = 15 * time.Second
	DefaultMaxBytes     = 5 << 20
	DefaultMaxRedirects = 3
	// UserAgent names the software, never the person.
	UserAgent = "moodlemcp/1.0"
)

// Options tune a Client; the zero value is right for production.
type Options struct {
	// AllowHTTP accepts plain http URLs (tests only).
	AllowHTTP bool
	// AllowAddr decides which resolved addresses may be dialed; nil allows
	// public addresses only. Tests allow loopback to reach httptest.
	AllowAddr func(netip.Addr) bool
	// LookupIP resolves a host; nil uses the system resolver.
	LookupIP func(ctx context.Context, host string) ([]netip.Addr, error)
	// RootCAs trusts these roots instead of the system pool (tests only).
	RootCAs *x509.CertPool
	// Timeout of one request including its body (default 15 s).
	Timeout time.Duration
	// MaxBytes caps one response body (default 5 MB).
	MaxBytes int64
	// MaxRedirects caps the redirects one request follows (default 3).
	MaxRedirects int
	// DialAddr connects to one checked address ("ip:port"); nil uses a
	// net.Dialer with the timeout (tests stand in an address that never
	// answers).
	DialAddr func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Client performs guarded requests.
type Client struct {
	http      *http.Client
	maxBytes  int64
	allowHTTP bool
}

type noRedirectKey struct{}

// WithoutRedirects marks a request context so that a redirect is returned
// to the caller instead of being followed (a request whose body holds a
// token is never re-sent to another address).
func WithoutRedirects(ctx context.Context) context.Context {
	return context.WithValue(ctx, noRedirectKey{}, true)
}

// New returns a Client with the guards of the package doc.
func New(o Options) *Client {
	lookup := o.LookupIP
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	allow := o.AllowAddr
	if allow == nil {
		allow = PublicAddr
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	maxBytes := o.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	maxRedirects := o.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = DefaultMaxRedirects
	}
	dialAddr := o.DialAddr
	if dialAddr == nil {
		dialAddr = (&net.Dialer{Timeout: timeout}).DialContext
	}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		var addrs []netip.Addr
		if ip, err := netip.ParseAddr(host); err == nil {
			addrs = []netip.Addr{ip}
		} else {
			if addrs, err = lookup(ctx, host); err != nil {
				return nil, fmt.Errorf("resolve %s: %w", host, err)
			}
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("resolve %s: no address", host)
		}
		// Every address must be allowed, and the connection goes to an
		// address that was checked, so a second lookup cannot swap it.
		for _, a := range addrs {
			if !allow(a) {
				return nil, fmt.Errorf("%w: %s resolves to one", ErrPrivateAddress, host)
			}
		}
		return dialRace(ctx, addrs, func(ctx context.Context, a netip.Addr) (net.Conn, error) {
			return dialAddr(ctx, network, net.JoinHostPort(a.Unmap().String(), port))
		})
	}
	transport := &http.Transport{
		Proxy:                 nil, // never through an environment proxy
		DialContext:           dial,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: o.RootCAs},
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   4, // a tool's single calls run four at a time
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	c := &Client{maxBytes: maxBytes, allowHTTP: o.AllowHTTP}
	c.http = &http.Client{
		Transport: transport,
		Timeout:   timeout,
		// No cookie jar: requests carry no state. Go drops the
		// Authorization header when a redirect leaves the host.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if v, _ := req.Context().Value(noRedirectKey{}).(bool); v {
				return http.ErrUseLastResponse
			}
			// via holds the requests made so far: the first redirect
			// comes with one, so maxRedirects redirects are followed.
			if len(via) > maxRedirects {
				return errors.New("too many redirects")
			}
			return c.check(req.URL)
		},
	}
	return c
}

// CheckURL parses raw and applies the URL rules (scheme, user info, host);
// the addresses are checked when the request dials.
func (c *Client) CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: not a URL", ErrBlocked)
	}
	if err := c.check(u); err != nil {
		return nil, err
	}
	return u, nil
}

func (c *Client) check(u *url.URL) error {
	switch {
	case u.Scheme != "https" && (!c.allowHTTP || u.Scheme != "http"):
		return fmt.Errorf("%w: only https URLs", ErrBlocked)
	case u.User != nil:
		return fmt.Errorf("%w: no user name or password in the URL", ErrBlocked)
	case u.Hostname() == "":
		return fmt.Errorf("%w: no host", ErrBlocked)
	}
	if ip, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); err == nil && !c.allowLiteral(ip) {
		return ErrPrivateAddress
	}
	return nil
}

// allowLiteral rejects an IP literal early for a clear error; the dialer
// checks it again with the configured rule.
func (c *Client) allowLiteral(ip netip.Addr) bool {
	return PublicAddr(ip) || c.allowHTTP
}

// Do sends req after checking its URL; the response body is limited to the
// size cap (reading past it fails with ErrTooLarge).
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if err := c.check(req.URL); err != nil {
		return nil, err
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", UserAgent)
	}
	res, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			// The url.Error repeats the full URL, which may hold a token.
			return nil, fmt.Errorf("request to %s: %w", Redact(req.URL), ue.Err)
		}
		return nil, err
	}
	res.Body = &limitedBody{rc: res.Body, left: c.maxBytes}
	return res, nil
}

type limitedBody struct {
	rc   io.ReadCloser
	left int64
}

func (l *limitedBody) Read(p []byte) (int, error) {
	if l.left < 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1]
	}
	n, err := l.rc.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n, ErrTooLarge
	}
	return n, err
}

func (l *limitedBody) Close() error { return l.rc.Close() }

// Redact returns scheme and host of u for logs and the API: the path and
// query of a private calendar URL often carry its token.
func Redact(u *url.URL) string {
	if u == nil {
		return ""
	}
	out := u.Scheme + "://" + u.Host
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		out += "/…"
	}
	return out
}

// RedactString is Redact for a raw URL; unparsable input gives "".
func RedactString(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return Redact(u)
}

// PublicAddr allows only global unicast addresses outside private,
// loopback, link-local, shared (CGNAT), documentation, benchmark, reserved,
// IPv4-compatible, IPv4-translated, discard-only, IETF protocol assignment
// (2001::/23), 6to4, SRv6 SID and NAT64 ranges.
func PublicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() ||
		a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // this network
	netip.MustParsePrefix("100.64.0.0/10"),   // shared address space (CGNAT)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("192.88.99.0/24"),  // 6to4 relay anycast (deprecated)
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved and broadcast
	netip.MustParsePrefix("::/96"),           // IPv4-compatible (deprecated): ::7f00:1 is 127.0.0.1
	netip.MustParsePrefix("::ffff:0:0:0/96"), // IPv4-translated (SIIT): ::ffff:0:7f00:1 is 127.0.0.1
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 can reach IPv4 inside
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local-use NAT64
	netip.MustParsePrefix("100::/64"),        // discard-only
	netip.MustParsePrefix("2001::/23"),       // IETF protocol assignments: Teredo, benchmarking, ORCHID, AMT, AS112 ...
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("3fff::/20"),       // documentation (RFC 9637)
	netip.MustParsePrefix("2002::/16"),       // 6to4 tunnels to IPv4
	netip.MustParsePrefix("5f00::/16"),       // SRv6 SIDs (RFC 9602)
	netip.MustParsePrefix("fc00::/7"),        // unique local
	netip.MustParsePrefix("fec0::/10"),       // site-local (deprecated)
}

// fallbackDelay is how long IPv6 has before IPv4 starts too (as
// net.Dialer's FallbackDelay).
const fallbackDelay = 300 * time.Millisecond

// dialRace connects to one of addrs, all checked already: the IPv6
// addresses one after another, and from fallbackDelay on (or as soon as
// IPv6 failed) the IPv4 ones beside them; the first connection wins and
// the other attempt is given up. A broken IPv6 route so costs the delay,
// not the time limit.
func dialRace(ctx context.Context, addrs []netip.Addr, dial func(context.Context, netip.Addr) (net.Conn, error)) (net.Conn, error) {
	var v6, v4 []netip.Addr
	for _, a := range addrs {
		if a.Unmap().Is4() {
			v4 = append(v4, a)
		} else {
			v6 = append(v6, a)
		}
	}
	if len(v6) == 0 || len(v4) == 0 {
		return dialSerial(ctx, addrs, dial)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		conn    net.Conn
		err     error
		primary bool
	}
	results := make(chan result)
	returned := make(chan struct{})
	defer close(returned)
	race := func(primary bool, addrs []netip.Addr) {
		conn, err := dialSerial(ctx, addrs, dial)
		select {
		case results <- result{conn, err, primary}:
		case <-returned:
			if conn != nil {
				_ = conn.Close()
			}
		}
	}
	go race(true, v6)
	timer := time.NewTimer(fallbackDelay)
	defer timer.Stop()
	var firstErr error
	started, failed := false, 0
	for {
		select {
		case <-timer.C:
			if !started {
				started = true
				go race(false, v4)
			}
		case r := <-results:
			if r.err == nil {
				return r.conn, nil
			}
			if r.primary {
				firstErr = r.err
			} else if firstErr == nil {
				firstErr = r.err
			}
			if failed++; failed == 2 {
				return nil, firstErr
			}
			if r.primary && !started {
				started = true
				go race(false, v4)
			}
		}
	}
}

// dialSerial tries addrs in order until one connects.
func dialSerial(ctx context.Context, addrs []netip.Addr, dial func(context.Context, netip.Addr) (net.Conn, error)) (net.Conn, error) {
	var last error
	for _, a := range addrs {
		conn, err := dial(ctx, a)
		if err == nil {
			return conn, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, last
}
