// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"strings"
	"testing"
)

// A frame drawn tight around a word, a Word text box border, an
// \fbox, or a table cell stroked as one rectangle, is a drawing. Its
// bottom edge lies between the framed word and the line below, like a
// fraction bar would, but its sides meet that edge, so the two lines
// stay apart and do not read as "Note/Body". The same holds for a frame
// stroked as four separate lines and for a frame under the text.
func TestPDFTightFrameIsNoFractionBar(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, frame string }{
		{"stroked rectangle", "0.5 w 71 696 22 13 re S\n"},
		{"stroked lines", "0.5 w 71 696 m 93 696 l S 93 696 m 93 709 l S 93 709 m 71 709 l S 71 709 m 71 696 l S\n"},
		{"sides drawn upward", "0.5 w 71 696 m 93 696 l S 71 696 m 71 709 l S 93 696 m 93 709 l S\n"},
		{"sides drawn downward", "0.5 w 71 696 m 93 696 l S 71 709 m 71 696 l S 93 709 m 93 696 l S\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := barPage(t, tc.frame+"BT /F1 10 Tf 72 700 Td (Note) Tj ET\nBT /F1 10 Tf 72 686 Td (Body) Tj ET\n")
			if strings.Contains(got, "/") || !strings.Contains(got, "Note\nBody") {
				t.Errorf("got %q, want the lines Note and Body", got)
			}
		})
	}
	// A frame around the lower word: its top edge lies between the two
	// lines.
	got := barPage(t, "BT /F1 10 Tf 72 700 Td (Note) Tj ET\n0.5 w 71 683 22 13 re S\nBT /F1 10 Tf 72 686 Td (Body) Tj ET\n")
	if strings.Contains(got, "/") || !strings.Contains(got, "Note\nBody") {
		t.Errorf("frame below: got %q, want the lines Note and Body", got)
	}
}

// Producers draw under a transformation: a browser printing a page
// with KaTeX or MathJax (Moodle's own filters) to PDF flips the y axis
// and translates; Word and LibreOffice translate each object; LaTeX's
// rotating and pdflscape packages turn a sideways table by 90 degrees.
// A fraction bar drawn so still lands under its numerator.
func TestPDFFractionBarUnderTransformation(t *testing.T) {
	t.Parallel()
	page := func(bar string) string {
		return "BT /F1 10 Tf 72 700 Td (larger than ) Tj ET\nBT /F1 7 Tf 133 704 Td (n) Tj ET\n" + bar +
			"\nBT /F1 7 Tf 133 696.5 Td (m) Tj ET\nBT /F1 10 Tf 139 700 Td (is) Tj ET\n"
	}
	// Each draws the bar at x 132.5-137, y 701.5-701.9 on the page.
	for _, tc := range []struct{ name, bar string }{
		{"translated", "q 1 0 0 1 100 200 cm 32.5 501.5 4.5 0.4 re f Q"},
		{"flipped like a browser", "q 1 0 0 -1 0 792 cm 132.5 90.1 4.5 0.4 re f Q"},
		{"turned by 90 degrees", "q 0 1 -1 0 800 0 cm 701.5 663 0.4 4.5 re f Q"},
		{"turned and stroked", "q 0 1 -1 0 800 0 cm 0.4 w 701.7 663 m 701.7 667.5 l S Q"},
		{"turned by 270 degrees", "q 0 -1 1 0 0 800 cm 98.1 132.5 0.4 4.5 re f Q"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := barPage(t, page(tc.bar)); !strings.Contains(got, "larger than n/m is") {
				t.Errorf("got %q, want %q", got, "larger than n/m is")
			}
		})
	}
}

// Text matrices compose with the page's transformation. Tesseract,
// which makes the text layer of many scanned exercise sheets, writes
// each line of a skewed scan with a rotated text matrix, and the scan
// software places the page with a matrix of its own; the product must
// be exact in every entry or the words of the line land elsewhere.
func TestMatrixProduct(t *testing.T) {
	t.Parallel()
	// A line rotated by about 11.5 degrees at 10 points, then a
	// scaled, slightly turned placement of the page.
	line := [6]float64{9.8, 2, -2, 9.8, 72, 700}
	place := [6]float64{0.72, 0.1, -0.1, 0.72, 100, 20}
	want := [6]float64{6.856, 2.42, -2.42, 6.856, 81.84, 531.2}
	got := mul(line, place)
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("mul = %v, want %v", got, want)
		}
	}
	if mul(identity, place) != place || mul(line, identity) != line {
		t.Error("identity changes a matrix")
	}
}
