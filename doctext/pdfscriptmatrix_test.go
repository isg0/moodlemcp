// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// The test matrix below sets scripts and big operators the way TeX does
// (The TeXbook, appendix G: rules 13, 13a, 17 and 18, with the font
// parameters of Computer Modern), at every font size from 6 to 20
// points, and checks what they read as. Text is in Helvetica without
// widths (every glyph half the font size wide); big operators are
// glyphs of an extension font (CMEX10: shown at their top, hanging
// below), primes those of a symbol font (CMSY10), and a big operator of
// another font is Symbol's summation set larger than the text.

// The fonts of the matrix: F1 Helvetica, F2 an extension font, F3
// Symbol, F4 a symbol font with a prime.
var mathFonts = map[string]string{
	"F1": helv,
	"F2": cmexFont("CMEX10"),
	"F3": "<< /Type /Font /Subtype /Type1 /BaseFont /Symbol /FirstChar 229 /LastChar 229 /Widths [713] >>",
	"F4": "<< /Type /Font /Subtype /Type1 /BaseFont /CMSY10 /FirstChar 48 /LastChar 112 /Widths [275 " +
		strings.Repeat("0 ", 63) + "833] /Encoding << /Type /Encoding /Differences [48 /prime 112 /radical] >> >>",
}

// cmexFont is an extension font of TeX named name: the operators and
// delimiters the matrix shows (codes 80 to 91, and the delimiters 0 and
// 1 at the size \big, 18 and 19 at \Bigg).
func cmexFont(name string) string {
	w := make([]string, 92)
	for i := range w {
		w[i] = "0"
	}
	for c, v := range map[int]string{0: "458", 1: "458", 18: "736", 19: "736", 80: "1056", 81: "944", 82: "556", 83: "833",
		88: "1444", 89: "1278", 90: "556", 91: "1111"} {
		w[c] = v
	}
	return "<< /Type /Font /Subtype /Type1 /BaseFont /" + name + " /FirstChar 0 /LastChar 91 /Widths [" + strings.Join(w, " ") +
		"] /Encoding << /Type /Encoding /Differences [0 /parenleftbig /parenrightbig 18 /parenleftBigg /parenrightBigg " +
		"80 /summationtext /producttext /integraltext /uniontext 88 /summationdisplay /productdisplay " +
		"/integraldisplay /uniondisplay] >> >>"
}

// bigOp is a glyph of the extension font: its code, width, depth below
// its top and italic correction, in font sizes.
type bigOp struct {
	code       byte
	w, d, ital float64
}

var (
	sumText  = bigOp{'P', 1.056, 1.0, 0}
	sumDisp  = bigOp{'X', 1.444, 1.4, 0}
	prodDisp = bigOp{'Y', 1.278, 1.4, 0}
	intText  = bigOp{'R', 0.556, 1.111, 0.194}
	intDisp  = bigOp{'Z', 0.556, 2.222, 0.444}
	cupDisp  = bigOp{'[', 1.111, 1.4, 0}
)

// mpage is a page being set: its content stream.
type mpage struct{ b strings.Builder }

// txt sets t in Helvetica from x on baseline y at size s and gives where
// it ends.
func (p *mpage) txt(x, y, s float64, t string) float64 {
	esc := strings.NewReplacer("(", `\(`, ")", `\)`).Replace(t)
	fmt.Fprintf(&p.b, "BT /F1 %.3f Tf 1 0 0 1 %.3f %.3f Tm (%s) Tj ET\n", s, x, y, esc)
	return x + width(t, s)
}

// delim shows a delimiter of the extension font (code c, width w) with
// its top at y and gives where it ends.
func (p *mpage) delim(x, top, s float64, c byte, w float64) float64 {
	fmt.Fprintf(&p.b, "BT /F2 %.3f Tf 1 0 0 1 %.3f %.3f Tm (\\%03o) Tj ET\n", s, x, top, c)
	return x + w*s
}

