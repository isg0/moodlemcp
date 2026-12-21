// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"testing"
)

// Fractions where the lines around them are rewritten, set as pdfTeX
// sets \frac with Computer Modern (rule 15 of The TeXbook, appendix G):
// an inline fraction that begins a line (the line reads its parts as
// scripts before any text, "^{n}_{m} is ..."), two fractions in one
// line whose numerators are the same letter, and a displayed fraction
// whose parts stand on lines of their own followed by a display with a
// sum, whose limits are placed after the fraction's lines are gone. A
// student must read "n/m", "a/b + a/c" and the sum with both limits; a
// wrong offset puts the bar on the wrong "a" or leaves the parts as
// scripts, and a wrong line count moves the limits to another line.
func TestPDFFractionsInRewrittenLines(t *testing.T) {
	t.Parallel()
	x0, y0 := 72.0, 600.0
	for _, s := range []float64{8, 10, 12} {
		sp := word(" ", s)
		for _, tc := range []struct {
			name  string
			build func() string
			want  string
		}{
			{"inline fraction begins the line", func() string {
				p := &tex{}
				p.line(x0, y0, frac(sized("n"), sized("m"), s, false), sp, word("is the ratio of n to m", s))
				return p.b.String()
			}, "n/m is the ratio of n to m"},
			{"two fractions with the same numerator", func() string {
				p := &tex{}
				p.line(x0, y0, frac(sized("a"), sized("b"), s, false), word(" + ", s), frac(sized("a"), sized("c"), s, false),
					word(" holds", s))
				return p.b.String()
			}, "a/b + a/c holds"},
			{"displayed fraction, then a sum with limits", func() string {
				p := &tex{}
				p.line(x0, y0+4*s, word("Some text before it.", s))
				p.line(x0+4*s, y0, word("x = ", s), frac(sized("a"), sized("b"), s, true), word("  and", s))
				q := newLimitPage(s)
				q.b.WriteString(p.b.String())
				y := y0 - 5*s
				x := q.txt(x0+4*s, y, s, "y = ")
				q.display(x+1.2*s, y, sumDisp, []string{"i=1"}, []string{"n"})
				q.txt(x+2.4*s, y, s, "i")
				q.txt(x0, y-4*s, s, "Some text after it.")
				return q.b.String()
			}, "Some text before it.\nx = a/b and\ny = ∑_{i=1}^{n} i\nSome text after it."},
		} {
			t.Run(fmt.Sprintf("%s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				got := readAll(t, extract(t, pdfWith(t, mathFonts, "", tc.build())))
				if got != "[page 1]\n"+tc.want+"\n" {
					t.Errorf("got %q, want %q", got, tc.want)
				}
			})
		}
	}
}
