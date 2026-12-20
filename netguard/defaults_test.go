// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package netguard

import (
	"context"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A client built from zero options has a real time limit of 15 s. In
// net/http a zero Timeout means no limit at all, so a host that accepts
// the connection and never answers would hang the tool call for good.
// The check names the number rather than DefaultTimeout, which would
// compare the constant with itself.
func TestZeroOptionsTimeOutAfter15Seconds(t *testing.T) {
	t.Parallel()
	if got := New(Options{}).http.Timeout; got != 15*time.Second {
		t.Errorf("the default time limit is %v, want 15s", got)
	}
}

// A body exactly at the cap, read into a buffer of exactly its size,
// is read whole and without an error. The read must stay inside len(p):
// a buffer with spare capacity must not let one more byte in, which
// would push a body that fits over the cap.
func TestBodyAtTheCapFitsItsBuffer(t *testing.T) {
	t.Parallel()
	b := &limitedBody{rc: io.NopCloser(strings.NewReader("abcdef")), left: 2}
	p := make([]byte, 2, 16)
	if n, err := b.Read(p); n != 2 || err != nil {
		t.Errorf("a full buffer at the cap: %d %v, want 2 <nil>", n, err)
	}
}

// IPv6 that answers within the head start wins, and IPv4 is never
// dialed. Without the head start (Happy Eyeballs' fallback delay) every
// request to a dual-stack site would open a second, useless connection.
func TestDialGivesIPv6AHeadStart(t *testing.T) {
	t.Parallel()
	ts := okServer(t)
	var dialed4 atomic.Int32
	var d net.Dialer
	c := dualClient(func(ctx context.Context) (net.Conn, error) {
		// A slow but working IPv6 route: well inside the 300 ms delay.
		select {
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return d.DialContext(ctx, "tcp", ts.Listener.Addr().String())
	}, &dialed4)
	res, err := get(t, c, "http://dual.test:"+port(ts)+"/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if n := dialed4.Load(); n != 0 {
		t.Errorf("%d IPv4 dials although IPv6 answered within the delay", n)
	}
}
