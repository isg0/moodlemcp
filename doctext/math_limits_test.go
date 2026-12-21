// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// limitPage sets the pages of the tests below at font size s, the way
// pdfTeX sets a display with Computer Modern: text in Helvetica stands
// in for CMR, the operator is a glyph of CMEX10 shown at its top, the
// limits are set at script size (0.7 s) with TeX's spacing (The TeXbook,
// appendix G, rule 13a).
type limitPage struct {
	mpage
	s, ss float64
}

func newLimitPage(s float64) *limitPage { return &limitPage{s: s, ss: 0.7 * s} }

// display shows operator o centered at mid on baseline base with its
// limits, each given as the runs TeX ships it in (math italic and roman
// are fonts of their own: "i" and "=1" are two runs), and gives its top
// and bottom.
func (p *limitPage) display(mid, base float64, o bigOp, lower, upper []string) (top, bot float64) {
	s, ss := p.s, p.ss
	top = base + texAxis*s + o.d*s/2
	bot = top - o.d*s
	if len(upper) > 0 {
		p.pieces(mid, top+max(texXi9*s, texXi11*s), upper)
	}
	p.op(mid-o.w*s/2, top, s, o)
	if len(lower) > 0 {
		p.pieces(mid, bot-max(texXi12*s, texXi10*s+0.683*ss), lower)
	}
	return top, bot
}

// pieces shows the runs of a limit side by side, centered at mid on
// baseline y; a piece that starts with "_" is lowered as a subscript of
// the piece before it, at scriptscript size.
func (p *limitPage) pieces(mid, y float64, ps []string) {
	ss, sss := p.ss, 0.5*p.s
	w := 0.0
	for _, t := range ps {
		if strings.HasPrefix(t, "_") {
			w += width(t[1:], sss)
		} else {
			w += width(t, ss)
		}
	}
	x := mid - w/2
	for _, t := range ps {
		if strings.HasPrefix(t, "_") {
			x = p.txt(x, y-texSub1*ss, sss, t[1:])
		} else {
			x = p.txt(x, y, ss, t)
		}
	}
}

// textSum shows Symbol's summation set 1.5 times as large as the text,
// standing on baseline y (Word's equation editor and LibreOffice Math
// set ∑ from a text font, larger, not from an extension font), with its
// limits centered over and under it; it gives the glyph's width.
func (p *limitPage) textSum(x, y float64, lower, upper string) float64 {
	s, ss := p.s, p.ss
	big := 1.5 * s
	fmt.Fprintf(&p.b, "BT /F3 %.3f Tf 1 0 0 1 %.3f %.3f Tm (\\345) Tj ET\n", big, x, y)
	w := 0.713 * big
	if upper != "" {
		p.txt(x+w/2-width(upper, ss)/2, y+0.8*big, ss, upper)
	}
	if lower != "" {
		p.txt(x+w/2-width(lower, ss)/2, y-0.25*big-0.6*s, ss, lower)
	}
	return w
}

// A big operator with its limits needs no text beside it to take them:
// lecture notes define the notation on a display line of its own
// ("The notation ∑_{i=1}^{n} ..."), and a display may open a page. Each
// time the student must read the operator with both limits, not the
// limits as stray lines of their own ("n", "∑", "i=1") or nothing at
// all; the lines around stay as they are.
func TestPDFOperatorWithoutTextBeside(t *testing.T) {
	t.Parallel()
	x0, y0 := 72.0, 600.0
	for _, s := range []float64{8, 10, 12} {
		for _, tc := range []struct {
			name  string
			build func(p *limitPage)
			want  string
		}{
			// \[ \sum_{i=1}^{n} \] between two lines of text (pdfTeX, CMEX10).
			{"extension font, both limits", func(p *limitPage) {
				p.txt(x0, y0+3*s, s, "The notation")
				p.display(x0+8*s, y0, sumDisp, []string{"i=1"}, []string{"n"})
				p.txt(x0, y0-3*s, s, "is a sum.")
			}, "The notation\n∑_{i=1}^{n}\nis a sum."},
			// \[ \sum^{n} \]: only an upper limit.
			{"extension font, upper limit only", func(p *limitPage) {
				p.txt(x0, y0+3*s, s, "The notation")
				p.display(x0+8*s, y0, sumDisp, nil, []string{"n"})
				p.txt(x0, y0-3*s, s, "is a sum.")
			}, "The notation\n∑^{n}\nis a sum."},
			// \[ \prod_{k=1} \]: only a lower limit.
			{"extension font, lower limit only", func(p *limitPage) {
				p.txt(x0, y0+3*s, s, "The notation")
				p.display(x0+8*s, y0, prodDisp, []string{"k=1"}, nil)
				p.txt(x0, y0-3*s, s, "is a product.")
			}, "The notation\n∏_{k=1}\nis a product."},
			// The display opens the page: its upper limit is the first line
			// and the first run of the page.
			{"display at the top of the page", func(p *limitPage) {
				p.display(x0+8*s, y0, sumDisp, []string{"i=1"}, []string{"n"})
				p.txt(x0, y0-3*s, s, "is a sum.")
			}, "∑_{i=1}^{n}\nis a sum."},
			// Word's equation editor: ∑ of a text font, larger than the text.
			{"text font, both limits", func(p *limitPage) {
				p.txt(x0, y0+3*s, s, "The notation")
				p.textSum(x0+8*s, y0, "i=1", "n")
				p.txt(x0, y0-3*s, s, "is a sum.")
			}, "The notation\n∑_{i=1}^{n}\nis a sum."},
			{"text font at the top of the page", func(p *limitPage) {
				p.textSum(x0+8*s, y0, "i=1", "n")
				p.txt(x0, y0-3*s, s, "is a sum.")
			}, "∑_{i=1}^{n}\nis a sum."},
		} {
			t.Run(fmt.Sprintf("%s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				p := newLimitPage(s)
				tc.build(p)
				got := readAll(t, extract(t, pdfWith(t, mathFonts, "", p.b.String())))
				if got != "[page 1]\n"+tc.want+"\n" {
					t.Errorf("got %q, want %q", got, tc.want)
				}
			})
		}
	}
}

