// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"slices"
	"strings"
	"testing"
)

// The exact ends of the outline's rules: headings on one line, an entry
// that is just as long as it may be, a budget that is just used up.

// unitDoc is a document of the unit with one line per text, each on the
// unit named beside it.
func unitDoc(kind, unit string, texts ...any) *Doc {
	d := &Doc{Kind: kind, Unit: unit}
	for i := 0; i+1 < len(texts); i += 2 {
		u, _ := texts[i].(int)
		s, _ := texts[i+1].(string)
		d.lines = append(d.lines, line{text: s, unit: u})
		for len(d.units) < u {
			d.units = append(d.units, unitStat{})
		}
	}
	return d
}

func TestHeadingsOfOneLine(t *testing.T) {
	t.Parallel()
	d := unitDoc(KindPDF, UnitPage, 1, "text of the page")
	d.marks = []mark{{"Eins", 1, 1}, {"Zwei", 2, 1}, {"Drei", 1, 1}}
	if got := sectionTitles(outline(d)); got != "1:Eins | 1:Drei | 2:Zwei" {
		t.Errorf("bookmarks of one line: %s", got)
	}
	// Each of them holds the text up to the next line with a heading.
	d = unitDoc(KindPDF, UnitPage, 1, "one", 1, "two", 1, "three")
	d.secs = sections(d, []heading{{0, 1, "a"}, {0, 1, "b"}, {2, 1, "c"}})
	if d.secs[0].end != 2 || d.secs[1].end != 2 {
		t.Errorf("two headings on one line end at %d and %d, want 2", d.secs[0].end, d.secs[1].end)
	}
	if s := d.innermost(1); s == nil || s.Title != "b" {
		t.Errorf("a line under both is in %+v, want the last", s)
	}
}

// Headings found out of order: what lies between them goes under the one
// before it in the text.
func TestLevelsUnderUnsortedHeadings(t *testing.T) {
	t.Parallel()
	d := unitDoc(KindPDF, UnitPage, 1, "a", 2, "b", 3, "c", 4, "d", 5, "e")
	d.landscape = len(d.units) // so that each page is named by its text
	hs := []heading{{2, 2, "C"}, {0, 1, "A"}}
	levels := map[int]int{}
	for _, h := range withPages(d, hs) {
		levels[h.line] = h.level
	}
	if want := []int{1, 2, 2, 3, 3}; !slices.Equal([]int{levels[0], levels[1], levels[2], levels[3], levels[4]}, want) {
		t.Errorf("pages: levels %v, want %v", levels, want)
	}
	got := mergeExercises(hs, []heading{{3, 1, "Aufgabe 1"}})
	if len(got) != 3 || got[2].level != 3 {
		t.Errorf("exercises: %+v", got)
	}
}

func TestSplitOfLargeSectionsAtTheLimit(t *testing.T) {
	t.Parallel()
	half := strings.Repeat("a", maxRunRunes/2-1)
	at := func(d *Doc, hs ...heading) (lines []int) {
		for _, h := range splitLarge(d, hs) {
			lines = append(lines, h.line)
		}
		return lines
	}
	d := unitDoc(KindPDF, UnitPage, 1, half, 2, half, 3, half)
	if got := at(d, heading{0, 1, "a"}); !slices.Equal(got, []int{0, 2}) {
		t.Errorf("two pages that just fit one entry: split at %v", got)
	}
	// The second page goes on under the next heading.
	d = unitDoc(KindPDF, UnitPage, 1, half, 2, half, 2, half)
	if got := at(d, heading{0, 1, "a"}, heading{2, 1, "b"}); !slices.Equal(got, []int{0, 2}) {
		t.Errorf("a section that just fits: split at %v", got)
	}
	// Slides of one title are one entry until it is full.
	d = unitDoc(KindPptx, UnitSlide, 1, strings.Repeat("a", maxRunRunes-1), 2, "b", 3, "c")
	for i := range d.units {
		d.units[i].title = "T"
	}
	if got := unitHeadings(d); len(got) != 2 || got[1].line != 1 {
		t.Errorf("slides of one title: %+v", got)
	}
}

