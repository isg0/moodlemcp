// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// The test matrix below sets formulas the way TeX does (The TeXbook,
// appendix G: rules 9 and 15), at every font size from 6 to 20 points,
// inline and displayed, and checks what the drawn bars read as. Text is
// in Helvetica without widths (every glyph half the font size wide); the
// glyph heights are those of Computer Modern, which the reader does not
// know, so its estimates are tested against other numbers than its own.

// tex is a page being set: its content stream.
type tex struct {
	b strings.Builder
}

// texSize: the font sizes of the matrix.
var texSizes = []float64{6, 7, 8, 9, 10, 11, 12, 14, 17, 20}

// cmHeight and cmDepth are a text's height and depth in Computer Modern,
// in font sizes.
func cmHeight(t string) float64 {
	h := 0.0
	for _, c := range t {
		switch {
		case strings.ContainsRune("()", c):
			h = max(h, 0.75)
		case strings.ContainsRune("bdfhklt", c):
			h = max(h, 0.694)
		case strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", c):
			h = max(h, 0.683)
		case c == '+':
			h = max(h, 0.583)
		case c == '=':
			h = max(h, 0.367)
		case c != ' ':
			h = max(h, 0.431)
		}
	}
	return h
}

func cmDepth(t string) float64 {
	d := 0.0
	for _, c := range t {
		switch {
		case strings.ContainsRune("()", c):
			d = max(d, 0.25)
		case strings.ContainsRune("gjpqy", c):
			d = max(d, 0.194)
		case c == '+':
			d = max(d, 0.083)
		}
	}
	return d
}

// width is a text's width at size s.
func width(t string, s float64) float64 { return 0.5 * s * float64(len([]rune(t))) }

// text sets t from x on baseline y at size s and gives where it ends.
func (p *tex) text(x, y, s float64, t string) float64 {
	esc := strings.NewReplacer("(", `\(`, ")", `\)`).Replace(t)
	fmt.Fprintf(&p.b, "BT /F1 %.3f Tf %.3f %.3f Td (%s) Tj ET\n", s, x, y, esc)
	return x + width(t, s)
}

// rule draws a filled bar from x0 to x1 between y0 and y1.
func (p *tex) rule(x0, y0, x1, y1 float64) {
	fmt.Fprintf(&p.b, "%.3f %.3f %.3f %.3f re f\n", x0, y0, x1-x0, y1-y0)
}

// texBox is a formula set at a size: its width, height and depth, and
// how to draw it from x on baseline y.
type texBox struct {
	w, h, d float64
	draw    func(p *tex, x, y float64)
}

// word is text as a box.
func word(t string, s float64) texBox {
	return texBox{w: width(t, s), h: cmHeight(t) * s, d: cmDepth(t) * s, draw: func(p *tex, x, y float64) { p.text(x, y, s, t) }}
}

// row is boxes side by side.
func row(bs ...texBox) texBox {
	r := texBox{}
	for _, b := range bs {
		r.w += b.w
		r.h, r.d = max(r.h, b.h), max(r.d, b.d)
	}
	r.draw = func(p *tex, x, y float64) {
		for _, b := range bs {
			b.draw(p, x, y)
			x += b.w
		}
	}
	return r
}

// overline is TeX's rule 9: a rule of thickness θ = 0.04 s at 3θ above
// the box, with θ of space above it.
func overline(b texBox, s float64) texBox {
	th := 0.04 * s
	return texBox{w: b.w, h: b.h + 5*th, d: b.d, draw: func(p *tex, x, y float64) {
		b.draw(p, x, y)
		p.rule(x, y+b.h+3*th, x+b.w, y+b.h+4*th)
	}}
}

// frac is TeX's rule 15 at size s (the size of the line it stands in):
// displayed, the parts keep the size and lie further apart; inline
// (text style) they are set at 0.7 s. The parts are made at their size
// by num and den; the bar is as long as the wider part, plus the null
// delimiter space (0.12 s) on both sides outside it.
func frac(num, den func(s float64) texBox, s float64, display bool) texBox {
	th, axis := 0.04*s, 0.25*s
	ps, u, v, phi := 0.7*s, 0.394*s, 0.345*s, th
	if display {
		ps, u, v, phi = s, 0.677*s, 0.686*s, 3*th
	}
	n, d := num(ps), den(ps)
	if c := (u - n.d) - (axis + th/2); c < phi {
		u += phi - c
	}
	if c := (axis - th/2) - (d.h - v); c < phi {
		v += phi - c
	}
	w := max(n.w, d.w)
	pad := 0.12 * s
	return texBox{w: w + 2*pad, h: u + n.h, d: v + d.d, draw: func(p *tex, x, y float64) {
		n.draw(p, x+pad+(w-n.w)/2, y+u)
		d.draw(p, x+pad+(w-d.w)/2, y-v)
		p.rule(x+pad, y+axis-th/2, x+pad+w, y+axis+th/2)
	}}
}

// sized makes a box maker of a fixed text.
func sized(t string) func(s float64) texBox { return func(s float64) texBox { return word(t, s) } }

