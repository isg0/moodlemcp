// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"slices"
	"strings"
	"testing"
)

// lookOp finds an operator's home line and its limits: each case puts one
// text just inside or just outside of where it is looked for. Text is
// "x" (no depth, 0.45 of its font high).
func TestLookOpPlaces(t *testing.T) {
	t.Parallel()
	const sh = 7.0
	hang := textRun{text: "∑", x0: 100, x1: 120, y: 60, h: ruleH, hang: true}
	plain := glyphRun("∑", 100, 120, 50, ruleH)
	large := glyphRun("∑", 100, 120, 50, 1.5*ruleH)
	text := func(y, h float64) textRun { return glyphRun("x", 125, 135, y, h) }
	limit := func(y, h float64) textRun { return glyphRun("x", 105, 115, y, h) }
	under := func(top float64) textRun { return limit(top-0.45*sh, sh) }
	home := func(l opLook) bool { return l.home > 0 }
	lower := func(l opLook) bool { return l.lower != nil }
	upper := func(l opLook) bool { return l.upper != nil }
	const h, in = ruleH, 1.0
	// The home of a hanging sign with a limit under it whose top is at 40:
	// around half way between them, less the axis.
	axis := (60.0+40)/2 - axisHeight*h
	for _, tc := range []struct {
		name  string
		op    textRun
		lo    float64
		hi    float64
		at    func(y float64) []textRun
		found func(opLook) bool
	}{
		{"home of a hanging sign", hang, 60 - hangMax*h, 60 - homeMin*h, func(y float64) []textRun { return []textRun{text(y, h)} }, home},
		{"home of one with a limit", hang, axis - homeTol*h, axis + limGap*h, func(y float64) []textRun { return []textRun{under(40), text(y, h)} },
			func(l opLook) bool { return l.home == 2 }},
		{"limit under a hanging sign", hang, 60 - (hangMax+limGap)*h, 60 - homeMin*h, func(y float64) []textRun { return []textRun{under(y)} }, lower},
		{"limit over a hanging sign", hang, 60 - limInside*h, 60 + limGap*h, func(y float64) []textRun { return []textRun{limit(y, sh)} }, upper},
		// Beside larger text a limit may be larger too.
		{"larger text beside a hanging sign", hang, 60 - hangMax*h, 60 + hangLow*h, func(y float64) []textRun { return []textRun{limit(62, 0.95*h), text(y, 1.2*h)} }, upper},
		{"home of a sign", plain, 50 - homeTol*h, 50 + homeTol*h, func(y float64) []textRun { return []textRun{text(y, h)} }, home},
		{"home of a large sign", large, 50 - homeTol*1.5*h, 50 + homeTol*1.5*h, func(y float64) []textRun { return []textRun{text(y, h)} }, home},
		{"limit under a sign", plain, 50 - limReach*h, 50 + limInside*h, func(y float64) []textRun { return []textRun{under(y)} }, lower},
		{"limit over a sign", plain, 50 + homeMin*h, 50 + limReach*h, func(y float64) []textRun { return []textRun{limit(y, sh)} }, upper},
	} {
		d := min(in, (tc.hi-tc.lo)/4) / 2
		for y, want := range map[float64]bool{tc.lo + d: true, tc.hi - d: true, tc.lo - d: false, tc.hi + d: false} {
			l, ok := runsOf(append([]textRun{tc.op}, tc.at(y)...)...).lookOp(0)
			if !ok || tc.found(l) != want {
				t.Errorf("%s at %v: found %v, want %v (%+v)", tc.name, y, !want, want, l)
			}
		}
	}
	// A sign only a little larger than small text is no display sign.
	for size, want := range map[float64]bool{ruleH: true, 1.27 * ruleH: false, 0.3 * ruleH: false} {
		if l, _ := runsOf(large, text(50, size)).lookOp(0); home(l) != want {
			t.Errorf("text of size %v beside a sign of %v: home %v", size, large.h, !want)
		}
	}
	// A hanging sign reaches as far under its line's axis as over it, and
	// at least hangOut under its top.
	for _, tc := range []struct{ y, h, bot float64 }{{41, h, 2*(41+axisHeight*h) - 60}, {54.5, 1.4 * h, 60 - hangOut*h}} {
		if l, _ := runsOf(hang, text(tc.y, tc.h)).lookOp(0); l.bot != tc.bot || l.top != 60 || l.y != tc.y {
			t.Errorf("text at %v: %+v, want the bottom at %v", tc.y, l, tc.bot)
		}
	}
}

