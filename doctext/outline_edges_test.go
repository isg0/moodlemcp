// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"slices"
	"strings"
	"testing"
)

// pagesDoc is a PDF of the given pages, one string per line; a line that
// starts with "*" stands out.
func pagesDoc(pages ...[]string) *Doc {
	d := &Doc{Kind: KindPDF, Unit: UnitPage, units: make([]unitStat, len(pages))}
	for i, p := range pages {
		for _, l := range p {
			text, emph := strings.CutPrefix(l, "*")
			d.lines = append(d.lines, line{unit: i + 1, text: text, emph: emph})
		}
	}
	return d
}

// A heading only the table of contents names goes on the line that holds
// its title, on the page the other headings tell: here the printed page
// numbers are one page behind for two of them and two for the other two,
// and the smaller shift counts. (The votes are in a map.)
func TestContentsHeadingsPlace(t *testing.T) {
	t.Parallel()
	d := pagesDoc(
		[]string{"1 Sets 1", "2 Maps 2", "3 Trees 2", "4 Paths 3", "5 Flows 5", "A.1 Tables 6"},
		[]string{"1 Sets"},
		[]string{"2 Maps"},
		[]string{"3 Trees"},
		[]string{"4 Paths"},
		[]string{"Some text", "Flows", "More text"},
		[]string{"5 Flows", "Some text", "A.1 Tables"},
	)
	known := []heading{{6, 1, "1 Sets"}, {7, 1, "2 Maps"}, {8, 1, "3 Trees"}, {9, 1, "4 Paths"}}
	want := append(slices.Clone(known), heading{11, 1, "5 Flows"}, heading{15, 2, "A.1 Tables"})
	for range 20 {
		if got := contentsHeadings(d, slices.Clone(known)); !slices.Equal(got, want) {
			t.Fatalf("headings %v, want %v", got, want)
		}
	}
	if got := contentsHeadings(d, slices.Clone(known[1:3])); len(got) != 2 {
		t.Errorf("two headings that disagree about the shift: %v", got)
	}
}

// An appendix without emphasis is found where it opens its page, and its
// title among the next three lines.
func TestAppendixHeadingsPlace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		page []string
		want []heading
	}{
		{"opens the page", []string{"Appendix A Tables", "text"}, []heading{{1, 1, "Appendix A Tables"}}},
		{"inside the page", []string{"text", "Appendix A Tables"}, nil},
		{"title on the third line", []string{"Appendix A", "one line", "two lines", "*Glossary"}, []heading{{1, 1, "A Glossary"}}},
		{"title too far below", []string{"Appendix A", "one line", "two lines", "three lines", "*Glossary"}, []heading{{1, 1, "Appendix A"}}},
		{"last line of the file", []string{"Appendix A"}, []heading{{1, 1, "Appendix A"}}},
	} {
		if got := appendixHeadings(pagesDoc([]string{"First page"}, tc.page), nil, 0); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A page is titled by its largest line, on the first and the last page
// too, and is a table of contents when at least half its lines are
// entries. A slide is titled by its first line that is no footer.
func TestTitlesOfPagesAndSlides(t *testing.T) {
	t.Parallel()
	d := pagesDoc([]string{"and so on,"}, []string{"x"}, []string{"and so on,"})
	d.units[0].head, d.units[2].head = "First", "Last"
	for i, want := range []string{"First", pagesTitle, "Last"} {
		if got := d.pageTitle(i); got != want {
			t.Errorf("page %d: %q, want %q", i+1, got, want)
		}
	}
	entries := []string{"sets 1", "maps 2", "trees 3", "a", "b", "c"}
	if got := pagesDoc(entries).pageTitle(0); got != contentsTitle {
		t.Errorf("half entries: %q", got)
	}
	if got := pagesDoc(append(entries, "d")).pageTitle(0); got != pagesTitle {
		t.Errorf("fewer than half: %q", got)
	}
	s := pagesDoc([]string{"Course 2026", "Graphs"}, []string{"Course 2026"}, []string{"Trees"})
	s.Kind, s.Unit = KindPptx, UnitSlide
	s.running = map[string]bool{edgeKey("Course 2026", false): true}
	for i, want := range map[int]string{0: "Graphs", 2: "Course 2026", 3: "Trees"} {
		if got := s.unitTitle(i); got != want {
			t.Errorf("slide of line %d: %q, want %q", i, got, want)
		}
	}
}

// A long part without headings is cut before the page that would take it
// over maxRunRunes, line ends counted, a level below its heading.
func TestSplitLargeCountsLineEnds(t *testing.T) {
	t.Parallel()
	page := func(lines int) []string { return slices.Repeat([]string{"nine char"}, lines) }
	hs := []heading{{0, 1, "Part"}}
	for next, want := range map[int]int{600: 1, 601: 2} {
		d := pagesDoc(page(1000), page(next))
		got := splitLarge(d, slices.Clone(hs))
		if len(got) != want {
			t.Errorf("%d lines after 1000: %d entries, want %d", next, len(got), want)
		}
		if len(got) == 2 && (got[1].line != 1000 || got[1].level != 2) {
			t.Errorf("cut at %+v", got[1])
		}
	}
}

// The longest lines that still have the shape of a heading.
func TestHeadingShapeLimits(t *testing.T) {
	t.Parallel()
	d := pagesDoc()
	for in, want := range map[string]bool{
		strings.Repeat("ü", 80): true, strings.Repeat("ü", 81): false,
		strings.Repeat("a ", 11) + "a": true, strings.Repeat("a ", 12) + "a": false, "Sets:": false,
	} {
		if got := headingShape(d, in); got != want {
			t.Errorf("shape of %q: %v", in, got)
		}
	}
	for n, want := range map[int]bool{flatTitle: true, flatTitle + 1: false} {
		if got := d.headingLike(strings.Repeat("Ü", n)); got != want {
			t.Errorf("a title of %d letters: %v", n, got)
		}
	}
}
