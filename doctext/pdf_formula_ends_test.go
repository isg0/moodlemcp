// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// Bars, limits and scripts at the ends of their input: the first run and
// the first line of a page, text at the end of its line, the caps.

func TestUprightMatrix(t *testing.T) {
	t.Parallel()
	for m, want := range map[[6]float64]bool{
		{1, 0, 0, 1}: true, {0, 0, 0, 1}: false, {1, 0, 0, 0}: false, {-1, 0, 0, 1}: false,
		// Rounding of a large matrix is no rotation.
		{1000, 5e-4, 0, 1}: true, {1, 0, 5e-4, 1000}: true, {1, 5e-4, 0, 1}: false, {1, 0, 5e-4, 1}: false,
	} {
		if got := upright(m); got != want {
			t.Errorf("%v: %v", m, got)
		}
	}
}

// Glyphs end inside a run: not where it starts, nor where it ends.
func TestCutsInsideARun(t *testing.T) {
	t.Parallel()
	p := &pageText{x: 20, ends: []runCut{{2, 5}, {3, 10}, {4, 20}}}
	p.cur.WriteString("a bc")
	p.addRun(1, 5, 50, ruleH, false)
	if len(p.runs) != 1 || !slices.Equal(p.runs[0].cuts, []runCut{{1, 10}}) {
		t.Errorf("%+v", p.runs)
	}
}

func TestSplitAtTheNearestGlyphEnd(t *testing.T) {
	t.Parallel()
	r := glyphRun("abc", 100, 110, 50, ruleH)
	r.cuts = []runCut{{1, 104}, {2, 105}}
	if p := runsOf(r); !p.splitRun(0, 104.8, 1.5) || p.runs[0].text != "ab" {
		t.Errorf("%+v", p.runs)
	}
}

// A bar's end near the start or the end of a text splits nothing off.
func TestNoSplitAtTheEndsOfARun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cut float64
		b   bar
	}{
		"start": {101, bar{100.5, 56, 130, 56.4}}, "end": {109, bar{80, 56, 109.5, 56.4}},
	} {
		r := glyphRun("xu", 100, 110, 50, ruleH)
		r.cuts = []runCut{{1, tc.cut}}
		p := runsOf(r)
		if p.splitUnder(tc.b); len(p.runs) != 1 {
			t.Errorf("%s: %+v", name, p.runs)
		}
	}
}

func TestPathAndBarCaps(t *testing.T) {
	t.Parallel()
	p := textPage()
	p.path.segs = make([][4]float64, maxBars-1)
	for range 3 {
		p.pathOp("l", []any{1.0, 1.0})
	}
	if len(p.path.segs) != maxBars {
		t.Errorf("%d segments kept, want %d", len(p.path.segs), maxBars)
	}
	p = textPage()
	p.bars = make([]bar, maxBars-1)
	p.path.rects = [][4]float64{{0, 0, 9, 1}, {0, 5, 9, 6}, {0, 8, 9, 9}}
	if p.paint(true, false); len(p.bars) != maxBars {
		t.Errorf("%d bars kept, want %d", len(p.bars), maxBars)
	}
}

// Bars are kept on pages turned by a quarter, rounding of the matrix
// aside, and stroked lines are as wide as the line width.
func TestPaintedBars(t *testing.T) {
	t.Parallel()
	for m, want := range map[[6]float64]int{
		{1, 0, 0, 1}: 1, {0, 1, -1, 0}: 1, {1, 1, -1, 1}: 0,
		{1000, 5e-4, 0, 1}: 1, {1, 0, 5e-4, 1000}: 1, {5e-4, 1000, 1, 0}: 1, {0, 1, 1000, 5e-4}: 1,
		{1, 5e-4, 0, 1}: 0, {1, 0, 5e-4, 1}: 0, {5e-4, 1, 1, 0}: 0, {0, 1, 1, 5e-4}: 0,
	} {
		p := textPage()
		p.ctm, p.path.rects = m, [][4]float64{{0, 0, 9, 1}}
		if p.paint(true, false); len(p.bars) != want {
			t.Errorf("%v: %d bars, want %d", m, len(p.bars), want)
		}
	}
	p := textPage()
	p.lw = 2
	p.path.segs = [][4]float64{{9, 20, 1, 20}, {30, 9, 30, 1}}
	if p.paint(false, true); !slices.Equal(p.bars, []bar{{1, 19, 9, 21}, {29, 1, 31, 9}}) {
		t.Errorf("stroked lines: %v", p.bars)
	}
}