// More rows and pieces of a limit: a second row that overlaps the first a
// little, a raised piece, and a line that ends right before the limit.
func TestLimitRowsMore(t *testing.T) {
	t.Parallel()
	const sh = 7.0
	op := glyphRun("∑", 100, 120, 50, ruleH)
	x := func(x0, x1, y, h float64) textRun { return glyphRun("x", x0, x1, y, h) }
	for _, tc := range []struct {
		name string
		rs   []textRun
		want [][]int
	}{
		{"rows that overlap a little", []textRun{x(105, 115, 65, sh), x(105, 115, 65+0.45*sh-limInside*sh/2, sh)}, [][]int{{2}, {1}}},
		{"a raised piece", []textRun{x(103, 109, 65, sh), x(110, 117, 65+barBaseline*sh/2, sh)}, [][]int{{1, 2}}},
		{"a piece on the left", []textRun{x(110, 117, 65, sh), x(103, 110-barGap*sh/2, 65, sh)}, [][]int{{1, 2}}},
		{"a piece far left", []textRun{x(105, 115, 65, sh), x(90, 105-2*barGap*sh, 65, sh)}, [][]int{{1}}},
		{"a line ending before it", []textRun{x(105, 115, 65, sh), x(70, 105-(scriptGap*ruleH+barNear*sh)/2, 65, ruleH)}, nil},
	} {
		if got := runsOf(append([]textRun{op}, tc.rs...)...).limitRows(0, 60, 70, true, ruleH); !slices.EqualFunc(got, tc.want, slices.Equal[[]int]) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	for gap, want := range map[float64]int{2 * limGap * sh: 1, -limInside * sh / 2: 2} {
		p := runsOf(op, x(105, 115, 38, sh), x(105, 115, 38-gap-0.45*sh, sh))
		if got := p.limitRows(0, 36, 44, false, ruleH); len(got) != want {
			t.Errorf("rows %v apart below: %v, want %d", gap, got, want)
		}
	}
}

// Only the scripts right behind an operator are its scripts.
func TestScriptsOfOperator(t *testing.T) {
	t.Parallel()
	p := barsOn([]string{"a∑_{i}x", "b∑_{j}"}, []float64{50, 30}, glyphRun("∑", 5, 15, 50, ruleH))
	p.runs[0].at = 1
	p.runs = append(p.runs, textRun{text: "a"}, textRun{text: "i", at: 6}, textRun{text: "x", at: 8}, textRun{text: "j", at: 6, line: 1})
	if got := p.scriptsOf(0); len(got) != 1 || !got[2] {
		t.Errorf("scripts %v, want run 2", got)
	}
}

// A big delimiter alone on its line joins the text whose baseline fits.
func TestJoinStrandedDelimiter(t *testing.T) {
	t.Parallel()
	lo, hi := 60-hangMax*ruleH, 60-homeMin*ruleH
	for y, want := range map[float64]bool{lo + 1: true, hi - 1: true, lo - 1: false, hi + 1: false} {
		p := runsOf(textRun{text: "(", x0: 100, x1: 105, y: 60, h: ruleH, hang: true}, glyphRun("x", 107, 112, y, ruleH))
		if got := p.joinStranded(); got != want {
			t.Errorf("text at %v: %v, lines %q", y, got, p.lines)
		}
	}
}

// supPage is linePage with a superscript open that starts at 110, on
// baseline 53 at size 7; the text shown so far ends at 120.
func supPage() *pageText {
	p := linePage()
	p.push(true, 110, 53, 7, -1)
	p.cur.WriteString("n")
	p.x = 120
	return p
}

// A script starts right after its base, or under the script before it;
// text on the baseline of an open script goes on in it.
func TestScriptPlaces(t *testing.T) {
	t.Parallel()
	const gap = scriptGap * ruleH
	for x, want := range map[float64]bool{110 + gap/2: true, 110 + 2*gap: false, 109.5: true, 108: false} {
		if got, _ := linePage().scripts(x, 53, 7); got != want {
			t.Errorf("a script at %v after text that ends at 110: %v", x, got)
		}
	}
	const back = hangGap * ruleH
	for x, want := range map[float64]bool{110 + back/2: true, 110 - back/2: true, 110 - 2*back: false} {
		p := supPage()
		got, _ := p.scripts(x, 48, 7)
		if got != want || got && p.levels[0].sibling != 1 {
			t.Errorf("a subscript at %v under a superscript from 110: %v, %+v", x, got, p.levels)
		}
	}
	for _, tc := range []struct {
		y, h float64
		in   bool
	}{{53 + scriptMin*7/2, 7, true}, {53 - scriptMin*7/2, 7, true}, {53, ruleH * (1 + scriptMin/2), true}, {53, ruleH * (1 + 2*scriptMin), false}} {
		if _, in := supPage().scripts(121, tc.y, tc.h); in != tc.in {
			t.Errorf("text at %v of size %v goes on in the script: %v", tc.y, tc.h, in)
		}
	}
}

// Text back on the line's baseline, or of the line's size, ends its
// scripts; small text between the two does not.
func TestLineTextEndsScripts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		y, h float64
		open int
	}{{50 + scriptMin*ruleH/2, 7, 0}, {50 + 2*scriptMin*ruleH, 7, 1}, {50 + 2*scriptMin*ruleH, ruleH, 0}} {
		p := supPage()
		if !p.placeLine(tc.y, tc.h) || len(p.levels) != tc.open {
			t.Errorf("text at %v of size %v: %d scripts open, want %d", tc.y, tc.h, len(p.levels), tc.open)
		}
	}
	// Small text gives a line that a big glyph began no baseline.
	p := linePage()
	p.hung = true
	if !p.placeLine(48, 0.7*ruleH) || !p.hung {
		t.Errorf("small text took the line: hung %v at %v", p.hung, p.y)
	}
}

