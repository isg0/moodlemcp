// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package netguard

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

// v6 stands for a public IPv6 address of the site; in the tests it is
// never dialed for real.
var v6 = netip.MustParseAddr("2001:4860:4860::8888")

// dualClient resolves "dual.test" to v6 and the loopback address and
// allows both; dial6 answers the dials of v6, the loopback address is
// dialed for real.
func dualClient(dial6 func(ctx context.Context) (net.Conn, error), dialed4 *atomic.Int32) *Client {
	var d net.Dialer
	return New(Options{
		AllowHTTP: true,
		AllowAddr: func(a netip.Addr) bool { return a == loop || a == v6 },
		LookupIP: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{v6, loop}, nil
		},
		Timeout: 5 * time.Second,
		DialAddr: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, _ := net.SplitHostPort(addr)
			if netip.MustParseAddr(host) == v6 {
				return dial6(ctx)
			}
			dialed4.Add(1)
			return d.DialContext(ctx, network, addr)
		},
	})
}

func okServer(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	t.Cleanup(ts.Close)
	return ts
}

// An IPv6 address that swallows the connection (a broken IPv6 route)
// costs the fallback delay, not the whole time limit: IPv4 starts after
// 300 ms, and the IPv6 attempt is given up when IPv4 answers.
func TestDialFallsBackToIPv4(t *testing.T) {
	t.Parallel()
	ts := okServer(t)
	ended := make(chan struct{})
	var dialed4 atomic.Int32
	c := dualClient(func(ctx context.Context) (net.Conn, error) {
		<-ctx.Done() // a blackhole: no answer, no refusal
		close(ended)
		return nil, ctx.Err()
	}, &dialed4)
	start := time.Now()
	res, err := get(t, c, "http://dual.test:"+port(ts)+"/")
	if err != nil {
		t.Fatalf("Do = %v after %v", err, time.Since(start))
	}
	_ = res.Body.Close()
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Error("the IPv6 attempt was not given up")
	}
	if dialed4.Load() != 1 {
		t.Errorf("%d IPv4 dials", dialed4.Load())
	}
}

// IPv6 that answers in time: IPv4 is never dialed.
func TestDialPrefersIPv6(t *testing.T) {
	t.Parallel()
	ts := okServer(t)
	var dialed4 atomic.Int32
	var d net.Dialer
	c := dualClient(func(ctx context.Context) (net.Conn, error) {
		// "IPv6" reaches the test server (over the loopback address).
		return d.DialContext(ctx, "tcp", ts.Listener.Addr().String())
	}, &dialed4)
	res, err := get(t, c, "http://dual.test:"+port(ts)+"/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if n := dialed4.Load(); n != 0 {
		t.Errorf("%d IPv4 dials although IPv6 answered", n)
	}
}

// IPv6 refused at once: IPv4 starts at once, not after the delay.
func TestDialFallsBackAtOnceOnARefusal(t *testing.T) {
	t.Parallel()
	ts := okServer(t)
	var dialed4 atomic.Int32
	c := dualClient(func(context.Context) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: refusedError{}}
	}, &dialed4)
	start := time.Now()
	res, err := get(t, c, "http://dual.test:"+port(ts)+"/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if d := time.Since(start); d >= fallbackDelay {
		t.Errorf("IPv4 waited %v for a refused IPv6", d)
	}
}

type refusedError struct{}

func (refusedError) Error() string { return "connection refused" }

// Every address is checked before any is dialed: one blocked address
// among public ones refuses the host.
func TestDialChecksEveryFamily(t *testing.T) {
	t.Parallel()
	var dials atomic.Int32
	c := New(Options{
		AllowHTTP: true,
		LookupIP: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{v6, netip.MustParseAddr("10.0.0.1")}, nil
		},
		DialAddr: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return nil, net.ErrClosed
		},
	})
	if err := getErr(t, c, "http://dual.test/"); err == nil {
		t.Fatal("a host with a private address was dialed")
	}
	if n := dials.Load(); n != 0 {
		t.Errorf("%d dials", n)
	}
}

// Idle connections: a few per host (a tool's single calls run four at a
// time), kept long enough for the next tool call.
func TestTransportKeepsConnections(t *testing.T) {
	t.Parallel()
	tr, ok := New(Options{}).http.Transport.(*http.Transport)
	if !ok {
		t.Fatal("not an *http.Transport")
	}
	if tr.MaxIdleConnsPerHost != 4 || tr.IdleConnTimeout != 90*time.Second {
		t.Errorf("MaxIdleConnsPerHost %d, IdleConnTimeout %v", tr.MaxIdleConnsPerHost, tr.IdleConnTimeout)
	}
}

// Both families fail: the request fails, after both were tried.
func TestDialBothFamiliesFail(t *testing.T) {
	t.Parallel()
	ts := okServer(t)
	addr := port(ts)
	ts.Close() // nothing listens on the port any more
	var dialed4 atomic.Int32
	c := dualClient(func(context.Context) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: refusedError{}}
	}, &dialed4)
	if err := getErr(t, c, "http://dual.test:"+addr+"/"); err == nil {
		t.Fatal("a request without a reachable address succeeded")
	}
	if dialed4.Load() != 1 {
		t.Errorf("%d IPv4 dials", dialed4.Load())
	}
}