// pdfTeX ships a limit in as many runs as it has fonts: "i=1" under a
// sum is "i" in math italic (CMMI7) and "=1" in roman (CMR7), and
// "k=k_0" adds a lowered "0" at scriptscript size. The whole row is the
// limit; a student who reads "∑_{i}" with "=1" left on a line of its own
// gets the bounds of the sum wrong.
func TestPDFLimitsOfSeveralRuns(t *testing.T) {
	t.Parallel()
	x0, y0 := 72.0, 600.0
	for _, s := range []float64{8, 10, 12} {
		for _, tc := range []struct {
			name         string
			o            bigOp
			lower, upper []string
			want         string
		}{
			{"italic and roman", sumDisp, []string{"i", "=1"}, []string{"n"}, "x = ∑_{i=1}^{n} a holds"},
			{"three pieces", sumDisp, []string{"i", "=", "1"}, []string{"n"}, "x = ∑_{i=1}^{n} a holds"},
			{"upper limit of two runs", prodDisp, []string{"k", "=1"}, []string{"m", "+1"}, "x = ∏_{k=1}^{m+1} a holds"},
			{"lowered piece", sumDisp, []string{"k", "=k", "_0"}, []string{"n"}, "x = ∑_{k=k_{0}}^{n} a holds"},
		} {
			t.Run(fmt.Sprintf("%s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				p := newLimitPage(s)
				p.txt(x0, y0+3*s, s, "Some text before it.")
				x := p.txt(x0+4*s, y0, s, "x = ")
				w := 2.5 * s
				p.display(x+w/2, y0, tc.o, tc.lower, tc.upper)
				p.txt(x+w+0.17*s, y0, s, "a holds")
				p.txt(x0, y0-3*s, s, "Some text after it.")
				got := readAll(t, extract(t, pdfWith(t, mathFonts, "", p.b.String())))
				want := "Some text before it.\n" + tc.want + "\nSome text after it."
				if got != "[page 1]\n"+want+"\n" {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}

// A script in the line under an operator is no limit: when a paragraph
// shows "the sum \(\displaystyle\sum^{n}\) of the terms" (pdfTeX), the
// next line ("where a_i is a term") may come close enough that the
// subscript "i" stands centered right under the sum, where a lower limit
// would. Read as "∑_{i}^{n}", the student gets a lower bound the author
// never wrote and the next line loses its subscript.
func TestPDFScriptOfNextLineIsNoLimit(t *testing.T) {
	t.Parallel()
	x0, y0 := 72.0, 600.0
	for _, s := range []float64{8, 10, 12} {
		for _, gap := range []float64{0.9, 1.5} {
			t.Run(fmt.Sprintf("%g/%g", gap, s), func(t *testing.T) {
				t.Parallel()
				p := newLimitPage(s)
				p.txt(x0, y0+3*s, s, "Some text before it, and")
				x := p.txt(x0, y0, s, "the sum ")
				mid := x + sumDisp.w*s/2
				_, bot := p.display(mid, y0, sumDisp, nil, []string{"n"})
				p.txt(x+sumDisp.w*s+0.17*s, y0, s, "of the terms")
				// The next line, its subscript "i" centered under the sum.
				y := bot - gap*s
				e := p.txt(mid-width("i", p.ss)/2-width("where a", s), y, s, "where a")
				e = p.txt(e, y-texSub1*s, p.ss, "i")
				p.txt(e, y, s, " is a term")
				got := readAll(t, extract(t, pdfWith(t, mathFonts, "", p.b.String())))
				want := "Some text before it, and\nthe sum ∑^{n} of the terms\nwhere a_{i} is a term"
				if got != "[page 1]\n"+want+"\n" {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}
