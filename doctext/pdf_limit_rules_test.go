// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// The rules that find an operator's home line and limits, and a glyph's
// place in a line, each at half and at twice its limit (see
// pdf_bar_rules_test.go).

// The home of an operator is the nearest text of its size beside it.
func TestOperatorHomeRun(t *testing.T) {
	t.Parallel()
	op := glyphRun("∑", 100, 110, 50, ruleH)
	text := func(x0, y, h float64) textRun { return glyphRun("x", x0, x0+10, y, h) }
	const reach, in = homeReach * ruleH, limInside * ruleH
	used, hang := text(115, 50, ruleH), text(115, 50, ruleH)
	used.used, hang.hang = true, true
	for _, tc := range []struct {
		name string
		rs   []textRun
		want int
	}{
		{"right", []textRun{text(110+reach/2, 50, ruleH)}, 1}, {"far right", []textRun{text(110+2*reach, 50, ruleH)}, -1},
		{"left", []textRun{text(90-reach/2, 50, ruleH)}, 1}, {"far left", []textRun{text(90-2*reach, 50, ruleH)}, -1},
		{"a little inside", []textRun{text(110-in/2, 50, ruleH)}, 1}, {"inside", []textRun{text(110-2*in, 50, ruleH)}, -1},
		{"above", []textRun{text(115, 56, ruleH)}, -1}, {"below", []textRun{text(115, 44, ruleH)}, -1},
		{"script size", []textRun{text(115, 50, 0.7*ruleH)}, -1}, {"used, another operator", []textRun{used, hang}, -1},
		{"the nearest", []textRun{text(125, 50, ruleH), text(115, 50, ruleH), text(80, 50, ruleH)}, 2},
	} {
		if got := runsOf(append([]textRun{op}, tc.rs...)...).homeRun(0, 47, 53, ruleH); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

// Limits stand over and under the operator, centered on it, rows close
// to each other, and are no piece of another line.
func TestLimitRowsRules(t *testing.T) {
	t.Parallel()
	op := glyphRun("∑", 100, 120, 50, ruleH)
	const sh = 7.0
	x := func(x0, x1, y, h float64) textRun { return glyphRun("x", x0, x1, y, h) }
	top := func(y float64) float64 { _, u := (&textRun{text: "x", y: y, h: sh}).box(); return u }
	second := func(gap float64) textRun { return x(105, 115, top(65)+gap, sh) }
	const center, gap, near = limCenter * ruleH, barGap * sh, barNear * sh
	for _, tc := range []struct {
		name string
		rs   []textRun
		want [][]int
	}{
		{"centered", []textRun{x(105, 115, 65, sh)}, [][]int{{1}}},
		{"a little off", []textRun{x(105+center/2, 115+center/2, 65, sh)}, [][]int{{1}}},
		{"off the center", []textRun{x(105+2*center, 115+2*center, 65, sh)}, nil},
		{"beside it", []textRun{x(121, 131, 65, sh)}, nil}, {"as large as text", []textRun{x(105, 115, 65, ruleH)}, nil},
		{"two rows", []textRun{second(limGap * sh / 2), x(105, 115, 65, sh)}, [][]int{{1}, {2}}},
		{"a row far above", []textRun{second(2 * limGap * sh), x(105, 115, 65, sh)}, [][]int{{2}}},
		{"in two pieces", []textRun{x(103, 108, 65, sh), x(108+gap/2, 117, 65, sh)}, [][]int{{1, 2}}},
		{"pieces far apart", []textRun{x(105, 115, 65, sh), x(115+2*gap, 130, 65, sh)}, [][]int{{1}}},
		{"part of a line", []textRun{x(105, 115, 65, sh), x(115+near/2, 150, 65, ruleH)}, nil},
		{"part of a line, left", []textRun{x(105, 115, 65, sh), x(70, 105-near/2, 65, ruleH)}, nil},
		{"line far beside", []textRun{x(105, 115, 65, sh), x(115+2*near, 150, 65, ruleH)}, [][]int{{1}}},
		{"line a little lower", []textRun{x(105, 115, 65, sh), x(116, 150, 65-barBaseline*sh/2, ruleH)}, nil},
	} {
		p := runsOf(append([]textRun{op}, tc.rs...)...)
		if got := p.limitRows(0, 60, 70, true, ruleH); !slices.EqualFunc(got, tc.want, slices.Equal[[]int]) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// The same below, two rows with the nearer one shown last.
	p := runsOf(op, x(105, 115, 32, sh), x(105, 115, 32+0.45*sh+limGap*sh/2, sh))
	if got := p.limitRows(0, 36, 44, false, ruleH); !slices.EqualFunc(got, [][]int{{2}, {1}}, slices.Equal[[]int]) {
		t.Errorf("below: %v", got)
	}
}

// Limits set beside a sign (integrals): the nearest small text over and
// under its middle.
func TestSideLimits(t *testing.T) {
	t.Parallel()
	op := glyphRun("∫", 100, 106, 50, ruleH)
	const reach = limReach * ruleH
	x := func(y float64) textRun { return glyphRun("x", 107, 111, y, 7) }
	for _, tc := range []struct {
		name         string
		rs           []textRun
		lower, upper [][]int
	}{
		{"both", []textRun{x(50 - reach/2), x(50 + reach/2)}, [][]int{{1}}, [][]int{{2}}},
		{"far away", []textRun{x(50 - 2*reach), x(50 + 2*reach)}, nil, nil},
		{"the nearer, shown last", []textRun{x(50 - 0.9*reach), x(50 + 0.95*reach), x(47), x(56)}, [][]int{{3}}, [][]int{{4}}},
		{"the nearer, shown first", []textRun{x(47), x(56), x(50 - 0.9*reach), x(50 + 0.95*reach)}, [][]int{{1}}, [][]int{{2}}},
		{"just under and over the middle", []textRun{x(50 + axisHeight*ruleH/2), x(50 + 3*axisHeight*ruleH)}, [][]int{{1}}, [][]int{{2}}},
	} {
		p := runsOf(append([]textRun{op}, tc.rs...)...)
		l := opLook{home: -1, y: 50, h: ruleH, size: ruleH}
		p.sideRows(0, &l)
		if !slices.EqualFunc(l.lower, tc.lower, slices.Equal[[]int]) || !slices.EqualFunc(l.upper, tc.upper, slices.Equal[[]int]) {
			t.Errorf("%s: under %v over %v, want %v and %v", tc.name, l.lower, l.upper, tc.lower, tc.upper)
		}
	}
	// The same for a glyph of an extension font, from its own box.
	hang := op
	hang.hang, hang.y = true, 60
	for gap, want := range map[float64]bool{limGap * ruleH / 2: true, limGap * ruleH * 2: false} {
		p := runsOf(hang, x(45-gap), x(60+gap))
		l := opLook{home: -1, size: ruleH, bot: 45, top: 60}
		p.sideRows(0, &l)
		if (l.lower != nil) != want || (l.upper != nil) != want {
			t.Errorf("extension font, %v off: under %v over %v", gap, l.lower, l.upper)
		}
	}
}

// Of two operators on one line each takes the text nearer to it.
func TestNeighborOperators(t *testing.T) {
	t.Parallel()
	const tol = homeTol * ruleH
	op := func(x, y float64) textRun {
		return textRun{text: "∑", x0: x, x1: x + 10, y: y, h: ruleH, hang: true}
	}
	p := runsOf(op(100, 50), op(150, 50+tol/2), op(200, 50+2*tol), glyphRun("x", 115, 125, 40, 7), glyphRun("x", 135, 145, 40, 7))
	others := p.neighborOps(0)
	if !slices.Equal(others, []int{1}) {
		t.Fatalf("neighbors %v", others)
	}
	if p.nearerOther(0, 3, others) || !p.nearerOther(0, 4, others) {
		t.Error("text goes to the farther operator")
	}
}

// Text put into a line stands before the first run right of its place.
func TestInsertAtPlace(t *testing.T) {
	t.Parallel()
	for x, want := range map[float64]string{90: "∑ ab", 103: "a ∑ b", 150: "ab ∑"} {
		a, b := glyphRun("a", 100, 105, 50, ruleH), glyphRun("b", 105, 110, 50, ruleH)
		b.at = 1
		p := barsOn([]string{"ab"}, []float64{50}, b, a)
		at := p.insertAt(0, "∑", x)
		if !strings.HasPrefix(p.lines[0][at:], "∑") || strings.TrimSpace(p.lines[0]) != want {
			t.Errorf("at %v: %q from %d", x, p.lines[0], at)
		}
	}
}

// Runs keep their places when the text before them on the current line
// changes; those of other lines do not move.
func TestRunsFollowTheLine(t *testing.T) {
	t.Parallel()
	page := func(ats ...int) *pageText {
		p := &pageText{lines: []string{"an earlier line"}, runs: []textRun{{line: 0, at: 9, text: "l"}}}
		for _, at := range ats {
			p.runs = append(p.runs, textRun{line: 1, at: at, text: "′"})
		}
		return p
	}
	places := func(p *pageText) (ats []int) {
		for _, r := range p.runs {
			ats = append(ats, r.at)
		}
		return ats
	}
	p := page(1, 3, 6)
	p.shiftRuns(3, 2)
	if got := places(p); !slices.Equal(got, []int{9, 1, 5, 8}) {
		t.Errorf("shifted: %v", got)
	}
	// "f^{′ ″" becomes "f'''": the primes stand at 1 and 2.
	s := "f^{′″"
	p = page(0, 3, 6, len(s)+4)
	p.runs[3].text = "″"
	p.primeRuns(s, 1)
	if got := places(p); !slices.Equal(got, []int{9, 0, 1, 2, len(s) + 4}) || p.runs[2].text != "'" || p.runs[3].text != "''" {
		t.Errorf("primes: %v, %+v", got, p.runs)
	}
}

// linePage is a page whose current line is "f", with a baseline at 50.
func linePage() *pageText {
	p := &pageText{have: true, y: 50, lineH: ruleH, x: 110}
	p.cur.WriteString("f")
	return p
}

// A glyph of an extension font, shown at its top, belongs to the line
// whose baseline is right for that top; else it begins one.
func TestPlaceHangingGlyph(t *testing.T) {
	t.Parallel()
	const low, high = hangLow * ruleH, hangMax * ruleH
	for y, want := range map[float64]bool{50 - low/2: true, 50 - 2*low: false, 50 + high/2: true, 50 + 2*high: false} {
		p := linePage()
		if got := p.placeHang(y, ruleH); got != want || len(p.lines) == 0 != want {
			t.Errorf("top at %v: %v, lines %q", y, got, p.lines)
			continue
		}
		if !want {
			continue
		}
		// It reaches as far under the axis as over it, at least hangOut.
		bot := min(2*(50+axisHeight*ruleH)-y, y-hangOut*ruleH)
		if g := p.pendHang; math.Abs(g.bot-bot) > 1e-9 || p.hung || p.lineH != ruleH {
			t.Errorf("top at %v: %+v, want bottom %v", y, g, bot)
		}
	}
	// In a line with only smaller text the baseline is not known yet.
	p := linePage()
	p.lineH = ruleH / 2
	if !p.placeHang(55, ruleH) || !p.hung || p.y != 55 || !math.IsNaN(p.pendHang.bot) {
		t.Errorf("after small text: hung %v at %v, %+v", p.hung, p.y, p.pendHang)
	}
	// A line another such glyph began takes one about as high.
	for off, want := range map[float64]bool{hangSup * ruleH / 2: true, 2 * hangSup * ruleH: false} {
		for _, y := range []float64{50 + off, 50 - off} {
			p := linePage()
			p.hung = true
			if got := p.placeHang(y, ruleH); got != want {
				t.Errorf("beside a glyph at 50, top at %v: %v", y, got)
			}
		}
	}
}

// Scripts right after such a glyph are raised or lowered by where they
// stand on it.
func TestScriptsOfHangingGlyph(t *testing.T) {
	t.Parallel()
	const out, gap, low = hangOut * ruleH, hangGap * ruleH, hangLow * ruleH
	for _, tc := range []struct {
		name string
		x, y float64
		bot  float64
		want string
	}{
		{"over the middle", 110, 56, 40, "f^{"}, {"under it", 110, 44, 40, "f_{"},
		{"a little over the top", 110, 60 + out/2, 40, "f^{"}, {"far over it", 110, 60 + 2*out, 40, "f"},
		{"a little under the bottom", 110, 40 - out/2, 40, "f_{"}, {"far under it", 110, 40 - 2*out, 40, "f"},
		{"a little right", 110 + gap/2, 56, 40, "f^{"}, {"far right", 110 + 2*gap, 56, 40, "f"},
		{"a little left", 110 - low/2, 56, 40, "f^{"}, {"far left", 110 - 2*low, 56, 40, "f"},
		{"bottom not known, high", 110, 60 - hangSup*ruleH/2, math.NaN(), "f^{"}, {"bottom not known, low", 110, 60 - 2*hangSup*ruleH, math.NaN(), "f_{"},
		{"bottom not known, lowest", 110, 60 - hangMax*ruleH - out, math.NaN(), "f_{"},
		{"bottom not known, too low", 110, 60 - (hangMax+hangOut)*ruleH - 2*out, math.NaN(), "f"},
	} {
		p := linePage()
		p.hangBase = &hangGlyph{x1: 110, top: 60, bot: tc.bot, h: ruleH}
		if got := p.hangScript(tc.x, tc.y, 0.7*ruleH); got != (tc.want != "f") || p.cur.String() != tc.want {
			t.Errorf("%s: %v, %q, want %q", tc.name, got, p.cur.String(), tc.want)
		}
	}
}

// Text after such a glyph gives its line the baseline, unless it stands
// too high or too low for it.
func TestTextGivesAHungLineItsBaseline(t *testing.T) {
	t.Parallel()
	for y, want := range map[float64]bool{
		50 + hangLow*ruleH/2: true, 50 - hangMax*ruleH/2: true, 50 - hangMax*ruleH*2: false, 50 + 2*ruleH: false,
	} {
		p := linePage()
		p.hung = true
		if got := p.placeLine(y, ruleH); got != want || p.y != y || p.hung {
			t.Errorf("text at %v: %v, baseline %v, hung %v", y, got, p.y, p.hung)
		}
	}
}