// line sets boxes from x on baseline y.
func (p *tex) line(x, y float64, bs ...texBox) {
	row(bs...).draw(p, x, y)
}

// barCase is one formula of the matrix at one size: its page and what it
// must and must not read as.
type barCase struct {
	name     string
	content  string
	wants    []string
	notWants []string
}

// texCases makes the cases of one size s.
func texCases(s float64) []barCase {
	var cs []barCase
	add := func(name string, build func(p *tex), wants []string, notWants ...string) {
		p := &tex{}
		build(p)
		cs = append(cs, barCase{fmt.Sprintf("%s/%g", name, s), p.b.String(), wants, notWants})
	}
	sp := word(" ", s)
	x0, y0 := 72.0, 600.0
	for _, lead := range []float64{1.0, 1.2} {
		l := lead * s
		// An inline fraction between a line above and a line below whose
		// words lie over and under it.
		// Each word is a string of its own, and short words lie right
		// over and under the fraction.
		add(fmt.Sprintf("inline fraction between lines %g", lead), func(p *tex) {
			fx := x0 + width("so ", s)
			for i, w := range []string{"the", "a", "line"} {
				p.text(fx+(float64(i)-1)*2*s, y0+l, s, w)
			}
			p.line(x0, y0, word("so", s), sp, frac(sized("n"), sized("m"), s, false), sp, word("is", s))
			for i, w := range []string{"and", "a", "line"} {
				p.text(fx+(float64(i)-1)*2.5*s, y0-l, s, w)
			}
		}, []string{"so n/m is", "the a line", "and a line"}, "‾", barMarker)
		// The overline in a line under an overline of the line above,
		// both over the same place.
		add(fmt.Sprintf("overlines on adjacent lines %g", lead), func(p *tex) {
			p.line(x0, y0+l, word("(a) M + ", s), overline(word("M", s), s), word(" = U", s))
			p.line(x0, y0, word("(b) M x ", s), overline(word("M", s), s), word(" = 0", s))
		}, []string{"(a) M + ‾M = U", "(b) M x ‾M = 0"}, barMarker)
		// A fraction on one line, an overline right under it on the
		// next.
		add(fmt.Sprintf("fraction over overline %g", lead), func(p *tex) {
			p.line(x0, y0+l, word("so ", s), frac(sized("a"), sized("b"), s, false), word(" holds", s))
			p.line(x0, y0, word("so", s), overline(word("M", s), s), word(" holds", s))
		}, []string{"so a/b holds", "so‾M holds"}, barMarker)
		// An underline, a whole underlined line and a struck word
		// with lines of body text right after them.
		add(fmt.Sprintf("underlines and strikes %g", lead), func(p *tex) {
			x := p.text(x0, y0+2*l, s, "see ")
			e := p.text(x, y0+2*l, s, "the rules")
			p.text(e, y0+2*l, s, " first")
			p.rule(x, y0+2*l-0.14*s, e, y0+2*l-0.1*s)
			e = p.text(x0, y0+l, s, "Heading")
			p.rule(x0, y0+l-0.14*s, e, y0+l-0.1*s)
			x = p.text(x0, y0, s, "old ")
			e = p.text(x, y0, s, "price")
			p.text(e, y0, s, " and the body text goes on")
			p.rule(x, y0+0.22*s, e, y0+0.26*s)
			p.text(x0, y0-l, s, "and more body text below")
		}, []string{"see the rules first", "Heading", "old price and the body"}, "‾", "/", barMarker)
	}
	// Nested overlines: "‾‾M" and "‾‾‾M", and over parentheses
	// around an overline "‾(‾M)".
	for depth := 1; depth <= 3; depth++ {
		want := strings.Repeat("‾", depth) + "M"
		add(fmt.Sprintf("overline depth %d", depth), func(p *tex) {
			b := word("M", s)
			for range depth {
				b = overline(b, s)
			}
			p.line(x0, y0, word("then ", s), b, word(" = N", s))
		}, []string{"then " + want + " = N"}, barMarker)
	}
	add("overline over parentheses", func(p *tex) {
		p.line(x0, y0, word("so ", s), overline(row(word("(", s), overline(word("M", s), s), word(")", s)), s), word(" = M", s))
	}, []string{"so ‾(‾M) = M"}, barMarker)
	add("overline of a union", func(p *tex) {
		p.line(x0, y0, overline(word("M + N", s), s), word(" = ", s), overline(word("M", s), s), word(" x ", s),
			overline(word("N", s), s))
	}, []string{"‾(M + N) = ‾M x ‾N"}, barMarker)
	for _, display := range []bool{false, true} {
		kind := "inline"
		if display {
			kind = "display"
		}
		add(kind+" fraction", func(p *tex) {
			p.line(x0, y0, word("x = ", s), frac(sized("a + b"), sized("2"), s, display), word(" + 1", s))
		}, []string{"x = (a + b)/2 + 1"}, "‾", barMarker)
		// A fraction inside an overline, overlines inside a fraction.
		add(kind+" fraction in an overline", func(p *tex) {
			p.line(x0, y0, word("so ", s), overline(frac(sized("a"), sized("b"), s, display), s), word(" holds", s))
		}, []string{"so ‾(a/b) holds"}, barMarker)
		add(kind+" overlines in a fraction", func(p *tex) {
			over := func(t string) func(float64) texBox {
				return func(ps float64) texBox { return overline(word(t, ps), ps) }
			}
			p.line(x0, y0, word("so ", s), frac(over("a"), over("b"), s, display), word(" and ", s),
				frac(over("c"), sized("d"), s, display), word(" hold", s))
		}, []string{"so ‾a/‾b and ‾c/d hold"}, barMarker)
		add(kind+" nested fraction", func(p *tex) {
			inner := func(ps float64) texBox { return frac(sized("a"), sized("b"), ps, false) }
			p.line(x0, y0, word("so ", s), frac(inner, sized("c"), s, display), word(" holds", s))
		}, []string{"so (a/b)/c holds"}, barMarker)
	}
	// A table drawn with rules: a grid whose rules meet, the header
	// rule of a table without vertical rules, and a rule under one
	// cell (wider than its text by the cell's padding). Inside a cell
	// an overline and a fraction are still read.
	add("table rules", func(p *tex) {
		top, mid, bot := y0+1.5*s, y0-0.4*s, y0-2*s
		xs := []float64{x0 - 0.5*s, x0 + 6*s, x0 + 12*s}
		for _, x := range xs {
			p.rule(x, bot, x+0.04*s, top)
		}
		for _, y := range []float64{top, mid, bot} {
			p.rule(xs[0], y, xs[2]+0.04*s, y+0.04*s)
		}
		p.line(x0, y0+0.3*s, word("Set", s))
		p.line(x0+6.5*s, y0+0.3*s, word("Value", s))
		p.line(x0, y0-1.5*s, overline(word("M", s), s))
		p.line(x0+6.5*s, y0-1.5*s, frac(sized("n"), sized("m"), s, false))
		// A table without vertical rules, below.
		ty := y0 - 6*s
		p.text(x0, ty, s, "Name")
		p.text(x0+10*s, ty, s, "Count")
		p.rule(x0, ty-0.4*s, x0+16*s, ty-0.36*s)
		p.text(x0, ty-1.4*s, s, "Alice")
		p.text(x0+10*s, ty-1.4*s, s, "42")
		// One header cell with a rule under it, wider than the text.
		p.text(x0+2*s, ty-4*s, s, "Results")
		p.rule(x0+1.4*s, ty-4.4*s, x0+6.1*s, ty-4.36*s)
		p.text(x0+3*s, ty-5.4*s, s, "A")
		p.text(x0+9*s, ty-5.4*s, s, "B")
	}, []string{"Set Value", "‾M", "n/m", "Name Count", "Alice 42", "Results", "A B"}, barMarker)
	// Rules across the page (\hrule, a separator) between paragraphs.
	add("page rules", func(p *tex) {
		p.text(x0, y0+1.2*s, s, "end of one part.")
		p.rule(x0, y0+0.4*s, x0+468, y0+0.44*s)
		p.text(x0, y0-0.8*s, s, "Start of the next part.")
		p.rule(x0, y0-1.6*s, x0+40*s, y0-1.56*s)
		p.text(x0, y0-2.8*s, s, "After the rule.")
	}, []string{"end of one part.", "Start of the next part.", "After the rule."}, "‾", "/", barMarker)
	// A bar over part of one string splits it where a glyph ends; the
	// part closes up with what follows, so it is set off.
	add("bar over part of a string", func(p *tex) {
		x := p.text(x0, y0, s, "so ")
		p.text(x, y0, s, "AB")
		p.rule(x, y0+0.8*s, x+width("A", s), y0+0.84*s)
		p.text(x+width("AB", s), y0, s, " holds")
	}, []string{"so ‾(A)B holds"}, barMarker)
	// One that ends inside a glyph cannot be split there: it is marked,
	// not dropped.
	add("bar ending inside a glyph", func(p *tex) {
		x := p.text(x0, y0, s, "so ")
		p.text(x, y0, s, "ABCD")
		p.rule(x, y0+0.8*s, x+1.35*width("A", s), y0+0.84*s)
		p.text(x+width("ABCD", s), y0, s, " holds")
	}, []string{"so " + barMarker + "ABCD holds"}, "‾")
	return cs
}

// TestPDFBarMatrix runs the matrix at every size.
func TestPDFBarMatrix(t *testing.T) {
	t.Parallel()
	for _, s := range texSizes {
		for _, tc := range texCases(s) {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got := barPage(t, tc.content)
				for _, w := range tc.wants {
					if !strings.Contains(got, w) {
						t.Errorf("got %q, want %q", got, w)
					}
				}
				for _, nw := range tc.notWants {
					if strings.Contains(got, nw) {
						t.Errorf("got %q, want no %q", got, nw)
					}
				}
			})
		}
	}
}
