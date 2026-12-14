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