func TestExerciseLineLengths(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]int{160: 2, 161: 1} {
		sub := "a) " + strings.Repeat("x", n-3)
		if got := exerciseHeadings([]line{{text: "Aufgabe 1"}, {text: sub}}); len(got) != want {
			t.Errorf("a subtask line of %d letters: %+v", n, got)
		}
	}
	w := func(n int) string { return strings.Repeat("w", n) }
	for in, want := range map[string]string{
		"Aufgabe 1:" + w(45):               "Aufgabe 1:" + w(45),
		"Aufgabe 1: " + w(30) + " more":    "Aufgabe 1: " + w(30),
		"Aufgabe 1: " + w(31) + " more":    "Aufgabe 1:",
		"Aufgabe 1: " + w(20) + " " + w(9): "Aufgabe 1: " + w(20) + " " + w(9),
	} {
		if got := exerciseTitle(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The printed page numbers are off by what most headings say, in
// whatever order the votes are counted; two headings are enough.
func TestContentsOffset(t *testing.T) {
	t.Parallel()
	toc := []any{1, "1 Alpha ........ 1", 1, "2 Beta ........ 2", 1, "3 Gamma ........ 3", 1, "4 Delta ........ 4", 1, "5 Epsilon ........ 5", 1, "6 Zeta ........ 6"}
	// Alpha to Gamma stand five pages later, Delta and Epsilon one.
	d := unitDoc(KindPDF, UnitPage, append(toc, 5, "4 Delta", 6, "5 Epsilon", 6, "1 Alpha", 7, "2 Beta", 7, "6 Zeta", 8, "3 Gamma", 11, "6 Zeta")...)
	all := []heading{{8, 1, "1 Alpha"}, {9, 1, "2 Beta"}, {11, 1, "3 Gamma"}, {6, 1, "4 Delta"}, {7, 1, "5 Epsilon"}}
	for range 40 {
		got := contentsHeadings(d, slices.Clone(all))
		if len(got) != 6 || !slices.Contains(got, heading{12, 1, "6 Zeta"}) {
			t.Fatalf("%+v, want Zeta on page 11", got)
		}
	}
	if got := contentsHeadings(d, slices.Clone(all[:2])); len(got) != 4 {
		t.Errorf("beside two headings: %+v", got)
	}
}

// chapterCands are first-level numbered lines with the given numbers.
func chapterCands(ns ...int) (cs []numCand) {
	for i, n := range ns {
		cs = append(cs, numCand{heading: heading{line: i, level: 1}, n: n, unit: 1, strong: true})
	}
	return cs
}

func TestNumbersThatMostlyRise(t *testing.T) {
	t.Parallel()
	text := &Doc{Unit: UnitLine}
	for _, tc := range []struct {
		name string
		ns   []int
		want bool
	}{
		{"8 of 10 steps rise", []int{5, 6, 7, 8, 9, 10, 11, 3, 4, 1, 2}, true},
		{"7 of 10", []int{5, 6, 7, 8, 9, 10, 3, 4, 1, 2, 0}, false},
		{"7 of 10, and one chapter twice", []int{5, 6, 7, 8, 9, 9, 10, 3, 4, 1, 2}, false},
	} {
		if got := strongHeadings(text, chapterCands(tc.ns...)); (got != nil) != tc.want {
			t.Errorf("%s: %d headings", tc.name, len(got))
		}
	}
	for n, ns := range map[int][]int{7: {5, 6, 7, 8, 9, 10, 3, 4, 1, 2, 0}, 6: {5, 6, 7, 8, 9, 3, 4, 1, 2, 0, -1}} {
		if got := plainNumbered(text, chapterCands(ns...)); (len(got) > 0) != (n == 7) {
			t.Errorf("plain numbers, %d of 10 steps rise: %d headings", n, len(got))
		}
	}
	ns := make([]int, maxStrongPerUnit+1)
	for i := range ns {
		ns[i] = i + 1
	}
	page := &Doc{Unit: UnitPage}
	if got := strongHeadings(page, chapterCands(ns[:maxStrongPerUnit]...)); len(got) != maxStrongPerUnit {
		t.Errorf("%d headings on one page: %d kept", maxStrongPerUnit, len(got))
	}
	if got := strongHeadings(page, chapterCands(ns...)); got != nil {
		t.Errorf("%d headings on one page: %d kept", len(ns), len(got))
	}
}

func TestBlockWithoutText(t *testing.T) {
	t.Parallel()
	if got := blockHeadings([]line{{}, {text: " "}}); len(got) != 1 || got[0].title != "" {
		t.Errorf("%+v", got)
	}
}

func TestSectionEnds(t *testing.T) {
	t.Parallel()
	// 40 characters before the first heading are an entry of their own.
	for n, want := range map[int]string{39: "1:" + startTitle + " | 1:a", 38: "1:a"} {
		d := unitDoc(KindText, UnitLine, 1, strings.Repeat("x", n), 2, "a")
		if got := sectionTitles(sections(d, []heading{{1, 1, "a"}})); got != want {
			t.Errorf("%d letters before the first heading: %s", n, got)
		}
	}
	for chars, want := range map[int]bool{imageText - 1: true, imageText: false} {
		d := unitDoc(KindPDF, UnitPage, 1, "a")
		d.units[0] = unitStat{images: 1, chars: chars}
		if got := d.section("a", 1, 0, 1).ImageHeavy; got != want {
			t.Errorf("a picture beside %d letters: image-heavy %v", chars, got)
		}
	}
	x, y := strings.Repeat("x", 60), strings.Repeat("y", 59)
	if got := preview([]line{{text: "T"}, {text: x}, {text: y}, {text: "more"}}, "T"); got != x+" "+y {
		t.Errorf("a preview of 120 letters: %q", got)
	}
	for n, want := range map[int]int{20: -1, 21: 22} {
		if got := sentenceEnd(strings.Repeat("a", n) + ". b"); got != want {
			t.Errorf("a first sentence of %d letters ends at %d, want %d", n, got, want)
		}
	}
}

// A cut outline shows the entries of a part that is over maxEntryTokens:
// those that start on its first line too, none of the next part's.
func TestPartsOfACutOutline(t *testing.T) {
	t.Parallel()
	most := 0
	for EstimateTokens(most+1) <= maxEntryTokens {
		most++
	}
	for runes, want := range map[int]string{most: "1:A | 1:C", most + 1: "1:A | 2:B | 1:C"} {
		d := unitDoc(KindText, UnitLine, 1, strings.Repeat("a", runes-3), 2, "b", 3, "c", 4, "d")
		all := []Section{{Index: 1, Title: "A", Level: 1, start: 0, end: 2}, {Index: 2, Title: "B", Level: 2, start: 0, end: 2},
			{Index: 3, Title: "C", Level: 1, start: 2, end: 4}, {Index: 4, Title: "D", Level: 2, start: 2, end: 4}}
		if got := sectionTitles(d.withParts(all, []Section{all[0], all[2]}, 10)); got != want {
			t.Errorf("a part of %d letters: %s, want %s", runes, got, want)
		}
	}
}

func TestSearchPlaces(t *testing.T) {
	t.Parallel()
	d := unitDoc(KindText, UnitLine, 1, "üüüüüx", 2, "alpha beta")
	// The place is one of the plain form, which is shorter.
	if got := newFinder(d, "uex").index(0, "uex", false); got != len("uuuuux") {
		t.Errorf("a match in the transliterated line at %d", got)
	}
	if got := newFinder(d, "alpha beta").words(1, 1); got != 0 {
		t.Errorf("the first word at %d, want 0", got)
	}
	long := strings.Repeat("a", 200) + "Z"
	if got := snippet(long, len(long), long); !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "aZ") {
		t.Errorf("a match at the end of a long line: %q", got)
	}
}

func TestReadBudgetJustEnough(t *testing.T) {
	t.Parallel()
	d := unitDoc(KindPDF, UnitPage, 1, "abc", 1, "de", 2, "f")
	whole := len("[page 1]\nabc\nde\n")
	for budget, want := range map[int]string{whole: "L2-3", whole - 1: "L1-3"} {
		if c, err := d.Read(Selection{}, budget); err != nil || c.Continue != want {
			t.Errorf("%d letters: %+v, %v, want to go on at %s", budget, c, err, want)
		}
	}
	s := &Doc{Kind: KindXlsx, Unit: UnitSheet, sheets: []grid{{rows: []int{1, 2}, cells: [][]string{{"a"}, {"b"}}, cols: 1}}}
	for budget, more := range map[int]bool{11: false, 10: true} {
		if c, err := s.Cells(1, "A:A", budget); err != nil || (c.Continue != "") != more {
			t.Errorf("cells in %d letters: %+v, %v", budget, c, err)
		}
	}
	if _, _, _, _, ok := parseRange("0:2"); ok {
		t.Error("a range from row 0")
	}
}

// Pages shown step by step: the first page names the last one that shows
// its text, and that one, though the file's last, names the first.
func TestOverlayPagesAtTheEnds(t *testing.T) {
	t.Parallel()
	d := unitDoc(KindPDF, UnitPage, 2, "text")
	d.units[0].overlay, d.units[1].overlayFrom = 2, 1
	if c, err := d.Read(Selection{From: 1, To: 1}, 0); err != nil || c.Text != "[pages 1-2]\ntext\n" {
		t.Errorf("%+v, %v", c, err)
	}
}
