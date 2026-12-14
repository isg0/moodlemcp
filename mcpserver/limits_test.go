// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"net/http"
	"strings"
	"testing"
)

// Every normal answer is marked no-store: tool answers hold the user's
// Moodle data.
func TestAnswersAreNotCached(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	r := fx.post(v2("tools/list", ""), "tools/list", 1, map[string]any{"_meta": meta(false)})
	if r.Status != http.StatusOK || r.Result["tools"] == nil {
		t.Fatalf("tools/list: %d %s", r.Status, r.Raw)
	}
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control %q", r.Header.Get("Cache-Control"))
	}
}

// A request body above 1 MiB is refused before it is read as JSON-RPC;
// one just below the cap is answered.
func TestRequestBodyCap(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	pad := func(n int) map[string]any {
		m := meta(false)
		m["pad"] = strings.Repeat("x", n)
		return map[string]any{"_meta": m}
	}
	small := fx.post(v2("tools/list", ""), "tools/list", 1, pad(1<<20-2000))
	if small.Status != http.StatusOK || small.Result["tools"] == nil {
		t.Fatalf("just below the cap: %d %.200s", small.Status, small.Raw)
	}
	big := fx.post(v2("tools/list", ""), "tools/list", 1, pad(1<<20+10))
	if big.Status == http.StatusOK || big.Result != nil {
		t.Fatalf("above the cap: %d %.200s", big.Status, big.Raw)
	}
	if big.Status != http.StatusRequestEntityTooLarge && big.Status != http.StatusBadRequest {
		t.Errorf("above the cap: status %d", big.Status)
	}
}