func TestScriptBracesAtTheEndsOfALine(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][2]int{"^{a}": {0, 4}, "^{a": {2, 3}, "x^{a}": {3, 4}} {
		at := strings.Index(in, "a")
		if s, e := unwrapScript(in, at, at+1); s != want[0] || e != want[1] {
			t.Errorf("%q: %d to %d, want %v", in, s, e, want)
		}
	}
	// Runs whose braces open at the start of the line, or never close.
	p := barsOn([]string{"^{a} b"}, []float64{50}, run(0, 2, "a", 0, 50), run(0, 5, "b", 9, 50))
	if _, s, e, ok := p.findRuns([]int{0, 1}); !ok || s != 0 || e != 6 {
		t.Errorf("%d to %d, %v", s, e, ok)
	}
	p = barsOn([]string{"a^{b"}, []float64{50}, run(0, 0, "a", 0, 50), run(0, 3, "b", 9, 50))
	if _, _, _, ok := p.findRuns([]int{0, 1}); ok {
		t.Error("a brace that never closes")
	}
	if !enclosed("()") || enclosed("(") {
		t.Error("the shortest text in parentheses")
	}
}

func TestLocateRunsThatMoved(t *testing.T) {
	t.Parallel()
	p := barsOn([]string{"abc"}, []float64{50}, run(0, 2, "ab", 0, 50), run(1, 0, "ab", 0, 50))
	if l, at, ok := p.locate(0); !ok || l != 0 || at != 0 {
		t.Errorf("a run past the end of its line: line %d at %d, %v", l, at, ok)
	}
	if _, _, ok := p.locate(1); ok {
		t.Error("a run on a line that is not there")
	}
	// An edit takes the runs it reaches into, not those before it.
	p = barsOn([]string{"abcd"}, []float64{50}, run(0, 1, "bc", 0, 50), run(0, 0, "a", 0, 50))
	if p.edit(0, 2, 3, "x"); !p.runs[0].used || p.runs[1].used {
		t.Errorf("%+v", p.runs)
	}
}

func TestEmptyFirstLine(t *testing.T) {
	t.Parallel()
	p := barsOn([]string{"", "x/y"}, []float64{50, 50}, run(0, 0, "a", 0, 50), run(1, 0, "x/y", 0, 50))
	if p.joinAround(1, 40, 60); p.lines[1] != "x/y" {
		t.Errorf("joined with an empty line: %q", p.lines)
	}
	if p.dropEmptyLines(); !slices.Equal(p.lines, []string{"x/y"}) || p.runs[0].line != -1 || p.runs[1].line != 0 {
		t.Errorf("lines %q, runs on %d and %d", p.lines, p.runs[0].line, p.runs[1].line)
	}
}

// Runs move with their text when a line's spaces are made single, one at
// the very end too; those of other lines stay.
func TestSingleSpacesMoveTheRuns(t *testing.T) {
	t.Parallel()
	p := barsOn([]string{"a   b", "c   d"}, []float64{50, 30}, run(0, 4, "b", 0, 50), run(0, 5, "", 0, 50), run(0, -1, "?", 0, 50),
		run(0, 9, "?", 0, 50), run(1, 4, "d", 0, 30))
	got := p.singleSpaces(0)
	ats := make([]int, len(p.runs))
	for i, r := range p.runs {
		ats[i] = r.at
	}
	if got != "a b" || !slices.Equal(ats, []int{2, 3, -1, 9, 4}) {
		t.Errorf("%q, runs at %v", got, ats)
	}
}

// Bars and the text at them.