// op shows a glyph of the extension font with its top at y and gives
// where it ends.
func (p *mpage) op(x, top, s float64, o bigOp) float64 {
	fmt.Fprintf(&p.b, "BT /F2 %.3f Tf 1 0 0 1 %.3f %.3f Tm (%c) Tj ET\n", s, x, top, o.code)
	return x + o.w*s
}

// prime shows a prime of the symbol font and gives where it ends.
func (p *mpage) prime(x, y, s float64) float64 {
	fmt.Fprintf(&p.b, "BT /F4 %.3f Tf 1 0 0 1 %.3f %.3f Tm (0) Tj ET\n", s, x, y)
	return x + 0.275*s
}

// TeX's font parameters (in font sizes): the axis, the superscript and
// subscript shifts (sup1 display, sup2 text, sub1 alone, sub2 with a
// superscript), and the spacing of limits (xi9 to xi12).
const (
	texAxis, texSup1, texSup2, texSub1, texSub2 = 0.25, 0.413, 0.363, 0.15, 0.247
	texXi9, texXi10, texXi11, texXi12           = 0.111, 0.167, 0.2, 0.6
)

// scriptCase is one case of the matrix at one size: its page and what it
// must and must not read as.
type scriptCase struct {
	name     string
	content  string
	wants    []string
	notWants []string
}

