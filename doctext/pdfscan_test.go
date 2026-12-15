// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A PDF made of objects and trailers that never end (an open string) is
// scanned in linear time: a failed object is skipped up to its endobj.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestPDFScanOfUnendingObjectsIsLinear(t *testing.T) {
	for name, unit := range map[string]string{
		"objects":         "1 0 obj (",
		"objects endobj":  "1 0 obj ( endobj\n",
		"trailers":        "trailer (",
		"trailer dicts":   "trailer << /A (",
		"arrays in dicts": "1 0 obj << /K [ ",
	} {
		data := "%PDF-1.4\n" + strings.Repeat(unit, 200_000/len(unit))
		within(t, func(ctx context.Context) {
			if _, err := Extract(ctx, []byte(data), "a.pdf", "", DefaultLimits()); err == nil && ctx.Err() != nil {
				t.Errorf("%s: ran into the deadline", name)
			}
		})
	}
	// The objects after a broken one are still found.
	good := filterPDF("[]", []byte("BT /F1 12 Tf 72 700 Td (Hallo) Tj ET"))
	broken := append([]byte("%PDF-1.4\n9 0 obj ( endobj\n"), good[len("%PDF-1.4\n"):]...)
	d, err := Extract(t.Context(), broken, "a.pdf", "", DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, d); !strings.Contains(got, "Hallo") {
		t.Errorf("text after a broken object %q", got)
	}
}

// An object stream whose objects all start in one open string is read in
// linear time: each object is read only up to where the next one starts.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestPDFObjectStreamOffsetsAreLinear(t *testing.T) {
	const n = 30_000
	var head strings.Builder
	for i := range n {
		fmt.Fprintf(&head, "%d %d ", i+10, i)
	}
	body := strings.Repeat("(", n)
	stm := head.String() + body
	pdf := fmt.Sprintf("%%PDF-1.5\n5 0 obj<</Type/ObjStm/N %d/First %d/Length %d>>stream\n%s\nendstream endobj\n",
		n, head.Len(), len(stm), stm)
	within(t, func(ctx context.Context) {
		_, _ = Extract(ctx, []byte(pdf), "a.pdf", "", DefaultLimits())
		if ctx.Err() != nil {
			t.Error("ran into the deadline")
		}
	})
}
