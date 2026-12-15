// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import "testing"

// The continue value of a cell range is "cells <sheet>!<range>" or
// "formulas <sheet>!<range>" (doctext's syntax); one without a sheet gets
// the sheet it was read from.
func TestCellsCursorSyntax(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cursor, cells string
		formulas      bool
	}{
		{"cells 2!A7:A50", "2!A7:A50", false},
		{"formulas 3!B1:C9", "3!B1:C9", true},
		{"cells A7:A50", "A7:A50", false},
	} {
		if cells, formulas := parseCellsCursor(c.cursor); cells != c.cells || formulas != c.formulas {
			t.Errorf("%q: %q %v", c.cursor, cells, formulas)
		}
	}
	for _, c := range []struct {
		in, rng string
		sheet   int
		ok      bool
	}{
		{"2!A7:A50", "A7:A50", 2, true},
		{" 12 !B2", "B2", 12, true},
		{"A1:B2", "A1:B2", 1, true},
		{"Punkte!A1", "", 0, false},
	} {
		if sheet, rng, ok := parseSheetCells(c.in); sheet != c.sheet || rng != c.rng || ok != c.ok {
			t.Errorf("%q: %d %q %v", c.in, sheet, rng, ok)
		}
	}
	for in, want := range map[string]string{
		"cells A7:A50":      "cells 2!A7:A50",
		"formulas A7:A50":   "formulas 2!A7:A50",
		"cells 2!A7:A50":    "cells 2!A7:A50",
		"formulas 2!A7:A50": "formulas 2!A7:A50",
		"L5-9":              "L5-9",
		"":                  "",
	} {
		if got := sheetCursor(in, 2); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