// A glyph of an extension font stands in the script of its size, else on
// the line; one far smaller than the line does not belong to it.
func TestPlaceHangingGlyphInScript(t *testing.T) {
	t.Parallel()
	for h, open := range map[float64]int{7 * (1 + scriptMin/2): 1, ruleH: 0} {
		p := supPage()
		if !p.placeHang(55, h) || len(p.levels) != open || p.pendHang.level != open {
			t.Errorf("size %v: %d scripts open, want %d", h, len(p.levels), open)
		}
	}
	if p := linePage(); p.placeHang(52, scriptSize*ruleH/2) {
		t.Error("a tiny glyph joined the line")
	}
	if p := linePage(); !p.placeHang(52, 1.2*ruleH) || p.lineH != 1.2*ruleH {
		t.Errorf("a larger glyph: line height %v", p.lineH)
	}
	// Its two scripts: the lower one starts about where the upper does.
	for off, want := range map[float64]bool{hangGap * ruleH / 2: true, 2 * hangGap * ruleH: false} {
		p := supPage()
		p.hangBase = &hangGlyph{x1: 110, top: 60, bot: 40, h: ruleH}
		if got := p.hangScript(110+off, 42, 7); got != want {
			t.Errorf("the lower script %v off: %v", off, got)
		}
	}
	p := linePage()
	p.hangBase = &hangGlyph{x1: 110, top: 60, bot: 40, h: ruleH}
	if !p.hangScript(110, 42, 7) || p.levels[0].sibling != -1 {
		t.Errorf("a lone subscript: %+v", p.levels)
	}
}

// Runs stand where their text does once a script is closed: spaces in
// the braces go, and a long note is no script.
func TestRunsAfterAClosedScript(t *testing.T) {
	t.Parallel()
	note := "and " + strings.Repeat("x", maxScriptRunes)
	for shown, want := range map[string]string{"n": "f^{n}", "  n": "f^{n}", note: "f " + note} {
		p := linePage()
		p.push(true, 110, 53, 7, -1)
		p.cur.WriteString(shown)
		text := strings.TrimSpace(shown)
		p.runs = []textRun{{text: "f"}, {text: text, at: strings.Index(p.cur.String(), text)}}
		p.closeTo(0)
		if s := p.cur.String(); s != want || !strings.HasPrefix(s[p.runs[1].at:], text) || p.runs[0].at != 0 {
			t.Errorf("%q: %q with runs %+v", shown, s, p.runs)
		}
	}
}