func TestHangingGlyphBox(t *testing.T) {
	t.Parallel()
	if bot, top := (&textRun{text: "∑", y: 60, h: ruleH, hang: true}).box(); bot != 60-ruleH || top != 60 {
		t.Errorf("%v to %v", bot, top)
	}
}

func TestMostBarsOfAPage(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{maxBarCandidates: "a/b", maxBarCandidates + 1: "a"} {
		p := barsOn([]string{"a", "b"}, []float64{706, 692}, run(0, 0, "a", 100, 706), run(1, 0, "b", 100, 692))
		p.bars = []bar{{100, 702.3, 105, 702.8}}
		for i := range n - 1 {
			y := -1000 - 10*float64(i)
			p.bars = append(p.bars, bar{100, y, 105, y + 0.5})
		}
		if p.applyBars(); p.lines[0] != want {
			t.Errorf("%d bars: %q, want %q", n, p.lines, want)
		}
	}
}

// What a bar crosses: glyphs (a strike), their upper parts, their
// descenders; a run without a width counts for nothing.
func TestBarThroughText(t *testing.T) {
	t.Parallel()
	x := func(text string, x0, x1, y float64) textRun { return glyphRun(text, x0, x1, y, ruleH) }
	for _, tc := range []struct {
		name string
		b    bar
		rs   []textRun
		want barKind
	}{
		{"fraction", bar{100, 50, 110, 50.4}, []textRun{x("a", 100, 110, 53), x("b", 100, 110, 43)}, barFraction},
		{"with an empty run on the bar", bar{100, 50, 110, 50.4}, []textRun{x("a", 100, 110, 53), x("b", 100, 110, 43), x("i", 105, 105, 49)}, barFraction},
		{"a short part under a long bar", bar{100, 50, 120, 50.4}, []textRun{x("a + c", 100, 120, 53), x("b", 107.5, 112.5, 43)}, barFraction},
		{"beside text that reaches a little over it", bar{100, 50, 110, 50.4}, []textRun{x("a", 100, 110, 53), x("b", 100, 110, 43), x("z", 90, 102, 49)}, barFraction},
		{"through a low sign", bar{100, 52, 110, 52.4}, []textRun{x(",", 100, 110, 50)}, barNone},
		{"a little into the glyphs' tops", bar{100, 53.7, 110, 54.1}, []textRun{x("x", 100, 110, 50)}, barOverline},
		{"through descenders", bar{100, 49.1, 110, 49.5}, []textRun{x("g", 100, 110, 50), x("x", 100, 110, 42)}, barNone},
	} {
		p := runsOf(tc.rs...)
		near := make([]int, len(tc.rs))
		for i := range near {
			near[i] = i
		}
		if got := p.look(tc.b, near, []bar{tc.b}).kind; got != tc.want {
			t.Errorf("%s: kind %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFractionPlaces(t *testing.T) {
	t.Parallel()
	b := bar{100, 50, 105, 50.4}
	// The line gave the lower part first, right before the upper one.
	p := barsOn([]string{"ba"}, []float64{50}, run(0, 1, "a", 100, 53), run(0, 0, "b", 100, 43))
	g, ok := p.fraction(b, []int{0}, []int{1})
	if !ok || p.lines[0] != "a/b" {
		t.Fatalf("%q, %v", p.lines, ok)
	}
	if want := 50.2 - barUnder*ruleH; math.Abs(p.runs[g].y-want) > 1e-9 {
		t.Errorf("the fraction's baseline is %v, want %v", p.runs[g].y, want)
	}
}

func TestRootSignAfterItsTextInsideALine(t *testing.T) {
	t.Parallel()
	p := barsOn([]string{"so ab√ c"}, []float64{700}, run(0, 3, "ab", 110, 700), run(0, 5, "√", 105, 708))
	p.bars = []bar{{110, 708.5, 120, 708.9}}
	if p.applyBars(); !slices.Equal(p.lines, []string{"so √ab c"}) {
		t.Errorf("%q", p.lines)
	}
}

// Limits of operators whose text stands first on the page.

// opLast is a page with one line per run, the operator last.
func opLast(op textRun, rs ...textRun) (p *pageText, i int) {
	return runsOf(append(slices.Clone(rs), op)...), len(rs)
}

func TestSideLimitShownFirst(t *testing.T) {
	t.Parallel()
	x := func(y float64) textRun { return glyphRun("x", 107, 111, y, 7) }
	p, i := opLast(glyphRun("∫", 100, 106, 50, ruleH), x(47), x(40))
	l := opLook{home: -1, y: 50, h: ruleH, size: ruleH}
	if p.sideRows(i, &l); !slices.EqualFunc(l.lower, [][]int{{0}}, slices.Equal[[]int]) {
		t.Errorf("under %v, want the first run", l.lower)
	}
}

func TestHomeShownFirst(t *testing.T) {
	t.Parallel()
	hang := textRun{text: "∑", x0: 100, x1: 110, y: 60, h: ruleH, hang: true}
	plain := glyphRun("∑", 100, 110, 50, ruleH)
	text := func(x, y, h float64) textRun { return glyphRun("x", x, x+5, y, h) }
	// Beside a hanging sign: its home gives the baseline and the bottom.
	p, i := opLast(hang, text(112, 50, ruleH))
	if l, ok := p.lookOp(i); !ok || l.home != 0 || l.y != 50 || l.bot != 2*(50+axisHeight*ruleH)-60 {
		t.Errorf("hanging sign: %+v, %v", l, ok)
	}
	// Alone it reaches a font height down.
	p, i = opLast(hang)
	if l, _ := p.lookOp(i); l.home != -1 || l.bot != 60-ruleH || l.top != 60 {
		t.Errorf("hanging sign alone: %+v", l)
	}
	// Smaller text that is nearer does not take the place of the home.
	p, i = opLast(plain, text(116, 50, ruleH), text(111, 50, 0.45*ruleH))
	if l, ok := p.lookOp(i); !ok || l.home != 0 {
		t.Errorf("plain sign: %+v, %v", l, ok)
	}
	// A sign hardly larger than the text beside it is measured alone.
	p, i = opLast(plain, text(112, 50, 0.84*ruleH))
	if l, ok := p.lookOp(i); !ok || l.home != -1 {
		t.Errorf("sign beside text about as large: %+v, %v", l, ok)
	}
	// Text of more than a third of the sign's size may be its home.
	for size, want := range map[float64]int{1 / opMax * 1.05: 0, 1 / opMax * 0.75: -1} {
		p, i = opLast(plain, text(112, 50, size*ruleH))
		if l, _ := p.lookOp(i); l.home != want {
			t.Errorf("text %v as large: home %d, want %d", size, l.home, want)
		}
	}
}

func TestLimitRowsShownFirst(t *testing.T) {
	t.Parallel()
	const sh = 7.0
	op := glyphRun("∑", 100, 120, 50, ruleH)
	x := func(x0, x1, y, h float64) textRun { return glyphRun("x", x0, x1, y, h) }
	for _, tc := range []struct {
		name string
		rs   []textRun
		want [][]int
	}{
		{"the nearer first", []textRun{x(105, 115, 62, sh), x(105, 115, 67, sh)}, [][]int{{1}, {0}}},
		{"in two pieces", []textRun{x(103, 108, 65, sh), x(109, 117, 65, sh)}, [][]int{{0, 1}}},
		{"the right piece is nearer", []textRun{x(103, 108, 65.5, sh), x(109, 117, 65, sh)}, [][]int{{0, 1}}},
		{"part of a line", []textRun{x(116, 150, 65, ruleH), x(105, 115, 65, sh)}, nil},
		{"text beside the sign, nearer", []textRun{x(121, 131, 61, sh), x(105, 115, 67, sh)}, [][]int{{1}}},
		{"pieces past the sign's ends", []textRun{x(94, 99.5, 65, sh), x(100, 120, 65, sh), x(120.5, 126, 65, sh)}, [][]int{{0, 1, 2}}},
	} {
		p, i := opLast(op, tc.rs...)
		if got := p.limitRows(i, 60, 70, true, ruleH); !slices.EqualFunc(got, tc.want, slices.Equal[[]int]) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// More rows than a limit has.
	var rs []textRun
	for k := range maxLimitRows + 2 {
		rs = append(rs, x(105, 115, 62+5*float64(k), sh))
	}
	p, i := opLast(op, rs...)
	if got := p.limitRows(i, 60, 70, true, ruleH); len(got) != maxLimitRows {
		t.Errorf("%d rows, want %d", len(got), maxLimitRows)
	}
}

func TestOperatorsAndScriptsAtTheirEnds(t *testing.T) {
	t.Parallel()
	p, i := opLast(glyphRun("∑", 100, 110, 50, ruleH), glyphRun("∑", 150, 160, 50, ruleH))
	if got := p.neighborOps(i); !slices.Equal(got, []int{0}) {
		t.Errorf("neighbors %v", got)
	}
	// A script that is shown with its mark, right after the operator.
	p = barsOn([]string{"∑_{i}"}, []float64{50}, run(0, 0, "∑", 100, 50), run(0, len("∑"), "_", 105, 50))
	if got := p.scriptsOf(0); len(got) != 1 || !got[1] {
		t.Errorf("scripts %v", got)
	}
}

// placeLimits takes the limits out of their lines, in whatever order
// they stand there, and writes them after the operator.
func TestLimitsOutOfTheirLines(t *testing.T) {
	t.Parallel()
	const sh = 7.0
	op := func(line, at int) textRun {
		r := glyphRun("∑", 100, 110, 50, ruleH)
		r.line, r.at = line, at
		return r
	}
	small := func(line, at int, text string, y float64) textRun {
		r := glyphRun(text, 102, 108, y, sh)
		r.line, r.at = line, at
		return r
	}
	big := func(line, at int) textRun {
		r := glyphRun("x", 112, 117, 50, ruleH)
		r.line, r.at = line, at
		return r
	}
	for _, tc := range []struct {
		name  string
		lines []string
		rs    []textRun
		want  []string
	}{
		{"both on one line, the upper first", []string{"n i", "∑ x"}, []textRun{op(1, 0), small(0, 2, "i", 40), small(0, 0, "n", 61), big(1, 4)}, []string{"∑_{i}^{n} x"}},
		{"both on one line, the lower first", []string{"i n", "∑ x"}, []textRun{op(1, 0), small(0, 0, "i", 40), small(0, 2, "n", 61), big(1, 4)}, []string{"∑_{i}^{n} x"}},
		{"both on one line, no space between", []string{"ni", "∑ x"}, []textRun{op(1, 0), small(0, 1, "i", 40), small(0, 0, "n", 61), big(1, 4)}, []string{"∑_{i}^{n} x"}},
		{"another row between", []string{"i n", "j", "∑ x"},
			[]textRun{op(2, 0), small(0, 0, "i", 40), small(1, 0, "j", 35), small(0, 2, "n", 61), big(2, 4)}, []string{`∑_{i \\ j}^{n} x`}},
		{"a superscript on its line", []string{"i", "∑^{n} x"}, []textRun{op(1, 0), small(0, 0, "i", 40), small(1, 5, "n", 53), big(1, 8)}, []string{"∑_{i}^{n} x"}},
		{"its text first on the page", []string{"∑ x", "i"}, []textRun{big(0, 4), op(0, 0), small(1, 0, "i", 40)}, []string{"∑_{i} x"}},
		{"its text read as a script", []string{"∑^{x}", "i"}, []textRun{big(0, 5), op(0, 0), small(1, 0, "i", 40)}, []string{"∑_{i} x"}},
		{"its text on another line", []string{"x", "∑", "i"}, []textRun{big(0, 0), op(1, 0), small(2, 0, "i", 40)}, []string{"∑_{i} x"}},
	} {
		p := barsOn(slices.Clone(tc.lines), make([]float64, len(tc.lines)), tc.rs...)
		if p.applyLimits(); !slices.Equal(p.lines, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, p.lines, tc.want)
		}
	}
}

// The line of an operator takes the lines about on its baseline: within
// homeTol of the text's height, also where that is more than the sign.
func TestLinesAroundAnOperator(t *testing.T) {
	t.Parallel()
	const large = 3 * ruleH
	lower := []textRun{glyphRun("min", 100, 115, 50, ruleH), glyphRun("i", 104, 111, 40, 7), glyphRun("x", 118, 130, 50, large)}
	upper := []textRun{glyphRun("∑", 100, 115, 50, ruleH), glyphRun("n", 104, 111, 61, 7), glyphRun("x", 118, 123, 50, ruleH)}
	for _, tc := range []struct {
		name   string
		rs     []textRun
		y      float64
		joined string
	}{
		{"above", lower, 50 + homeTol*large*0.9, "y = min_{i} x"}, {"far above", lower, 50 + homeTol*large*2, ""},
		{"below", upper, 50 - homeTol*ruleH/2, "y = ∑^{n} x"}, {"far below", upper, 50 - homeTol*ruleH*2, ""},
	} {
		op, limit, home := tc.rs[0], tc.rs[1], tc.rs[2]
		op.line, limit.line, home.line = 1, 2, 1
		home.at = len(op.text) + 1
		p := barsOn([]string{"y =", op.text + " x", limit.text}, []float64{tc.y, 50, limit.y}, op, limit, home)
		if !p.placeLimits(0) {
			t.Fatalf("%s: no limit: %+v", tc.name, p.runs)
		}
		if got := p.lines[0]; got != tc.joined && (tc.joined != "" || got != "y =") {
			t.Errorf("%s: %q", tc.name, p.lines)
		}
	}
}

// Scripts.

func TestScriptOnALineWithoutABaseline(t *testing.T) {
	t.Parallel()
	p := supPage()
	p.hung = true
	if _, in := p.scripts(121, 53, 7); !in {
		t.Error("text on the baseline of an open script left it")
	}
}

// A glyph a little larger than its line's text makes the line as high.
func TestLargerGlyphRaisesItsLine(t *testing.T) {
	t.Parallel()
	if p := linePage(); !p.placeHang(52, 1.1*ruleH) || p.hung || p.lineH != 1.1*ruleH {
		t.Errorf("line height %v, hung %v", p.lineH, p.hung)
	}
}

func TestCloseShortScripts(t *testing.T) {
	t.Parallel()
	for shown, want := range map[string]string{"": "f", "a bc": "f^{a bc}", "ab cd": "f ab cd"} {
		p := linePage()
		p.push(true, 110, 53, 7, -1)
		p.cur.WriteString(shown)
		if p.closeTo(0); p.cur.String() != want {
			t.Errorf("%q: %q, want %q", shown, p.cur.String(), want)
		}
	}
}

// The first run of a page moves with its text like any other.
func TestFirstRunOfThePageMoves(t *testing.T) {
	t.Parallel()
	p := &pageText{runs: []textRun{{at: 3}}}
	if p.shiftRuns(3, 2); p.runs[0].at != 5 {
		t.Errorf("shifted to %d", p.runs[0].at)
	}
	p = &pageText{runs: []textRun{{at: 2, text: "′"}}}
	if p.primeRuns("^{′", 0); p.runs[0].at != 0 || p.runs[0].text != "'" {
		t.Errorf("a prime: %+v", p.runs[0])
	}
	// A superscript that opens the line, then the subscript of its base.
	p = &pageText{}
	p.push(true, 100, 53, 7, -1)
	p.cur.WriteString("2")
	p.runs = []textRun{{text: "2", at: 2}}
	p.closeTo(0)
	p.push(false, 100, 47, 7, 0)
	p.cur.WriteString("i")
	p.runs = append(p.runs, textRun{text: "i", at: 6})
	if p.closeTo(0); p.cur.String() != "_{i}^{2}" || p.runs[0].at != 6 || p.runs[1].at != 2 {
		t.Errorf("%q, runs %+v", p.cur.String(), p.runs)
	}
}
