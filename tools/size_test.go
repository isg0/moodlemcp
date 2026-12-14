// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// modelBytes are the bytes of tools/list a model sees: name, description
// and input schema of every tool the policy allows (the output schemas
// reach the client only).
func modelBytes(t *testing.T, r *tools.Registry, p tools.Policy) int {
	t.Helper()
	n := 0
	for _, tl := range r.Allowed(p) {
		raw, err := json.Marshal(map[string]any{"name": tl.Name, "description": tl.Description, "inputSchema": tl.InputSchema})
		if err != nil {
			t.Fatal(err)
		}
		n += len(raw)
	}
	return n
}

// Every session carries the tool list: it may shrink, but grows only by
// a decision. Measured 2026-12-14 (phase 6, semester and teacher
// filters, forum unread, announcements and since, moodle_notifications at
// 628 bytes): 24 902 bytes read-only, 28 447 with the write tools; the
// caps are 2% above.
// Raise them on purpose when a tool or argument is added.
func TestToolListSizeGuard(t *testing.T) {
	t.Parallel()
	r := newEnv(t).reg
	const readCap, writeCap = 24_902 * 102 / 100, 28_447 * 102 / 100
	if n := modelBytes(t, r, &tools.StaticPolicy{}); n > readCap {
		t.Errorf("read-only tool list: %d bytes, cap %d", n, readCap)
	}
	if n := modelBytes(t, r, &tools.StaticPolicy{Write: true}); n > writeCap {
		t.Errorf("tool list with writes: %d bytes, cap %d", n, writeCap)
	}
	t.Logf("read-only %d bytes, with writes %d bytes", modelBytes(t, r, &tools.StaticPolicy{}), modelBytes(t, r, &tools.StaticPolicy{Write: true}))
}
