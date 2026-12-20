// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"
)

// A text read carries the figures of the pages it covers, the first and
// the last included: a read without pages (its text is page 1), and a
// range of one page.
func TestReadFileFiguresOfTheFirstAndLastPage(t *testing.T) {
	t.Parallel()
	e, _, fileID, link := figureEnv(t)
	for page, kind := range map[int]string{1: "formula", 2: "graph"} {
		if r := writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": page, "kind": kind, "text": kind}); r["ok"] != true {
			t.Fatalf("write page %d: %v", page, r)
		}
	}
	pages := func(figs []any) []float64 {
		var p []float64
		for _, f := range figs {
			p = append(p, obj(f)["page"].(float64))
		}
		return p
	}
	if p := pages(readFigures(t, e, link, ``)); !slices.Contains(p, 1) {
		t.Errorf("read without pages: pages %v", p)
	}
	if p := pages(readFigures(t, e, link, `,"pages":"2"`)); len(p) != 1 || p[0] != 2 {
		t.Errorf("pages 2: %v", p)
	}
}