// scriptCases makes the cases of one size s.
func scriptCases(s float64) []scriptCase {
	var cs []scriptCase
	add := func(name string, build func(p *mpage), wants []string, notWants ...string) {
		p := &mpage{}
		build(p)
		cs = append(cs, scriptCase{fmt.Sprintf("%s/%g", name, s), p.b.String(), wants, notWants})
	}
	x0, y0 := 72.0, 600.0
	ss, sss := 0.7*s, 0.5*s
	// Scripts nested 1 to 3 deep, raised and lowered: each level is set
	// against the one it is a script of (scriptscript size from the
	// second level on, as TeX does).
	for depth := 1; depth <= 3; depth++ {
		for _, sup := range []bool{true, false} {
			mark, kind := "_", "sub"
			if sup {
				mark, kind = "^", "sup"
			}
			var want strings.Builder
			want.WriteString("x")
			for k := 1; k <= depth; k++ {
				want.WriteString(mark + "{" + string(rune('a'+k-1)))
			}
			want.WriteString(strings.Repeat("}", depth))
			add(fmt.Sprintf("nested %s depth %d", kind, depth), func(p *mpage) {
				x := p.txt(x0, y0, s, "so ")
				x = p.txt(x, y0, s, "x")
				y, size := y0, s
				for k := 1; k <= depth; k++ {
					shift := texSup2 * size
					if !sup {
						shift = -texSub1 * size
					}
					y += shift
					size = max(0.7*size, sss)
					x = p.txt(x, y, size, string(rune('a'+k-1)))
				}
				p.txt(x+0.2*s, y0, s, "holds")
			}, []string{"so " + want.String() + " holds"})
		}
	}
	// A superscript of a superscript of a superscript: 2^{n^{2}} and
	// e^{x_{i}}, as in TeX's examples.
	add("mixed nesting", func(p *mpage) {
		x := p.txt(x0, y0, s, "then 2")
		x = p.txt(x, y0+texSup2*s, ss, "n")
		x = p.txt(x, y0+texSup2*s+texSup2*ss, sss, "2")
		x = p.txt(x+0.3*s, y0, s, "and e")
		x = p.txt(x, y0+texSup2*s, ss, "x")
		x = p.txt(x, y0+texSup2*s-texSub1*ss, sss, "i")
		p.txt(x+0.3*s, y0, s, "hold")
	}, []string{"then 2^{n^{2}} and e^{x_{i}} hold"})
	// A subscript and a superscript of one base: TeX shows the
	// superscript first, then the subscript under it.
	add("sub and sup on one base", func(p *mpage) {
		x := p.txt(x0, y0, s, "so x")
		e := p.txt(x, y0+texSup2*s, ss, "2")
		e = max(e, p.txt(x, y0-texSub2*s, ss, "i"))
		p.txt(e+0.2*s, y0, s, "holds")
	}, []string{"so x_{i}^{2} holds"})
	// Primes: f′ and f″ are superscripts of the prime glyph.
	add("primes", func(p *mpage) {
		x := p.txt(x0, y0, s, "so f")
		x = p.prime(x, y0+texSup2*s, ss)
		x = p.txt(x, y0, s, "(x) and f")
		x = p.prime(x, y0+texSup2*s, ss)
		x = p.prime(x, y0+texSup2*s, ss)
		x = p.txt(x, y0, s, " and g")
		e := p.prime(x, y0+texSup2*s, ss)
		e = max(e, p.txt(x, y0-texSub2*s, ss, "i"))
		p.txt(e+0.2*s, y0, s, "hold")
	}, []string{"so f'(x) and f'' and g'_{i} hold"}, "′", "^{")
	// A line begun by a superscript (a mark before it) stands on the
	// baseline of the text after it: its scripts still read.
	add("line begun by a script", func(p *mpage) {
		x := p.txt(x0, y0+texSup2*s, ss, "1")
		x = p.txt(x, y0, s, "Note on x")
		x = p.txt(x, y0+texSup2*s, ss, "2")
		p.txt(x, y0, s, " here")
	}, []string{"1Note on x^{2} here"})
	for _, lead := range []float64{1.2, 1.5} {
		l := lead * s
		// A text-style operator in a line: shown at its top, about three
		// quarters of the text's height above the baseline, with its
		// scripts beside it, and the lines around it stay whole.
		add(fmt.Sprintf("inline operator %g", lead), func(p *mpage) {
			p.txt(x0, y0+l, s, "the line above it")
			x := p.txt(x0, y0, s, "and ")
			top := y0 + texAxis*s + sumText.d*s/2
			x = p.op(x, top, s, sumText)
			e := p.txt(x, y0+(top-y0)-0.386*ss, ss, "n")
			p.txt(x, y0-(sumText.d*s-(top-y0))-0.05*ss, ss, "i=1")
			p.txt(max(e, x+width("i=1", ss))+0.17*s, y0, s, "i holds")
			p.txt(x0, y0-l, s, "the line below it")
		}, []string{"the line above it\nand ∑_{i=1}^{n} i holds\nthe line below it"})
		// An integral in a line: its superscript moved right by its
		// italic correction.
		add(fmt.Sprintf("inline integral %g", lead), func(p *mpage) {
			p.txt(x0, y0+l, s, "the line above it")
			x := p.txt(x0, y0, s, "so ")
			top := y0 + texAxis*s + intText.d*s/2
			x = p.op(x, top, s, intText)
			e := p.txt(x+intText.ital*s, top-0.386*ss, ss, "b")
			p.txt(x, top-intText.d*s-0.05*ss, ss, "a")
			p.txt(e+0.17*s, y0, s, "f dx holds")
			p.txt(x0, y0-l, s, "the line below it")
		}, []string{"the line above it\nso ∫_{a}^{b} f dx holds\nthe line below it"})
	}
	// Display operators with limits above and below, only below and only
	// above: TeX shows the upper limit, the operator and the lower limit,
	// then the text it stands in.
	limits := func(p *mpage, x, base float64, o bigOp, lower, upper string) float64 {
		top := base + texAxis*s + o.d*s/2
		bot := top - o.d*s
		w := max(o.w*s, width(lower, ss), width(upper, ss))
		mid := x + w/2
		if upper != "" {
			lb := top + max(texXi9*s, texXi11*s)
			p.txt(mid-width(upper, ss)/2, lb, ss, upper)
		}
		p.op(mid-o.w*s/2, top, s, o)
		if lower != "" {
			lb := bot - max(texXi12*s, texXi10*s+0.683*ss)
			p.txt(mid-width(lower, ss)/2, lb, ss, lower)
		}
		return x + w + 0.17*s
	}
	for _, tc := range []struct {
		name         string
		o            bigOp
		lower, upper string
		want         string
	}{
		{"sum", sumDisp, "i=1", "n", "x = ∑_{i=1}^{n} i holds"},
		{"product", prodDisp, "k=1", "m", "x = ∏_{k=1}^{m} i holds"},
		{"union", cupDisp, "n", "", "x = ⋃_{n} i holds"},
		{"only below", sumDisp, "x", "", "x = ∑_{x} i holds"},
		{"only above", sumDisp, "", "n", "x = ∑^{n} i holds"},
		{"wide limit", sumDisp, "p prime", "", "x = ∑_{p prime} i holds"},
	} {
		add("display "+tc.name, func(p *mpage) {
			p.txt(x0, y0+3*s, s, "Some text before it.")
			x := p.txt(x0+4*s, y0, s, "x = ")
			x = limits(p, x, y0, tc.o, tc.lower, tc.upper)
			p.txt(x, y0, s, "i holds")
			p.txt(x0, y0-3*s, s, "Some text after it.")
		}, []string{"Some text before it.\n" + tc.want + "\nSome text after it."}, "^{^", "_{_")
	}
	// Operators side by side, their limits wider than they are: the limits
	// of each stand a thin space apart on one baseline, and each operator
	// takes the ones centered on it.
	add("operators side by side", func(p *mpage) {
		p.txt(x0, y0+3*s, s, "Some text before it.")
		x := p.txt(x0+4*s, y0, s, "x = ")
		x = limits(p, x, y0, sumDisp, "i,k=2", "4")
		x = limits(p, x, y0, prodDisp, "j,l=1", "3")
		p.txt(x, y0, s, "kl holds")
		p.txt(x0, y0-3*s, s, "Some text after it.")
	}, []string{"Some text before it.\nx = ∑_{i,k=2}^{4} ∏_{j,l=1}^{3} kl holds\nSome text after it."})
	add("three operators side by side", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		x = limits(p, x, y0, cupDisp, "i<5", "")
		x = limits(p, x, y0, sumDisp, "j<6", "m")
		x = limits(p, x, y0, prodDisp, "k<7", "n")
		p.txt(x, y0, s, "a holds")
	}, []string{"so ⋃_{i<5} ∑_{j<6}^{m} ∏_{k<7}^{n} a holds"})
	// Limits stacked in rows (\substack).
	add("stacked limits", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		top := y0 + texAxis*s + sumDisp.d*s/2
		bot := top - sumDisp.d*s
		mid := x + width("0<j<n", ss)/2
		p.op(mid-sumDisp.w*s/2, top, s, sumDisp)
		r1 := bot - max(texXi12*s, texXi10*s+0.683*ss)
		p.txt(mid-width("i<m", ss)/2, r1, ss, "i<m")
		p.txt(mid-width("0<j<n", ss)/2, r1-1.2*ss, ss, "0<j<n")
		p.txt(x+width("0<j<n", ss)+0.17*s, y0, s, "P holds")
	}, []string{`so ∑_{i<m \\ 0<j<n} P holds`})
	// A displayed integral takes its limits as scripts beside it: the
	// superscript near its top, the subscript near its bottom, far from
	// the baseline.
	add("display integral", func(p *mpage) {
		p.txt(x0, y0+3*s, s, "Some text before it.")
		x := p.txt(x0+4*s, y0, s, "F = ")
		top := y0 + texAxis*s + intDisp.d*s/2
		x = p.op(x, top, s, intDisp)
		e := p.txt(x+intDisp.ital*s, top-0.386*ss, ss, "b")
		p.txt(x, top-intDisp.d*s-0.05*ss, ss, "a")
		p.txt(e+0.17*s, y0, s, "f dx")
		p.txt(x0, y0-3*s, s, "Some text after it.")
	}, []string{"Some text before it.\nF = ∫_{a}^{b} f dx\nSome text after it."})
	// Scripts shown after the text that follows a display integral stand
	// on lines of their own: they are its scripts beside it all the same.
	add("display integral, scripts shown last", func(p *mpage) {
		p.txt(x0, y0+3*s, s, "Some text before it.")
		x := p.txt(x0+4*s, y0, s, "F = ")
		top := y0 + texAxis*s + intDisp.d*s/2
		e := p.op(x, top, s, intDisp)
		p.txt(e+0.8*s, y0, s, "f dx")
		p.txt(e+intDisp.ital*s, top-0.386*ss, ss, "b")
		p.txt(e, top-intDisp.d*s-0.05*ss, ss, "a")
		p.txt(x0, y0-3*s, s, "Some text after it.")
	}, []string{"Some text before it.\nF = ∫_{a}^{b} f dx\nSome text after it."})
	// A big delimiter that begins a display, before a sum's upper limit,
	// stands alone on a line at first: it joins the line of the sum.
	add("delimiter before a sum's limit", func(p *mpage) {
		p.txt(x0, y0+4*s, s, "Text before.")
		top := y0 + texAxis*s + 1.5*s
		x := p.delim(x0+4*s, top, s, 18, 0.736)
		x = limits(p, x, y0, sumDisp, "i=1", "n")
		x = p.txt(x, y0, s, "x")
		p.delim(x, top, s, 19, 0.736)
		p.txt(x0, y0-4*s, s, "Text after.")
	}, []string{"Text before.\n( ∑_{i=1}^{n} x", "Text after."}, "(\n", "\n)")
	// A display operator next to a displayed fraction and an overline.
	add("operator next to a fraction", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		x = limits(p, x, y0, sumDisp, "k=0", "n")
		t := &tex{}
		f := frac(sized("x"), sized("k"), s, true)
		f.draw(t, x, y0)
		p.b.WriteString(t.b.String())
		p.txt(x+f.w, y0, s, " = e")
	}, []string{"so ∑_{k=0}^{n} x/k = e"}, "‾", barMarker)
	add("operator next to an overline", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		x = limits(p, x, y0, sumDisp, "i=1", "n")
		t := &tex{}
		o := overline(word("x", s), s)
		o.draw(t, x, y0)
		p.b.WriteString(t.b.String())
		p.txt(x+o.w, y0, s, " holds")
	}, []string{"so ∑_{i=1}^{n} ‾x holds"}, barMarker)
	// A limit that is a fraction (bars are placed first).
	add("fraction as a limit", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		top := y0 + texAxis*s + sumDisp.d*s/2
		mid := x + sumDisp.w*s/2
		p.op(x, top, s, sumDisp)
		t := &tex{}
		f := frac(sized("n"), sized("2"), ss, false)
		f.draw(t, mid-f.w/2, top+texXi11*s+f.d)
		p.b.WriteString(t.b.String())
		p.txt(x+sumDisp.w*s+0.17*s, y0, s, "i holds")
	}, []string{"so ∑^{n/2} i holds"}, barMarker)
	// A big operator of another font, set larger than the text and
	// standing on about the baseline, with limits; and a named operator
	// with its limit below.
	// (Set lower, the text after it reads as its script first.)
	for _, drop := range []float64{0.15, 0.3} {
		add(fmt.Sprintf("larger operator of a text font %g", drop), func(p *mpage) {
			x := p.txt(x0, y0, s, "so ")
			big, y := 1.5*s, y0-drop*s
			fmt.Fprintf(&p.b, "BT /F3 %.3f Tf 1 0 0 1 %.3f %.3f Tm (\\345) Tj ET\n", big, x, y)
			w := 0.713 * big
			p.txt(x+w/2-width("n", ss)/2, y+0.8*big, ss, "n")
			p.txt(x+w/2-width("i=1", ss)/2, y-0.25*big-0.6*s, ss, "i=1")
			p.txt(x+w+0.17*s, y0, s, "x holds")
		}, []string{"so ∑_{i=1}^{n} x holds"})
	}
	// Set up to opMax times larger than its text, an operator with only
	// an upper limit keeps the text after it as text, not as a lower
	// limit beside it.
	for _, big := range []float64{1.5, 2, 2.8} {
		for _, drop := range []float64{0.3, 0.45} {
			add(fmt.Sprintf("operator %gx the text %g", big, drop), func(p *mpage) {
				x := p.txt(x0, y0, s, "so ")
				size, y := big*s, y0-drop*s
				fmt.Fprintf(&p.b, "BT /F3 %.3f Tf 1 0 0 1 %.3f %.3f Tm (\\345) Tj ET\n", size, x, y)
				w := 0.713 * size
				p.txt(x+w/2-width("n", ss)/2, y+0.8*size, ss, "n")
				p.txt(x+w+0.17*s, y0, s, "x holds")
			}, []string{"so ∑^{n} x holds"}, "_{")
		}
	}
	// A display that begins with the upper limit of an operator of a text
	// font, set larger and lower than the text after it: the line reads
	// that text as the operator's superscript first ("∑^{x}").
	add("display begun by a limit", func(p *mpage) {
		p.txt(x0, y0+3*s, s, "Some text before it.")
		size, x := 1.4*s, x0+6*s
		y := y0 - 0.21*s
		w := 0.713 * size
		p.txt(x+w/2-width("n", ss)/2, y+1.29*s, ss, "n")
		fmt.Fprintf(&p.b, "BT /F3 %.3f Tf 1 0 0 1 %.3f %.3f Tm (\\345) Tj ET\n", size, x, y)
		p.txt(x+w+0.2*s, y0, s, "x")
		p.txt(x0, y0-3*s, s, "Some text after it.")
	}, []string{"Some text before it.\n∑^{n} x\nSome text after it."}, "^{x}")
	add("named operator", func(p *mpage) {
		p.txt(x0, y0+3*s, s, "Text before.")
		x := p.txt(x0+4*s, y0, s, "so ")
		e := p.txt(x, y0, s, "lim")
		lb := y0 - max(texXi12*s, texXi10*s+0.683*ss)
		p.txt((x+e)/2-width("n->oo", ss)/2, lb, ss, "n->oo")
		p.txt(e+0.17*s, y0, s, "a = 0")
	}, []string{"Text before.\nso lim_{n->oo} a = 0"})
	// An operator in a line with its scripts beside it takes no limit of
	// the display right under it.
	add("inline operator over a display", func(p *mpage) {
		xs := p.txt(x0, y0, s, "next to ")
		top := y0 + texAxis*s + sumText.d*s/2
		x := p.op(xs, top, s, sumText)
		e := p.txt(x, top-sumText.d*s-0.05*ss, ss, "i")
		p.txt(e+0.17*s, y0, s, "x.")
		y := y0 - 2.4*s
		p.txt(x0, y, s, "x = ")
		x = limits(p, xs+sumText.w*s/2-sumDisp.w*s/2, y, sumDisp, "i=1", "n")
		p.txt(x, y, s, "x")
	}, []string{"next to ∑_{i} x.\nx = ∑_{i=1}^{n} x"}, "_{i}_{")
	// Big delimiters around a sum with limits and a fraction after it:
	// the limits stay the sum's.
	add("delimiters around a sum", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		top := y0 + texAxis*s + 1.5*s
		x = p.delim(x, top, s, 18, 0.736)
		x = limits(p, x, y0, sumDisp, "i=10", "n") - 0.1*s
		t := &tex{}
		f := frac(sized("1"), sized("i"), s, true)
		f.draw(t, x, y0)
		p.b.WriteString(t.b.String())
		x = p.delim(x+f.w, top, s, 19, 0.736)
		p.txt(x+0.2*s, y0, s, "holds")
	}, []string{"so ( ∑_{i=10}^{n} 1/i ) holds"}, barMarker)
	// A big delimiter whose top lies at the height of a limit's baseline
	// beside it does not make the limit a line of text.
	add("delimiter beside a limit", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		x = p.delim(x, y0+texAxis*s+0.9*s, s, 0, 0.458)
		x = limits(p, x, y0, sumDisp, "", "n+1")
		x = p.txt(x, y0, s, "i")
		x = p.delim(x, y0+texAxis*s+0.9*s, s, 1, 0.458)
		p.txt(x+0.2*s, y0, s, "holds")
	}, []string{"so ( ∑^{n+1} i) holds"})
	// A subscript of a smaller face is lowered less than the line's
	// scripts are.
	add("small face subscript", func(p *mpage) {
		x := p.txt(x0, y0, s, "so a")
		x = p.txt(x, y0-0.1*s, 0.67*s, "n")
		p.txt(x+0.2*s, y0, s, "holds")
	}, []string{"so a_{n} holds"})
	// TeX's radical sign hangs below its top, where its vinculum starts:
	// the line it stands in stays whole.
	add("radical", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		top := y0 + 0.8*s
		fmt.Fprintf(&p.b, "BT /F4 %.3f Tf 1 0 0 1 %.3f %.3f Tm (p) Tj ET\n", s, x, top)
		x += 0.833 * s
		e := p.txt(x, y0, s, "x+1")
		fmt.Fprintf(&p.b, "%.3f %.3f %.3f %.3f re f\n", x, top-0.04*s, e-x, 0.04*s)
		p.txt(e+0.2*s, y0, s, "holds")
	}, []string{"so √(x+1) holds"})
	// A root's vinculum over part of a string, stroked: TeX shows the
	// radicand and what follows as one string when the rule comes after.
	add("radical over part of a string", func(p *mpage) {
		x := p.txt(x0, y0, s, "so w = 1 + ")
		top := y0 + 0.8*s
		fmt.Fprintf(&p.b, "BT /F4 %.3f Tf 1 0 0 1 %.3f %.3f Tm (p) Tj ET\n", s, x, top)
		x += 0.833 * s
		p.txt(x, y0, s, "3i holds")
		fmt.Fprintf(&p.b, "%.3f w %.3f %.3f m %.3f %.3f l S\n", 0.04*s, x, top-0.02*s, x+width("3", s), top-0.02*s)
	}, []string{"so w = 1 + √(3)i holds"}, barMarker)
	// An overline over the middle of a string: "a‾bc".
	add("overline inside a string", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		p.txt(x, y0, s, "a+b+c holds")
		bx := x + width("a+", s)
		fmt.Fprintf(&p.b, "%.3f %.3f %.3f %.3f re f\n", bx, y0+0.8*s, width("b", s), 0.04*s)
	}, []string{"so a+‾b+c holds"}, barMarker)
	// An opening delimiter takes no scripts: the parts of a fraction
	// after it are no subscript.
	add("fraction after a delimiter", func(p *mpage) {
		x := p.txt(x0, y0, s, "so ")
		x = p.delim(x, y0+texAxis*s+0.6*s, s, 0, 0.458)
		t := &tex{}
		f := frac(sized("a"), sized("b"), s, false)
		f.draw(t, x, y0)
		p.b.WriteString(t.b.String())
		x = p.delim(x+f.w, y0+texAxis*s+0.6*s, s, 1, 0.458)
		p.txt(x+0.2*s, y0, s, "holds")
	}, []string{"so (", "a/b) holds"}, "_{", "^{", "\n(", barMarker)
	// Big delimiters around a displayed fraction: centered on the axis,
	// they stand in the line of the text around them.
	add("display delimiters", func(p *mpage) {
		p.txt(x0, y0+4*s, s, "Some text before it.")
		x := p.txt(x0+4*s, y0, s, "x = ")
		top := y0 + texAxis*s + 1.5*s
		x = p.delim(x, top, s, 18, 0.736)
		t := &tex{}
		f := frac(sized("a"), sized("b"), s, true)
		f.draw(t, x, y0)
		p.b.WriteString(t.b.String())
		x = p.delim(x+f.w, top, s, 19, 0.736)
		p.txt(x+0.2*s, y0, s, "holds")
		p.txt(x0, y0-4*s, s, "Some text after it.")
	}, []string{"Some text before it.\nx = ( a/b ) holds\nSome text after it."})
	// Negative cases: footnote marks, ordinals, chemistry, citations, a
	// superscript right after a subscript of the same size, a word that
	// starts like a named operator over a script of the next line, and a
	// drop cap: none of them is an operator, and no limits appear.
	add("footnote marks and ordinals", func(p *mpage) {
		x := p.txt(x0, y0, s, "A note")
		x = p.txt(x, y0+0.35*s, ss, "1")
		x = p.txt(x, y0, s, " on the 2")
		x = p.txt(x, y0+0.35*s, ss, "nd")
		x = p.txt(x, y0, s, " day and le 1")
		x = p.txt(x, y0+0.35*s, ss, "er")
		p.txt(x, y0, s, " mai.")
		p.txt(x0, y0-1.2*s, s, "next line")
	}, []string{"A note^{1} on the 2^{nd} day and le 1^{er} mai.\nnext line"}, "∑")
	add("chemistry", func(p *mpage) {
		x := p.txt(x0, y0, s, "water H")
		x = p.txt(x, y0-texSub1*s, ss, "2")
		x = p.txt(x, y0, s, "O and SO")
		e := p.txt(x, y0-texSub2*s, ss, "4")
		p.txt(x, y0+texSup2*s, ss, "2-")
		p.txt(max(e, x+width("2-", ss)), y0, s, " ions")
	}, []string{"water H_{2}O and SO_{4}^{2-} ions"})
	add("superscript citations", func(p *mpage) {
		x := p.txt(x0, y0, s, "as shown")
		x = p.txt(x, y0+0.35*s, ss, "[1]")
		x = p.txt(x, y0, s, " and elsewhere")
		x = p.txt(x, y0+0.35*s, ss, "[2,3]")
		p.txt(x, y0, s, ".")
	}, []string{"as shown^{[1]} and elsewhere^{[2,3]}."})
	add("word that starts like an operator", func(p *mpage) {
		x := p.txt(x0, y0, s, "with ")
		e := p.txt(x, y0, s, "sup")
		p.txt(e, y0, s, "erscript numbers")
		y := y0 - 1.2*s
		e = p.txt(x-0.5*s, y, s, "cm")
		p.txt(e, y+texSup2*s, ss, "3")
	}, []string{"with superscript numbers", "cm^{3}"}, "sup_{")
	add("drop cap", func(p *mpage) {
		big := 2.6 * s
		l := 1.2 * s
		e := p.txt(x0, y0-l, big, "T")
		p.txt(e+0.1*s, y0, 0.8*s, "HIS")
		p.txt(e+0.1*s+width("HIS", 0.8*s), y0, s, " paragraph starts with")
		p.txt(e+0.1*s, y0-l, s, "a large capital beside")
		p.txt(x0, y0-2*l, s, "two lines of text.")
	}, []string{"paragraph starts with", "two lines of text."}, "T^{", "_{", "∑")
	return cs
}

