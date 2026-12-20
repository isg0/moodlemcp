// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package netguard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

// A name that resolves to no address at all is an error before any dial:
// an empty answer must not count as "every address is allowed".
func TestDialRefusesAnEmptyLookup(t *testing.T) {
	t.Parallel()
	var dials atomic.Int32
	c := New(Options{
		AllowHTTP: true,
		AllowAddr: func(netip.Addr) bool { return true },
		LookupIP:  func(context.Context, string) ([]netip.Addr, error) { return nil, nil },
		DialAddr: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("dialed")
		},
	})
	res, err := get(t, c, "http://empty.test:8080/")
	if err == nil {
		_ = res.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "resolve empty.test: no address") || dials.Load() != 0 {
		t.Errorf("an empty lookup: %v (dials %d)", err, dials.Load())
	}
}

// A body over the cap stays over it: a caller that reads on after the
// first ErrTooLarge gets the error again, never the rest of the body.
func TestBodyCapStaysClosed(t *testing.T) {
	t.Parallel()
	b := &limitedBody{rc: io.NopCloser(strings.NewReader("abcdef")), left: 2}
	p := make([]byte, 16)
	if n, err := b.Read(p); n != 3 || !errors.Is(err, ErrTooLarge) {
		t.Fatalf("the first read: %d %v", n, err)
	}
	if n, err := b.Read(p); n != 0 || !errors.Is(err, ErrTooLarge) {
		t.Errorf("a read after the cap: %d %v", n, err)
	}
}
