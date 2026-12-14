// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

// Special-purpose ranges that are no place for a Moodle site: the 6to4
// relay anycast, every IETF protocol assignment under 2001::/23 (not only
// Teredo, ORCHID and benchmarking) and the SRv6 SIDs.
func TestSpecialPurposeRangesAreBlocked(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"192.88.99.1", "192.88.99.255",
		"2001:1::1", "2001:3::1", "2001:4:112::1", "2001:100::1", "2001:1ff:ffff::1",
		"5f00::1", "5f00:ffff::1",
	} {
		if PublicAddr(netip.MustParseAddr(in)) {
			t.Errorf("PublicAddr(%s) = true", in)
		}
	}
	// Next to them, public addresses stay allowed.
	for _, in := range []string{"192.88.98.1", "192.88.100.1", "2001:200::1", "2001:4860:4860::8888", "5f01::1"} {
		if !PublicAddr(netip.MustParseAddr(in)) {
			t.Errorf("PublicAddr(%s) = false", in)
		}
	}
}

// When both families fail, the error of the IPv6 attempt is the one
// returned, whichever failed first: it is the address the site prefers.
func TestDialRaceReturnsTheIPv6Error(t *testing.T) {
	t.Parallel()
	err6, err4 := errors.New("v6 failed"), errors.New("v4 failed")
	a6, a4 := netip.MustParseAddr("2001:4860:4860::8888"), netip.MustParseAddr("8.8.8.8")
	for _, c := range []struct {
		name         string
		wait6, wait4 time.Duration
	}{
		{"IPv6 fails first", 0, 0},
		{"IPv4 fails first", fallbackDelay + 200*time.Millisecond, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dial := func(_ context.Context, a netip.Addr) (net.Conn, error) {
				if a == a6 {
					time.Sleep(c.wait6)
					return nil, err6
				}
				time.Sleep(c.wait4)
				return nil, err4
			}
			conn, err := dialRace(t.Context(), []netip.Addr{a6, a4}, dial)
			if conn != nil || !errors.Is(err, err6) {
				t.Errorf("dialRace = %v, %v; want the IPv6 error", conn, err)
			}
		})
	}
	// Only IPv4 failing after IPv6 connected cannot happen; one family
	// alone gives its own last error.
	_, err := dialRace(t.Context(), []netip.Addr{a4}, func(context.Context, netip.Addr) (net.Conn, error) { return nil, err4 })
	if !errors.Is(err, err4) {
		t.Errorf("IPv4 only: %v", err)
	}
}
