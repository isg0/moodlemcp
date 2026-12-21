// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"testing"
)

// Scripts on a big closing bracket, \Bigl( a + b \Bigr)^{2}_{i} as pdfTeX
// sets it with CMEX10: the superscript sits by the bracket's top, far
// above the line's script band, the subscript by its bottom, far below.
// They are the bracket's scripts; a student must not see "2" and "i" on
// lines of their own, nor the square as a subscript.
func TestPDFScriptsOfBigDelimiter(t *testing.T) {
	t.Parallel()
	x0, y0 := 72.0, 600.0
	for _, s := range []float64{8, 10, 12} {
		for _, tc := range []struct {
			name string
			sub  bool
			want string
		}{
			{"superscript", false, "so (a + b)^{2} = c"},
			{"superscript and subscript", true, "so (a + b)_{i}^{2} = c"},
		} {
			t.Run(fmt.Sprintf("%s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				ss := 0.7 * s
				p := &mpage{}
				p.txt(x0, y0+4*s, s, "Text before.")
				x := p.txt(x0, y0, s, "so ")
				// \Bigg parentheses, 3 font sizes tall, centered on the axis.
				top := y0 + texAxis*s + 1.5*s
				x = p.delim(x, top, s, 18, 0.736)
				x = p.txt(x, y0, s, "a + b")
				x = p.delim(x, top, s, 19, 0.736)
				e := p.txt(x, top-0.25*s, ss, "2")
				if tc.sub {
					e = max(e, p.txt(x, top-3*s+0.2*s, ss, "i"))
				}
				p.txt(e+0.2*s, y0, s, "= c")
				p.txt(x0, y0-4*s, s, "Text after.")
				got := readAll(t, extract(t, pdfWith(t, mathFonts, "", p.b.String())))
				want := "Text before.\n" + tc.want + "\nText after."
				if got != "[page 1]\n"+want+"\n" {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}

// Staggered indices of a tensor, R^{a}{}_{bcd} (the Riemann tensor in a
// physics or geometry script): the subscript starts right of the
// superscript, not under it. The order stays as written, upper index
// first: "R_{bcd}^{a}" would be another tensor, R_{bcd}{}^{a}.
func TestPDFStaggeredTensorIndices(t *testing.T) {
	t.Parallel()
	x0, y0 := 72.0, 600.0
	for _, s := range []float64{8, 10, 12} {
		for _, tc := range []struct {
			name, before, after, want string
		}{
			// The tensor begins the line: "R" is its first byte.
			{"at the line start", "", "is the curvature", "R^{a}_{bcd} is the curvature"},
			{"inside a line", "so ", "holds", "so R^{a}_{bcd} holds"},
		} {
			t.Run(fmt.Sprintf("%s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				ss := 0.7 * s
				p := &mpage{}
				x := p.txt(x0, y0, s, tc.before+"R")
				x = p.txt(x, y0+texSup2*s, ss, "a")
				x = p.txt(x, y0-texSub2*s, ss, "bcd")
				p.txt(x+0.2*s, y0, s, tc.after)
				got := readAll(t, extract(t, pdfWith(t, mathFonts, "", p.b.String())))
				if got != "[page 1]\n"+tc.want+"\n" {
					t.Errorf("got %q, want %q", got, tc.want)
				}
			})
		}
	}
}
