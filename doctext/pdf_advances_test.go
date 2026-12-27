// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// More advances than TestPDFPiecesThatContinueHaveNoSpace pins: a Type 3
// font whose glyphs are drawn in text space (matrix 1, as cairo writes
// them), word spacing on text without a space, and TJ kerning under Tz.
func TestPDFAdvancesOfOtherFontsAndOperators(t *testing.T) {
	t.Parallel()
	trueType := "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 100 /Widths " + widths1000(69) + " >>"
	cairo := "<< /Type /Font /Subtype /Type3 /FontMatrix [1 0 0 1 0 0] /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 100 /Widths [" +
		strings.TrimSpace(strings.Repeat("1 ", 69)) + "] >>"
	for _, tc := range []struct{ name, font, content, want string }{
		{"type3 in text space", cairo, "(AB) Tj 20 0 Td (CD) Tj", "ABCD"},
		{"type3 in text space, gap", cairo, "(AB) Tj 23 0 Td (CD) Tj", "AB CD"},
		{"Tw without a space", trueType, "5 Tw (AB) Tj 23 0 Td (CD) Tj", "AB CD"},
		{"TJ under Tz continues", trueType, "50 Tz [(AB) -1000 (CD)] TJ 25 0 Td (EF) Tj", "AB CDEF"},
		{"TJ under Tz, gap", trueType, "50 Tz [(AB) -1000 (CD)] TJ 28 0 Td (EF) Tj", "AB CD EF"},
	} {
		got := pageLines(t, buildPDF(t, nil, tc.font, false, "BT /F1 10 Tf 100 700 Td "+tc.content+" ET"))
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
