// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// Small lowered text is a subscript only when it is short, starts right
// after its base and sits within the base line: a caption set under a
// table cell, or a long lowered run, stays text of its own.
func TestPDFScriptsNotCaptions(t *testing.T) {
	t.Parallel()
	// Without /Widths a glyph is half the font size wide: "CWR" at 12 is
	// 18 wide, a caption at 7 under it starts back at the cell's left.
	for _, tc := range []struct{ name, content, want, notWant string }{
		{"caption under each cell",
			"BT /F1 12 Tf 72 700 Td (CWR) Tj /F1 7 Tf 0 -7 Td (Stau) Tj /F1 12 Tf 60 7 Td (ECE) Tj /F1 7 Tf 0 -7 Td (Stau) Tj " +
				"/F1 12 Tf 60 7 Td (URG) Tj /F1 7 Tf 0 -7 Td (dringend) Tj ET\n",
			"CWR", "_{"},
		{"deep below the line", "BT /F1 12 Tf 72 700 Td (ACK) Tj /F1 7 Tf 19 -7 Td (gueltig) Tj ET\n", "ACK", "_{"},
		{"long lowered run", "BT /F1 12 Tf 72 700 Td (Flags) Tj /F1 8 Tf 31 -3 Td (siehe Tabelle unten) Tj ET\n",
			"Flags siehe Tabelle unten", "_{"},
		{"short subscript stays", "BT /F1 12 Tf 72 700 Td (x) Tj /F1 8 Tf 7 -3 Td (i) Tj /F1 12 Tf 8 3 Td (+ 1) Tj ET\n",
			"x_{i} + 1", ""},
		{"one token stays", "BT /F1 12 Tf 72 700 Td (a) Tj /F1 8 Tf 7 -3 Td (max,i) Tj ET\n", "a_{max,i}", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := readAll(t, extract(t, buildPDF(t, nil, helv, false, tc.content)))
			if !strings.Contains(got, tc.want) || tc.notWant != "" && strings.Contains(got, tc.notWant) {
				t.Errorf("got %q, want %q without %q", got, tc.want, tc.notWant)
			}
		})
	}
}

// A symbol glyph (a lightning bolt on a loss diagram) is no base of a
// script, and a script keeps no spaces inside its braces.
func TestPDFScriptBaseAndSpaces(t *testing.T) {
	t.Parallel()
	widths := byChar(calibriWidths, "")
	widths[0x80] = 600
	tu := selfMap(widths)
	tu[0x80] = '⚡'
	for _, tc := range []struct {
		name, content, want, notWant string
		symbol                       bool
	}{
		{"symbol base", "BT /F1 12 Tf 72 700 Td (\\200) Tj /F1 8 Tf 7.2 3 Td (ac) Tj ET\n", "ac", "^{", true},
		{"letter base stays", "BT /F1 12 Tf 72 700 Td (x) Tj /F1 8 Tf 5.2 4 Td (2) Tj ET\n", "x^{2}", "", true},
		{"trailing spaces", "BT /F1 12 Tf 72 700 Td (RTT) Tj /F1 8 Tf 18 -3 Td (EST  ) Tj /F1 12 Tf 30 3 Td (= 5) Tj ET\n",
			"RTT_{EST} = 5", "EST }", false},
		{"leading spaces", "BT /F1 12 Tf 72 700 Td (RTT) Tj /F1 8 Tf 18 -3 Td ( SAMP) Tj ET\n", "RTT_{SAMP}", "{ ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			font := helv
			if tc.symbol {
				font = simpleTT(p, "Calibri", widths, tu)
			}
			got := readAll(t, extract(t, buildPDF(t, p, font, false, tc.content)))
			if !strings.Contains(got, tc.want) || tc.notWant != "" && strings.Contains(got, tc.notWant) {
				t.Errorf("got %q, want %q without %q", got, tc.want, tc.notWant)
			}
		})
	}
}
