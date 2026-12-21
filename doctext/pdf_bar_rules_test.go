// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"slices"
	"testing"
)

// The tests in this file check each rule that ties a drawn bar to text
// at half and at twice its limit (the constants of pdfbarplace.go), so
// they pin what is measured against what and leave the limits free to be
// tuned. Fonts are 10 high, but for scripts.

const ruleH = 10.0

// glyphRun is a run on line 0 from x0 to x1 on baseline y in a font h high.
func glyphRun(text string, x0, x1, y, h float64) textRun {
	return textRun{text: text, x0: x0, x1: x1, y: y, h: h}
}

// runsOf is a page with one line per run.
func runsOf(rs ...textRun) *pageText {
	p := &pageText{}
	for i, r := range rs {
		r.line = i
		p.runs = append(p.runs, r)
		p.lines = append(p.lines, r.text)
		p.ys = append(p.ys, r.y)
		p.heights = append(p.heights, r.h)
		p.bolds = append(p.bolds, false)
	}
	return p
}

func TestBarOrder(t *testing.T) {
	t.Parallel()
	c := func(w float64, k barKind) *barCand {
		return &barCand{b: bar{100, 50, 100 + w, 50.4}, look: barLook{kind: k, h: ruleH}}
	}
	tie := barTie * ruleH
	for _, tc := range []struct {
		name string
		a, b *barCand
		want bool
	}{
		{"overline before a fraction as long", c(20+tie/2, barOverline), c(20, barFraction), true},
		{"fraction after an overline as long", c(20, barFraction), c(20+tie/2, barOverline), false},
		{"two overlines", c(20, barOverline), c(20, barOverline), false},
		{"two fractions", c(20, barFraction), c(20, barFraction), false},
		{"shorter fraction first", c(20, barFraction), c(20+2*tie, barOverline), true},
		{"longer overline last", c(20+2*tie, barOverline), c(20, barFraction), false},
	} {
		if got := before(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// Another bar between a bar and its text, along at least half of the
// shorter, blocks it.
func TestBarBlockedByAnother(t *testing.T) {
	t.Parallel()
	p := &pageText{}
	const edge = 30.0
	c := &barCand{b: bar{100, 50, 140, 50.4}, look: barLook{kind: barOverline, bEdge: edge, h: ruleH}}
	at := func(x0, x1, y float64) *barCand {
		return &barCand{b: bar{x0, y, x1, y + 0.4}, look: barLook{kind: barOverline}}
	}
	done, none := at(100, 140, 40), at(100, 140, 40)
	done.done, none.look.kind = true, barNone
	for _, tc := range []struct {
		name string
		o    *barCand
		want bool
	}{
		{"between", at(100, 140, 40), true}, {"itself", c, false}, {"placed", done, false}, {"a drawing", none, false},
		{"over a quarter", at(130, 170, 40), false}, {"over three quarters", at(110, 150, 40), true},
		{"above", at(100, 140, 60), false},
		{"at the text's edge", at(100, 140, edge-barInside*ruleH/2-0.2), true},
		{"below the text's edge", at(100, 140, edge-barInside*ruleH*2-0.2), false},
	} {
		if got := p.blocked(c, []*barCand{tc.o}); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
		bars := []bar{c.b, tc.o.b}
		if tc.o == c || tc.o == done || tc.o == none || tc.o.b.y0 < edge {
			continue
		}
		if got := barBetween(c.b, edge, bars); got != tc.want {
			t.Errorf("between, %s: %v", tc.name, got)
		}
	}
}

// A bar has a home line when text of its size stands beside it with the
// bar on its math axis.
func TestBarHomeLine(t *testing.T) {
	t.Parallel()
	b := bar{100, 50, 120, 50.4}
	const mid, reach = 50.2, barHome * ruleH
	y := mid - (barAxisLo+barAxisHi)/2*ruleH
	for _, tc := range []struct {
		name string
		r    textRun
		want bool
	}{
		{"left", glyphRun("x", 85, 95, y, ruleH), true}, {"right", glyphRun("x", 125, 135, y, ruleH), true},
		{"touching", glyphRun("x", 90, 100, y, ruleH), true}, {"touching right", glyphRun("x", 120, 130, y, ruleH), true},
		{"over it", glyphRun("x", 105, 115, y, ruleH), false}, {"smaller", glyphRun("x", 85, 95, y, ruleH/2), false},
		{"far left", glyphRun("x", 90-2*reach, 100-2*reach, y, ruleH), false},
		{"far right", glyphRun("x", 120+2*reach, 130+2*reach, y, ruleH), false},
		{"half as far", glyphRun("x", 120+reach/2, 130+reach/2, y, ruleH), true},
		{"on the baseline", glyphRun("x", 85, 95, mid-barAxisLo*ruleH/2, ruleH), false},
		{"high above", glyphRun("x", 85, 95, mid-barAxisHi*ruleH*2, ruleH), false},
	} {
		if got := runsOf(tc.r).home(b, ruleH, []int{0}); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// A script is smaller, beside its base and raised or lowered from it.
func TestScriptOfRules(t *testing.T) {
	t.Parallel()
	o := glyphRun("x", 100, 150, 50, ruleH)
	const gap, sh = scriptGap * ruleH, 7.0
	for _, tc := range []struct {
		name string
		r    textRun
		want bool
	}{
		{"right", glyphRun("n", 150+gap/2, 155, 53, sh), true}, {"far right", glyphRun("n", 150+2*gap, 160, 53, sh), false},
		{"left", glyphRun("n", 90, 100-gap/2, 53, sh), true}, {"far left", glyphRun("n", 90, 100-2*gap, 53, sh), false},
		{"overlapping a little", glyphRun("n", 150-gap/2, 155, 53, sh), true}, {"overlapping", glyphRun("n", 150-2*gap, 155, 53, sh), false},
		{"lowered", glyphRun("n", 151, 155, 48, sh), true}, {"below", glyphRun("n", 151, 155, 40, sh), false},
		{"as large", glyphRun("n", 151, 155, 53, ruleH), false},
	} {
		if got := scriptOf(&tc.r, &o); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// Two rows make a fraction when they are centered on the bar and in one
// piece, and are not two lines set flush left.
func TestFractionShape(t *testing.T) {
	t.Parallel()
	b := bar{100, 50, 126, 50.4}
	above := func(x0, x1 float64) textRun { return glyphRun("x", x0, x1, 53, ruleH) }
	below := glyphRun("x", 100, 126, 42, ruleH)
	const left, slack = barCenter * ruleH, barSlack * ruleH
	for _, tc := range []struct {
		name string
		rs   []textRun
		want bool
	}{
		{"flush left", []textRun{above(100+left/2, 126-2*slack), below}, false},
		{"indented", []textRun{above(100+2*left, 126-2*slack), below}, true},
		{"flush left, as wide", []textRun{above(100, 126-slack/2), below}, true},
		{"in two pieces", []textRun{above(100, 107), above(107+2*barGap*ruleH, 126), below}, false},
		{"in one piece", []textRun{above(100, 107), above(107+barGap*ruleH/2, 126), below}, true},
	} {
		p, n := runsOf(tc.rs...), len(tc.rs)-1
		var is []int
		for i := range n {
			is = append(is, i)
		}
		if got := p.isFraction(b, is, []int{n}); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	long := bar{100, 50, 300, 50.4}
	reach := barCenter * long.width()
	for off, want := range map[float64]bool{slack + reach/2: true, slack + 2*reach: false} {
		if got := runsOf(glyphRun("x", 190+off, 210+off, 42, ruleH)).fits(long, []int{0}, false); got != want {
			t.Errorf("%v off the center: %v", off, got)
		}
	}
}

// Text on the row of a part, right beside the bar, makes the part a
// piece of a longer line; the row is where its full-size text stands.
func TestBarPartInALongerLine(t *testing.T) {
	t.Parallel()
	b := bar{100, 50, 120, 50.4}
	const near, off = barNear * ruleH, barBaseline * ruleH
	part, script := glyphRun("x", 100, 113, 40, ruleH), glyphRun("n", 113, 118, 46, 0.7*ruleH)
	for _, tc := range []struct {
		name string
		r    textRun
		want bool
	}{
		{"right beside", glyphRun("y", 120+near/2, 135, 40, ruleH), true}, {"right, apart", glyphRun("y", 120+2*near, 140, 40, ruleH), false},
		{"left beside", glyphRun("y", 90, 100-near/2, 40, ruleH), true}, {"left, apart", glyphRun("y", 80, 100-2*near, 40, ruleH), false},
		{"a little lower", glyphRun("y", 121, 135, 40-off/2, ruleH), true}, {"lower", glyphRun("y", 121, 135, 40-2*off, ruleH), false},
		{"a little higher", glyphRun("y", 121, 135, 40+off/2, ruleH), true}, {"on the script's height", glyphRun("y", 121, 135, 40+2*off, ruleH), false},
		{"the larger text around", glyphRun("y", 121, 135, 40, 1.5*ruleH), false},
	} {
		if got := runsOf(part, script, tc.r).crowded(b, []int{0, 1}); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// Script braces go from a part that is raised as a whole, and only then;
// braces of the text stay.
func TestFlatPart(t *testing.T) {
	t.Parallel()
	level := []textRun{glyphRun("a", 0, 5, 50, ruleH), glyphRun("b", 5, 10, 50.5, ruleH*0.975)}
	for _, tc := range []struct {
		text string
		rs   []textRun
		want string
	}{
		{"n^{!}", level, "n!"}, {"^{a{b}c}d", level, "a{b}cd"}, {"_{a}^{b}c", level, "abc"}, {"a^", level, "a^"}, {"a}", level, "a}"},
		{"a^{b}", []textRun{level[0], glyphRun("b", 5, 10, 52, ruleH)}, "a^{b}"},
		{"a^{b}", []textRun{level[0], glyphRun("b", 5, 10, 50, ruleH*0.9)}, "a^{b}"},
	} {
		if got := runsOf(tc.rs...).flat(tc.text, []int{0, 1}); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.text, got, tc.want)
		}
	}
}

// A bar over the first glyphs of a string splits it where they end.
func TestSplitUnderBar(t *testing.T) {
	t.Parallel()
	const slack, over = barSplit * ruleH, barOverGap * ruleH
	for _, tc := range []struct {
		name string
		text string
		b    bar
		want []string
	}{
		{"at a glyph's end", "xu", bar{100, 56, 105, 56.4}, []string{"x", "u"}},
		{"a little past it", "xu", bar{100, 56, 105 + slack/2, 56.4}, []string{"x", "u"}},
		{"inside a glyph", "xu", bar{100, 56, 105 + 2*slack, 56.4}, []string{"xu"}},
		{"near the end of the text", "xu", bar{100, 56, 110 + slack/2, 56.4}, []string{"xu"}},
		{"touching the glyphs", "xu", bar{100, 54.5 - barInside*ruleH/2, 105, 54.5}, []string{"x", "u"}},
		{"far above", "xu", bar{100, 54.5 + 2*over, 105, 55 + 2*over}, []string{"xu"}},
		{"less far", "xu", bar{100, 54.5 + over/2, 105, 55 + over/2}, []string{"x", "u"}},
		{"through low signs", ",,", bar{100, 50 + barStrike*ruleH/2, 105, 52}, []string{",,"}},
	} {
		r := glyphRun(tc.text, 100, 110, 50, ruleH)
		r.cuts = []runCut{{1, 105}}
		p := runsOf(r)
		p.splitUnder(tc.b)
		var got []string
		for _, r := range p.runs {
			got = append(got, r.text)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A split takes the glyph end nearest to the bar's, and both pieces know
// where they stand in the line.
func TestSplitRunPieces(t *testing.T) {
	t.Parallel()
	for x, want := range map[float64][2]string{104.8: {"ab", "cd"}, 103.6: {"a", "b cd"}, 109: {"ab c", "d"}} {
		r := glyphRun("ab cd", 100, 112, 50, ruleH)
		r.at, r.cuts = 4, []runCut{{1, 103}, {2, 105}, {3, 106}, {4, 109}}
		p := &pageText{lines: []string{"so  ab cd"}, runs: []textRun{r}}
		if !p.splitRun(0, x, 1.5) {
			t.Fatalf("%v: not split", x)
		}
		a, b := p.runs[0], p.runs[1]
		if a.text != want[0] || b.text != want[1] || a.x1 != b.x0 || p.lines[0][b.at:b.at+len(b.text)] != b.text {
			t.Errorf("%v: %+v and %+v", x, a, b)
		}
		for _, c := range b.cuts {
			if c.at <= 0 || c.at >= len(b.text) {
				t.Errorf("%v: cut %+v outside %q", x, c, b.text)
			}
		}
	}
}

// A root sign ends where its vinculum starts.
func TestRadicalOfABar(t *testing.T) {
	t.Parallel()
	const slack = barSlack * ruleH
	for off, want := range map[float64]int{0: 0, slack / 2: 0, -slack / 2: 0, 2 * slack: -1, -2 * slack: -1} {
		if got := runsOf(glyphRun("√", 90, 100+off, 50, ruleH)).radical(bar{100, 55, 120, 55.4}); got != want {
			t.Errorf("%v off: %d, want %d", off, got, want)
		}
	}
}

// The mark of a doubtful bar stands before the leftmost text under it.
func TestMarkBeforeTheFirstRun(t *testing.T) {
	t.Parallel()
	a, b := glyphRun("a", 100, 105, 50, ruleH), glyphRun("b", 105, 110, 50, ruleH)
	b.at = 1
	for _, is := range [][]int{{0, 1}, {1, 0}} {
		p := barsOn([]string{"ab"}, []float64{50}, a, b)
		p.mark(&barCand{look: barLook{below: is}})
		if p.lines[0] != barMarker+"ab" {
			t.Errorf("%v: %q", is, p.lines[0])
		}
	}
}