// TestPDFScriptMatrix runs the matrix at every size.
func TestPDFScriptMatrix(t *testing.T) {
	t.Parallel()
	for _, s := range []float64{6, 7, 8, 9, 10, 11, 12, 14, 17, 20} {
		for _, tc := range scriptCases(s) {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got := readAll(t, extract(t, pdfWith(t, mathFonts, "", tc.content)))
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

// An extension font is known by its glyph names too (a size variant of a
// symbol, a piece of a delimiter), whatever its name: its operators take
// their limits.
func TestPDFExtensionFontByGlyphNames(t *testing.T) {
	t.Parallel()
	fonts := map[string]string{"F1": helv, "F2": cmexFont("ABCDEF+NewTXEXX")}
	s, x0, y0 := 10.0, 72.0, 600.0
	ss := 0.7 * s
	p := &mpage{}
	x := p.txt(x0, y0, s, "x = ")
	top := y0 + texAxis*s + sumDisp.d*s/2
	p.op(x, top, s, sumDisp)
	mid := x + sumDisp.w*s/2
	p.txt(mid-width("n", ss)/2, top+texXi11*s, ss, "n")
	p.txt(mid-width("i=1", ss)/2, top-sumDisp.d*s-texXi12*s, ss, "i=1")
	p.txt(x+sumDisp.w*s+0.17*s, y0, s, "i holds")
	if got := readAll(t, extract(t, pdfWith(t, fonts, "", p.b.String()))); !strings.Contains(got, "x = ∑_{i=1}^{n} i holds") {
		t.Errorf("got %q", got)
	}
	if !extensionGlyphs(map[uint32]string{1: "parenlefttp"}) || extensionGlyphs(map[uint32]string{1: "summation", 2: "text"}) {
		t.Error("extensionGlyphs")
	}
}
