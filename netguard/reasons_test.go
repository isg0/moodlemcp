// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package netguard

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// A refused address says why: private or reserved, not just "not
// allowed"; it is still an ErrBlocked.
func TestBlockedErrorNamesTheReason(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer ts.Close()
	c := testClient(func(string) []netip.Addr { return []netip.Addr{netip.MustParseAddr("10.0.0.5")} }, Options{})
	for _, raw := range []string{"http://private.test:" + port(ts) + "/", "http://10.0.0.1:" + port(ts) + "/"} {
		err := getErr(t, c, raw)
		if !errors.Is(err, ErrPrivateAddress) || !errors.Is(err, ErrBlocked) || !strings.Contains(err.Error(), "private or reserved") {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if _, err := New(Options{}).CheckURL("https://[::1]/x"); !errors.Is(err, ErrPrivateAddress) {
		t.Errorf("literal: %v", err)
	}
}

// Ranges added after the review: IPv4-translated, IPv6 benchmarking and
// the second IPv6 documentation range.
func TestMoreReservedRanges(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{
		"::ffff:0:7f00:1":     false, // IPv4-translated 127.0.0.1
		"::ffff:0:a9fe:a9fe":  false, // IPv4-translated metadata address
		"2001:2::1":           false, // benchmarking
		"2001:2:0:ffff::1":    false,
		"3fff::1":             false, // documentation (RFC 9637)
		"3fff:fff:ffff::1":    false,
		"2001:3::1":           true, // just past benchmarking
		"3fff:1000::1":        true, // just past 3fff::/20
		"2a00:1450:4001::200": true,
	} {
		if got := PublicAddr(netip.MustParseAddr(in)); got != want {
			t.Errorf("PublicAddr(%s) = %v, want %v", in, got, want)
		}
	}
}
