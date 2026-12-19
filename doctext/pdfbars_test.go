// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"strings"
	"testing"
)

// The tests below set text in Helvetica without widths: every glyph is
// half the font size wide.

// barPage extracts one page of drawn content.
func barPage(t *testing.T, content string) string {
	t.Helper()
	return readAll(t, extract(t, buildPDF(t, nil, helv, false, content)))
}

// A fraction bar drawn between two pieces of text gives "above/below":
// inline (the parts set smaller, raised and lowered), displayed (the
// parts on their own baselines, joined back with the line around them),
// with a bar drawn as a filled rectangle or a stroked line, under a
// scaled transformation, and with parentheses around parts of more than
// one token.
func TestPDFFractionBars(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, content, want string
	}{
		{"inline", "BT /F1 10 Tf 72 700 Td (larger than ) Tj ET\n" +
			"BT /F1 7 Tf 133 704 Td (n) Tj ET\n132.5 701.5 4.5 0.4 re f\nBT /F1 7 Tf 133 696.5 Td (m) Tj ET\n" +
			"BT /F1 10 Tf 139 700 Td (is) Tj ET\n", "larger than n/m is"},
		{"inline bar first", "BT /F1 10 Tf 72 700 Td (larger than ) Tj ET\n132.5 701.5 4.5 0.4 re f\n" +
			"BT /F1 7 Tf 133 704 Td (n) Tj ET\nBT /F1 7 Tf 133 696.5 Td (m) Tj ET\n" +
			"BT /F1 10 Tf 139 700 Td (is) Tj ET\n", "larger than n/m is"},
		{"display", "BT /F1 10 Tf 72 700 Td (x = ) Tj ET\nBT /F1 10 Tf 95 707 Td (a + b) Tj ET\n94 702.3 27 0.5 re f\n" +
			"BT /F1 10 Tf 105 693 Td (2) Tj ET\nBT /F1 10 Tf 123 700 Td (+ 1) Tj ET\n", "x = (a + b)/2 + 1"},
		{"stroked and scaled", "BT /F1 10 Tf 72 700 Td (x = ) Tj ET\nBT /F1 10 Tf 95 707 Td (a + b) Tj ET\n" +
			"q 0.1 0 0 0.1 0 0 cm 5 w 940 7025 m 1210 7025 l S Q\n" +
			"BT /F1 10 Tf 100 693 Td (n+1) Tj ET\nBT /F1 10 Tf 123 700 Td (+ 1) Tj ET\n", "x = (a + b)/(n+1) + 1"},
		{"two displayed fractions", "BT /F1 10 Tf 95 707 Td (a) Tj ET\n94 702.3 7 0.5 re f\nBT /F1 10 Tf 95 693 Td (b) Tj ET\n" +
			"BT /F1 10 Tf 105 700 Td (+) Tj ET\nBT /F1 10 Tf 116 707 Td (c) Tj ET\n115 702.3 7 0.5 re f\n" +
			"BT /F1 10 Tf 116 693 Td (d) Tj ET\n", "a/b + c/d"},
		{"two fractions", "BT /F1 10 Tf 72 700 Td (so ) Tj ET\nBT /F1 7 Tf 88 704 Td (a) Tj ET\n87.5 701.5 4.5 0.4 re f\n" +
			"BT /F1 7 Tf 88 696.5 Td (b) Tj ET\nBT /F1 10 Tf 94 700 Td ( and ) Tj ET\n" +
			"BT /F1 7 Tf 120 704 Td (c) Tj ET\n119.5 701.5 4.5 0.4 re f\nBT /F1 7 Tf 120 696.5 Td (d) Tj ET\n" +
			"BT /F1 10 Tf 126 700 Td ( hold) Tj ET\n", "so a/b and c/d hold"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := barPage(t, tc.content); !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// A short bar right above text, with no numerator above the bar, is an
// overline: "‾A", "‾(A + B)", also under a line of text at the usual
// leading.
func TestPDFOverlines(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, content, want string
	}{
		{"complements", "BT /F1 10 Tf 72 700 Td (A + B) Tj ( = ) Tj (A) Tj ET\n72 708 25 0.4 re f\n112 708 5 0.4 re f\n",
			"‾(A + B) = ‾A"},
		{"x height", "BT /F1 10 Tf 72 700 Td (the mean ) Tj (x) Tj ET\n117 705.5 5 0.4 re f\n", "the mean ‾x"},
		{"stroked", "BT /F1 10 Tf 72 700 Td (not ) Tj (M) Tj ET\n0.4 w 92 708 m 97 708 l S\n", "not ‾M"},
		// The line above at the usual leading: its baseline lies just
		// above the overline, and a word of it right over the bar.
		{"line above", "BT /F1 10 Tf 72 712 Td (ratio) Tj ET\nBT /F1 10 Tf 85 712 Td (is) Tj ET\n" +
			"BT /F1 10 Tf 100 712 Td (big) Tj ET\nBT /F1 10 Tf 72 700 Td (so ) Tj (M) Tj ( = N) Tj ET\n87 708 5 0.4 re f\n",
			"so ‾M = N"},
		{"line above in one string", "BT /F1 10 Tf 60 712 Td (wide line above) Tj ET\nBT /F1 10 Tf 72 700 Td (A) Tj ET\n" +
			"72 708 5 0.4 re f\n", "‾A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := barPage(t, tc.content); !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Bars that are no fraction or overline change nothing: an underline
// with the next line below it, a table's header rule, the edges of a box
// around text, a long separator, a strike through text, a signature
// line, a highlight behind text, curves and rotated drawings.
func TestPDFBarsThatStayDrawings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, content string
		wants         []string
	}{
		{"underline", "BT /F1 10 Tf 72 700 Td (see) Tj ( the) Tj ( rules) Tj ET\n92 699 15 0.5 re f\n" +
			"BT /F1 10 Tf 72 688 Td (first) Tj ( and) Tj ( last) Tj ET\n", []string{"see the rules", "first and last"}},
		{"underline of a whole line", "BT /F1 10 Tf 72 700 Td (Heading) Tj ET\n72 699 35 0.5 re f\n" +
			"BT /F1 10 Tf 72 688 Td (Body) Tj ET\n", []string{"Heading", "Body"}},
		{"table header rule", "BT /F1 10 Tf 72 700 Td (Name) Tj ET\nBT /F1 10 Tf 200 700 Td (Value) Tj ET\n" +
			"72 695 180 0.5 re f\nBT /F1 10 Tf 72 684 Td (Alice) Tj ET\nBT /F1 10 Tf 200 684 Td (42) Tj ET\n",
			[]string{"Name Value", "Alice 42"}},
		// A rule under one header cell of a table: it reaches past the
		// cell's text by the cell's padding.
		{"rule under one table cell", "BT /F1 10 Tf 72 700 Td (Results) Tj ET\n66 696 47 0.4 re f\n" +
			"BT /F1 10 Tf 88 686 Td (A) Tj ET\nBT /F1 10 Tf 130 686 Td (B) Tj ET\n", []string{"Results", "A B"}},
		{"box", "0.5 w 70 696 30 13 re S\nBT /F1 10 Tf 72 700 Td (Note) Tj ET\n" +
			"BT /F1 10 Tf 72 686 Td (Body) Tj ET\n", []string{"Note", "Body"}},
		{"separator", "BT /F1 10 Tf 72 700 Td (end of one part) Tj ET\n72 694 468 0.5 re f\n" +
			"BT /F1 10 Tf 72 684 Td (start of the next) Tj ET\n", []string{"end of one part", "start of the next"}},
		{"strike", "BT /F1 10 Tf 72 700 Td (old price) Tj ET\n72 703 45 0.5 re f\n" +
			"BT /F1 10 Tf 72 688 Td (new) Tj ET\n", []string{"old price", "new"}},
		{"signature line", "72 712 100 0.5 re f\nBT /F1 10 Tf 72 700 Td (Signature) Tj ET\n", []string{"Signature"}},
		{"highlight", "70 697 60 12 re f\nBT /F1 10 Tf 72 700 Td (marked) Tj ET\n", []string{"marked"}},
		{"curve", "BT /F1 10 Tf 72 700 Td (A) Tj ET\n72 708 m 74 709 75 709 77 708 c S\n", []string{"A"}},
		{"rotated", "q 0.7 0.7 -0.7 0.7 0 0 cm 72 708 5 0.4 re f Q\nBT /F1 10 Tf 72 700 Td (A) Tj ET\n", []string{"A"}},
		{"too thick for the text", "BT /F1 10 Tf 72 700 Td (A) Tj ET\n72 708 5 3 re f\n", []string{"A"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := barPage(t, tc.content)
			if strings.ContainsAny(got, "/‾") {
				t.Errorf("got %q: a drawing read as a bar", got)
			}
			for _, w := range tc.wants {
				if !strings.Contains(got, w) {
					t.Errorf("got %q, want %q", got, w)
				}
			}
		})
	}
}

// Parts in parentheses unless they are one token.
func TestWrapPart(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"n": "n", " x^{2} ": "x^{2}", "a + b": "(a + b)", "n′": "n′", "A∪B": "(A∪B)",
		"‾M": "‾M", "(‾M)": "(‾M)", "(a)(b)": "((a)(b))", "(a": "((a)"} {
		if got := wrapPart(in); got != want {
			t.Errorf("wrapPart(%q) = %q, want %q", in, got, want)
		}
	}
}

// barsOn is a page of lines (with their baselines) and the runs on them,
// ready for applyBars.
func barsOn(lines []string, ys []float64, runs ...textRun) *pageText {
	p := &pageText{lines: lines, ys: ys, runs: runs}
	p.heights = make([]float64, len(lines))
	p.bolds = make([]bool, len(lines))
	return p
}

// run is a text run of font height 10, one glyph 5 wide.
func run(line, at int, text string, x0, y float64) textRun {
	return textRun{line: line, at: at, text: text, x0: x0, x1: x0 + 5*float64(len([]rune(text))), y: y, h: 10}
}

// The steps of applyBars on lines made by hand: where runs are found in
// their lines, script braces around the parts, parts that overlap or
// have text between them, and bars that share a run.
func TestApplyBarsSteps(t *testing.T) {
	t.Parallel()
	frac := bar{94, 702.3, 121, 702.8}
	for _, tc := range []struct {
		name  string
		page  *pageText
		bars  []bar
		wants []string
	}{
		{"offset stale, text unique", barsOn([]string{"x = ab", "cd"}, []float64{700, 690},
			run(0, 0, "ab", 102, 707), run(1, 0, "cd", 102, 693)), []bar{{100, 702.3, 114, 702.8}}, []string{"x = ab/cd"}},
		{"offset stale, text twice", barsOn([]string{"ab ab", "cd"}, []float64{707, 693},
			run(0, 9, "ab", 102, 707), run(1, 0, "cd", 102, 693)), []bar{{100, 702.3, 114, 702.8}}, []string{"ab ab", "⟨bar?⟩cd"}},
		{"line gone", barsOn([]string{"ab"}, []float64{707}, run(0, 0, "ab", 102, 707), run(5, 0, "cd", 102, 693)),
			[]bar{{100, 702.3, 114, 702.8}}, []string{"ab"}},
		{"part on two lines", barsOn([]string{"a", "b", "cd"}, []float64{707, 707, 693},
			run(0, 0, "a", 102, 707), run(1, 0, "b", 107, 707), run(2, 0, "cd", 102, 693)),
			[]bar{{100, 702.3, 114, 702.8}}, []string{"a", "b", "⟨bar?⟩cd"}},
		{"text between the runs of a part", barsOn([]string{"a zzz b", "cd"}, []float64{707, 693},
			run(0, 0, "a", 102, 707), run(0, 6, "b", 107, 707), run(1, 0, "cd", 102, 693)),
			[]bar{{100, 702.3, 114, 702.8}}, []string{"a zzz b", "⟨bar?⟩cd"}},
		{"same line, braces closed and opened", barsOn([]string{"so ^{n}_{m} is"}, []float64{700},
			run(0, 5, "n", 102, 707), run(0, 10, "m", 102, 693)), []bar{{101, 702.3, 108, 702.8}}, []string{"so n/m is"}},
		{"same line with a base", barsOn([]string{"e^{n}_{m} is"}, []float64{700},
			run(0, 3, "n", 102, 707), run(0, 8, "m", 102, 693)), []bar{{101, 702.3, 108, 702.8}}, []string{"e^{n/m} is"}},
		{"same line, text between the parts", barsOn([]string{"n and m"}, []float64{700},
			run(0, 0, "n", 102, 707), run(0, 6, "m", 102, 693)), []bar{{101, 702.3, 108, 702.8}}, []string{"n and ⟨bar?⟩m"}},
		{"same line, parts overlap", barsOn([]string{"nm"}, []float64{700},
			textRun{line: 0, at: 0, text: "nm", x0: 102, x1: 107, y: 707, h: 10}, textRun{line: 0, at: 1, text: "m", x0: 102, x1: 107,
				y: 693, h: 10}), []bar{{101, 702.3, 108, 702.8}}, []string{"n⟨bar?⟩m"}},
		{"brace closed but not opened", barsOn([]string{"x n}", "m"}, []float64{707, 693},
			textRun{line: 0, at: 2, text: "n}", x0: 102, x1: 107, y: 707, h: 10}, run(1, 0, "m", 102, 693)),
			[]bar{{101, 702.3, 108, 702.8}}, []string{"x n}", "⟨bar?⟩m"}},
		{"brace opened in the part", barsOn([]string{"^{n}", "m"}, []float64{707, 693},
			textRun{line: 0, at: 0, text: "^{n", x0: 102, x1: 107, y: 707, h: 10}, run(1, 0, "m", 102, 693)),
			[]bar{{101, 702.3, 108, 702.8}}, []string{"n/m"}},
		{"two bars, one run", barsOn([]string{"ab", "cd"}, []float64{707, 693},
			run(0, 0, "ab", 102, 707), run(1, 0, "cd", 102, 693)), []bar{{100, 702.3, 114, 702.8}, {99, 702.3, 115, 702.8}},
			[]string{"ab/cd"}},
		{"bar too short for the text", barsOn([]string{"a", "b"}, []float64{707, 693}, run(0, 0, "a", 102, 707),
			run(1, 0, "b", 102, 693)), []bar{{103, 702.5, 104, 702.6}}, []string{"a", "b"}},
		{"empty run and far text", barsOn([]string{"a", "b", "far"}, []float64{707, 693, 600},
			textRun{line: 0, at: 0, text: "a", x0: 102, x1: 102, y: 707, h: 10}, run(1, 0, "b", 102, 693), run(2, 0, "far", 100, 600)),
			[]bar{{100, 702.3, 115, 702.8}}, []string{"a", "b", "far"}},
		{"flush left lines", barsOn([]string{"abcd", "abc"}, []float64{707, 693},
			run(0, 0, "abcd", 100, 707), textRun{line: 1, at: 0, text: "abc", x0: 100, x1: 116, y: 693, h: 10}),
			[]bar{{100, 702.3, 120, 702.8}}, []string{"abcd", "⟨bar?⟩abc"}},
		{"script inside a part", barsOn([]string{"x^{2}y", "z"}, []float64{707, 693},
			run(0, 0, "x", 100, 707), textRun{line: 0, at: 3, text: "2", x0: 105, x1: 108, y: 711, h: 7}, run(0, 5, "y", 108, 707),
			run(1, 0, "z", 104, 693)), []bar{{99, 702.3, 114, 702.8}}, []string{"x^{2}y/z"}},
		{"script opened before a part", barsOn([]string{"x^{2}y", "z"}, []float64{707, 693},
			textRun{line: 0, at: 3, text: "2", x0: 105, x1: 108, y: 711, h: 7}, run(0, 5, "y", 108, 707),
			run(1, 0, "z", 107, 693)), []bar{{104, 702.3, 114, 702.8}}, []string{"x^{2}y/z"}},
		{"parts apart", barsOn([]string{"a b", "cd"}, []float64{707, 693},
			run(0, 0, "a", 95, 707), run(0, 2, "b", 115, 707), run(1, 0, "cd", 102, 693)), []bar{frac}, []string{"a b", "cd"}},
		{"line above, so an overline", barsOn([]string{"x ab", "cd"}, []float64{707, 693},
			run(0, 0, "x", 92, 707), run(0, 2, "ab", 102, 707), run(1, 0, "cd", 102, 693)),
			[]bar{{100, 702.3, 114, 702.8}}, []string{"x ab", "‾cd"}},
		{"denominator joins text without a space", barsOn([]string{"a", "x(b)y"}, []float64{707, 693},
			run(0, 0, "a", 102, 707), textRun{line: 1, at: 2, text: "b", x0: 102, x1: 107, y: 693, h: 10}),
			[]bar{{101, 702.3, 108, 702.8}}, []string{"a/b x( )y"}},
		{"empty lines before the fraction", barsOn([]string{"x =", " ", "a", "b"}, []float64{700, 0, 707, 693},
			run(2, 0, "a", 102, 707), run(3, 0, "b", 102, 693)), []bar{{101, 702.3, 108, 702.8}}, []string{"x = a/b"}},
		{"overline not found", barsOn([]string{"M M"}, []float64{700}, run(0, 9, "M", 102, 700)),
			[]bar{{102, 708, 107, 708.4}}, []string{"M M"}},
		{"root", barsOn([]string{"√", "x + 1"}, []float64{702, 693}, textRun{line: 0, at: 0, text: "√", x0: 95, x1: 100, y: 702, h: 10},
			run(1, 0, "x + 1", 100, 693)), []bar{{100, 702, 125, 702.4}}, []string{"√(x + 1)"}},
		{"radical apart from the bar", barsOn([]string{"√", "x + 1"}, []float64{702, 693},
			textRun{line: 0, at: 0, text: "√", x0: 85, x1: 90, y: 702, h: 10}, run(1, 0, "x + 1", 100, 693)),
			[]bar{{100, 702, 125, 702.4}}, []string{"√", "‾(x + 1)"}},
		{"bar through capitals", barsOn([]string{"A"}, []float64{700}, run(0, 0, "A", 100, 700)),
			[]bar{{100, 704.8, 105, 705.2}}, []string{"A"}},
		// The part above is part of a line, and the text below too far
		// for an overline: neither, but over text.
		{"crowded fraction", barsOn([]string{"abc x", "ce"}, []float64{707, 692.3},
			run(0, 0, "abc", 100, 707), run(0, 4, "x", 117, 707), run(1, 0, "ce", 102, 692.3)),
			[]bar{{100, 702.3, 114, 702.8}}, []string{"abc x", "⟨bar?⟩ce"}},
		{"overline over runs apart", barsOn([]string{"A B"}, []float64{700}, run(0, 0, "A", 102, 700), run(0, 2, "B", 120, 700)),
			[]bar{{102, 708, 125, 708.4}}, []string{"A B"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := tc.page
			p.bars = tc.bars
			p.applyBars()
			if strings.Join(p.lines, "|") != strings.Join(tc.wants, "|") {
				t.Errorf("lines %q, want %q", p.lines, tc.wants)
			}
		})
	}
}

// The bookkeeping of runs: a full page keeps no more, a line that stays
// empty drops its runs, broken path operands are skipped and a page
// without runs or bars is left alone.
func TestBarBookkeeping(t *testing.T) {
	t.Parallel()
	p := newPageText(nil, nil)
	p.cur.WriteString("abc")
	p.runs = make([]textRun, maxRuns)
	p.addRun(0, 0, 0, 10, false)
	p.addRun(9, 0, 0, 10, false)
	if len(p.runs) != maxRuns {
		t.Errorf("runs %d", len(p.runs))
	}
	q := newPageText(nil, nil)
	q.runs = []textRun{{line: 0, text: "x"}}
	q.endRuns(0, false)
	if q.runs[0].line != -1 {
		t.Errorf("run of an empty line on line %d", q.runs[0].line)
	}
	q.pathOp("m", nil)
	q.pathOp("re", []any{int64(1)})
	q.path.rects = make([][4]float64, maxBars)
	q.pathOp("re", []any{int64(1), int64(1), int64(1), int64(1)})
	q.pathOp("l", []any{int64(1), int64(1)})
	if len(q.path.rects) != maxBars || len(q.path.segs) != 1 {
		t.Errorf("rects %d segs %d", len(q.path.rects), len(q.path.segs))
	}
	q.applyBars()
	if _, _, _, ok := q.findRuns(nil); ok {
		t.Error("no runs found somewhere")
	}
	if cmpFloat(2, 1) != 1 || cmpFloat(1, 1) != 0 || cmpFloat(1, 2) != -1 {
		t.Error("cmpFloat")
	}
}

// A part's script braces go when its runs share one baseline and size,
// set braces stay; glyph boxes follow the characters.
func TestBarPartsAndBoxes(t *testing.T) {
	t.Parallel()
	p := &pageText{runs: []textRun{run(0, 0, "a", 0, 700), run(0, 0, "b", 5, 700), run(0, 0, "c", 10, 703)}}
	if got := p.flat("^{a}{1,2}_{b}", []int{0, 1}); got != "a{1,2}b" {
		t.Errorf("flat %q", got)
	}
	if got := p.flat("a^{c}", []int{0, 2}); got != "a^{c}" {
		t.Errorf("flat with a script %q", got)
	}
	for text, want := range map[string][2]float64{"j": {697.8, 706.7}, ",": {698, 701}, "x": {700, 704.5}, "(": {697.5, 707.5}} {
		r := run(0, 0, text, 0, 700)
		if bot, top := r.box(); math.Abs(bot-want[0]) > 1e-9 || math.Abs(top-want[1]) > 1e-9 {
			t.Errorf("box of %q: %v %v, want %v", text, bot, top, want)
		}
	}
}
