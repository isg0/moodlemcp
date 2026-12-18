// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// bookmark is a level-1 PDF bookmark to a page (1-based).
type bookmark struct {
	title string
	page  int
}

// markedPDF is a PDF of the pages (content streams) with level-1
// bookmarks in the given order.
func markedPDF(t *testing.T, pages []string, marks ...bookmark) []byte {
	t.Helper()
	p := &pdfB{}
	buildPDF(t, p, helv, false, pages...)
	o := p.add("")
	first := len(p.objs) + 1
	for i, m := range marks {
		next := ""
		if i+1 < len(marks) {
			next = fmt.Sprintf("/Next %d 0 R", first+i+1)
		}
		p.add(fmt.Sprintf("<< /Title (%s) /Dest [%d /Fit] %s >>", m.title, m.page-1, next))
	}
	p.set(o, fmt.Sprintf("<< /First %d 0 R >>", first))
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages 2 0 R /Outlines %d 0 R >>", o))
	return p.bytes(1)
}

// words is n distinct words, a line of text that repeats nowhere.
func words(tag string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%s%d ", tag, i)
	}
	return strings.TrimSpace(b.String())
}

// Sections are numbered from 1 in order; Read of section k starts with
// its title, the first and the last section included; a Find hit names
// the section that holds it.
func TestSectionsIndexReadAndFind(t *testing.T) {
	t.Parallel()
	md := "# Alpha\nalpha text one\n# Beta\nbeta text and a needle\n# Gamma\ngamma text\n# Delta\ndelta text\n"
	d := get(t, []byte(md), "a.md")
	secs, cut := d.Outline(0)
	if len(secs) != 4 || cut {
		t.Fatalf("outline %q", outlineOf(d))
	}
	for k, s := range secs {
		if s.Index != k+1 {
			t.Errorf("section %d has index %d", k+1, s.Index)
		}
		c, err := d.Read(Selection{Section: s.Index}, 0)
		if err != nil || !strings.HasPrefix(c.Text, s.Title+"\n") || c.Continue != "" {
			t.Errorf("read section %d: %q %v", s.Index, c.Text, err)
		}
	}
	for _, bad := range []int{-1, 5} {
		if _, err := d.Read(Selection{Section: bad}, 0); !errors.Is(err, ErrNoSection) {
			t.Errorf("section %d: %v", bad, err)
		}
	}
	hits, total := d.Find("needle", 0)
	if total != 1 || hits[0].Section != 2 || hits[0].Title != "Beta" || hits[0].Unit != 4 {
		t.Errorf("hits %+v", hits)
	}
	// A whole read has no cursor; a cursor of an empty range is refused.
	if c, err := d.Read(Selection{}, 0); err != nil || c.Continue != "" {
		t.Errorf("whole read %+v %v", c, err)
	}
	for _, cur := range []string{"L5-5", "L6-5"} {
		if _, err := d.Read(Selection{Cursor: cur}, 0); !errors.Is(err, ErrCursor) {
			t.Errorf("cursor %s: %v", cur, err)
		}
	}
	if c, err := d.Read(Selection{Cursor: "L0-1"}, 0); err != nil || c.Text != "Alpha\n" {
		t.Errorf("cursor L0-1: %q %v", c.Text, err)
	}
}

// Find returns at most limit hits but counts them all; a query of two
// words that is not a phrase finds the lines that hold both.
func TestFindLimitAndWords(t *testing.T) {
	t.Parallel()
	d := get(t, []byte("one apple here\ntwo apple there\nthree apple everywhere\npear and plum\n"), "a.txt")
	if hits, total := d.Find("apple", 2); len(hits) != 2 || total != 3 {
		t.Errorf("limit: %d hits, %d total", len(hits), total)
	}
	if hits, total := d.Find("plum pear", 0); total != 1 || hits[0].Unit != 4 {
		t.Errorf("words: %+v %d", hits, total)
	}
	// One long line: the snippet shows the earliest of the words.
	long := words("w", 60) + " alpha " + words("x", 60) + " omega " + words("y", 10)
	d = get(t, []byte(long+"\n"), "long.txt")
	hits, _ := d.Find("omega alpha", 0)
	if len(hits) != 1 || !strings.Contains(hits[0].Snippet, "alpha") {
		t.Errorf("all words: %+v", hits)
	}
}

// A snippet of a long line is a window of 160 runes around the match,
// with an ellipsis on each side that was cut.
func TestSnippetWindow(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a", 200) + "MATCH" + strings.Repeat("b", 200)
	folded := strings.ToLower(text)
	for _, tc := range []struct {
		at         int
		pre, post  bool
		mustInside string
	}{
		{0, false, true, "aaa"},
		{200, true, true, "MATCH"},
		{400, true, false, "bbb"},
	} {
		s := snippet(text, tc.at, folded)
		if strings.HasPrefix(s, "…") != tc.pre || strings.HasSuffix(s, "…") != tc.post || !strings.Contains(s, tc.mustInside) {
			t.Errorf("at %d: %q", tc.at, s)
		}
		if n := utf8.RuneCountInString(strings.Trim(s, "…")); n != 160 {
			t.Errorf("at %d: %d runes", tc.at, n)
		}
	}
	if s := snippet(text, 200, folded); !strings.HasPrefix(strings.TrimPrefix(s, "…"), strings.Repeat("a", 60)+"MATCH") {
		t.Errorf("window starts 60 runes before the match: %q", s)
	}
}

// Read within maxRunes: the text (markers included) stays within the cap
// and holds every line that fits; a first line longer than the cap is
// returned whole, so a cursor always moves on.
func TestReadRuneCap(t *testing.T) {
	t.Parallel()
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("line number %02d of the text", i))
	}
	d := get(t, []byte(strings.Join(lines, "\n")+"\n"), "a.txt")
	per := utf8.RuneCountInString(lines[0]) + 1
	c, err := d.Read(Selection{}, 100)
	if err != nil || utf8.RuneCountInString(c.Text) > 100 || strings.Count(c.Text, "\n") != 100/per || c.Continue == "" {
		t.Errorf("cap 100: %q %+v %v", c.Text, c, err)
	}
	if c.Tokens != EstimateTokens(utf8.RuneCountInString(c.Text)) {
		t.Errorf("tokens %d for %d runes", c.Tokens, utf8.RuneCountInString(c.Text))
	}
	// Exactly three lines fit.
	if c, _ := d.Read(Selection{}, 3*per); strings.Count(c.Text, "\n") != 3 {
		t.Errorf("exact fit: %q", c.Text)
	}
	if c, _ := d.Read(Selection{}, 5); c.Text != lines[0]+"\n" || c.Continue != "L1-40" {
		t.Errorf("long first line: %+v", c)
	}
	// Pages: the markers count too.
	pdf := extract(t, buildPDF(t, nil, helv, false, textOps("Page one text"), textOps("Page two text"), textOps("Page three text")))
	whole := readAll(t, pdf)
	if whole != "[page 1]\nPage one text\n\n[page 2]\nPage two text\n\n[page 3]\nPage three text\n" {
		t.Errorf("pdf text %q", whole)
	}
	c, _ = pdf.Read(Selection{}, 50)
	if utf8.RuneCountInString(c.Text) > 50 || c.Text != "[page 1]\nPage one text\n\n[page 2]\nPage two text\n" {
		t.Errorf("pdf cap: %q", c.Text)
	}
}

// Outline(limit): exactly limit entries are all returned; more keep the
// upper levels.
func TestOutlineLimitExact(t *testing.T) {
	t.Parallel()
	var md strings.Builder
	for i := 1; i <= 3; i++ {
		fmt.Fprintf(&md, "# Chapter %d\ntext\n## Part %d.1\ntext\n", i, i)
	}
	d := get(t, []byte(md.String()), "a.md")
	if secs, cut := d.Outline(6); len(secs) != 6 || cut {
		t.Errorf("limit 6: %d %v", len(secs), cut)
	}
	if secs, cut := d.Outline(3); len(secs) != 3 || !cut || secs[2].Title != "Chapter 3" {
		t.Errorf("limit 3: %+v %v", secs, cut)
	}
	if secs, cut := d.Outline(5); len(secs) != 3 || !cut {
		t.Errorf("limit 5: %d %v", len(secs), cut)
	}
}

// Headings: an exercise appended after later explicit headings is sorted
// in place; two numbered headings make an outline; a long heading is
// clipped to 120 runes; an exercise name is cut near 40 characters.
func TestHeadingRules(t *testing.T) {
	t.Parallel()
	d := get(t, []byte("# Blatt\nAufgabe 1\nText eins.\n# Anhang\nText zwei.\n"), "a.md")
	if got := outlineOf(d); got != "1:Blatt@1-3 | 2:Aufgabe 1@2-3 | 1:Anhang@4-5" {
		t.Errorf("merged %q", got)
	}
	d = get(t, []byte("1 Intro\nSome words here.\n2 Results\nMore words here.\n"), "a.txt")
	if got := outlineOf(d); got != "1:1 Intro@1-2 | 1:2 Results@3-4" {
		t.Errorf("numbered %q", got)
	}
	long := strings.Repeat("Überschrift ", 20)
	d = get(t, []byte("# "+long+"\ntext\n"), "a.md")
	secs, _ := d.Outline(0)
	if n := utf8.RuneCountInString(secs[0].Title); n != 120 || !strings.HasSuffix(secs[0].Title, "…") {
		t.Errorf("clipped title %d %q", n, secs[0].Title)
	}
	for in, want := range map[string]string{
		"Aufgabe 2: Matrizen und Vektoren im dreidimensionalen Raum der Ebene": "Aufgabe 2: Matrizen und Vektoren im",
		"Aufgabe 3: Kurz": "Aufgabe 3: Kurz",
	} {
		if got := exerciseTitle(in); got != want {
			t.Errorf("exerciseTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if clip("abc", 3) != "abc" || clip("abcd", 3) != "ab…" {
		t.Errorf("clip %q %q", clip("abc", 3), clip("abcd", 3))
	}
}

// A text without headings is cut into blocks of 200 lines, each named by
// its first line with text.
func TestBlockHeadings(t *testing.T) {
	t.Parallel()
	var lines []string
	for i := range 400 {
		lines = append(lines, fmt.Sprintf("plain line %d without a heading", i))
	}
	d := get(t, []byte(strings.Join(lines[:200], "\n")), "a.txt")
	if got := outlineOf(d); got != "1:plain line 0 without a heading@1-200" {
		t.Errorf("200 lines: %q", got)
	}
	lines[200] = ""
	d = get(t, []byte(strings.Join(lines, "\n")), "b.txt")
	if got := outlineOf(d); got != "1:plain line 0 without a heading@1-200 | 1:plain line 201 without a heading@201-400" {
		t.Errorf("400 lines: %q", got)
	}
}

// The preview is the first sentence after the title, lines joined by a
// space; a dot inside a number or at the start does not end it.
func TestSectionPreview(t *testing.T) {
	t.Parallel()
	for md, want := range map[string]string{
		"# Intro\nThe first line of text\nand the second line. Then more.\n":                 "The first line of text and the second line.",
		"# Pi\nThe value is about 3.14 for our use. Next sentence.\n":                        "The value is about 3.14 for our use.",
		"# T\n. a leading dot and then quite some more words. End.\n":                        ". a leading dot and then quite some more words.",
		"# Why\nIs this the very first question? Yes it is.\n":                               "Is this the very first question?",
		"# Short\nHi. This is short.\n":                                                      "Hi. This is short.",
		"# 2.1 Intro\n":                                                                      "",
		"# Long\n" + strings.Repeat("word ", 30) + "\n" + strings.Repeat("more ", 30) + "\n": strings.TrimSpace(strings.Repeat("word ", 24)) + "…",
	} {
		d := get(t, []byte(md), "a.md")
		secs, _ := d.Outline(0)
		if len(secs) == 0 || secs[0].Preview != want {
			t.Errorf("%q: preview %q, want %q", md, secs[0].Preview, want)
		}
	}
}

// Bookmarks: one to an empty first page lands on the next page with
// text; one whose title is a later line of its page starts there; two on
// one page whose titles are not in the text are both kept.
func TestBookmarkPlacement(t *testing.T) {
	t.Parallel()
	d := extract(t, markedPDF(t, []string{"", textOps("Second page")}, bookmark{"Cover", 1}))
	if got := outlineOf(d); got != "1:Cover@2-2" {
		t.Errorf("empty first page: %q", got)
	}
	d = extract(t, markedPDF(t, []string{textOps("Running head", "Some lead text", "Die Mengen", "Mengen sind Sammlungen.")},
		bookmark{"Die Mengen und Relationen", 1}))
	secs, _ := d.Outline(0)
	var mark *Section
	for i := range secs {
		if secs[i].Title == "Die Mengen und Relationen" {
			mark = &secs[i]
		}
	}
	if mark == nil {
		t.Fatalf("outline %q", outlineOf(d))
	}
	if c, _ := d.Read(Selection{Section: mark.Index}, 0); !strings.HasPrefix(c.Text, "[page 1]\nDie Mengen\n") {
		t.Errorf("wrapped title: %q", c.Text)
	}
	if mark.Preview != "Die Mengen Mengen sind Sammlungen." {
		t.Errorf("preview %q", mark.Preview)
	}
	// A 3-byte line that is a prefix of the title does not match.
	d = extract(t, markedPDF(t, []string{textOps("Lead text here", "Die", "Die Mengen und mehr", "Body.")}, bookmark{"Die Mengen und mehr", 1}))
	if c, _ := d.Read(Selection{Section: 1}, 0); !strings.HasPrefix(c.Text, "[page 1]\nDie Mengen und mehr\n") {
		t.Errorf("3-byte prefix: %q (%s)", c.Text, outlineOf(d))
	}
	d = extract(t, markedPDF(t, []string{textOps("Plain text of the page"), textOps("Page two")}, bookmark{"First mark", 1}, bookmark{"Second mark", 1}))
	if got := outlineOf(d); !strings.Contains(got, "First mark") || !strings.Contains(got, "Second mark") {
		t.Errorf("two marks on one page: %q", got)
	}
}

// Sparse bookmarks (fewer than one per two pages) get the pages under
// them as entries one level down.
func TestSparseBookmarksListPages(t *testing.T) {
	t.Parallel()
	var pages []string
	for i := 1; i <= 6; i++ {
		pages = append(pages, textOps(fmt.Sprintf("Slide %d title", i), words(fmt.Sprintf("p%d", i), 5)))
	}
	d := extract(t, markedPDF(t, pages, bookmark{"Part A", 1}))
	want := "1:Part A@1-6 | 2:Slide 2 title@2-2 | 2:Slide 3 title@3-3 | 2:Slide 4 title@4-4 | 2:Slide 5 title@5-5 | 2:Slide 6 title@6-6"
	if got := outlineOf(d); got != want {
		t.Errorf("one mark, 6 pages:\n%s\nwant\n%s", got, want)
	}
	d = extract(t, markedPDF(t, pages[:4], bookmark{"Part A", 1}, bookmark{"Part B", 3}))
	want = "1:Part A@1-2 | 2:Slide 2 title@2-2 | 1:Part B@3-4 | 2:Slide 4 title@4-4"
	if got := outlineOf(d); got != want {
		t.Errorf("two marks, 4 pages:\n%s\nwant\n%s", got, want)
	}
	// Dense bookmarks (one per page) list no pages of their own.
	d = extract(t, markedPDF(t, pages[:3], bookmark{"A", 1}, bookmark{"B", 2}))
	if got := outlineOf(d); got != "1:A@1-1 | 1:B@2-3" {
		t.Errorf("dense: %q", got)
	}
}

// Section.ImageHeavy: a section is image heavy when one of its own pages
// shows images with little text, the first and last page included.
func TestSectionImageHeavy(t *testing.T) {
	t.Parallel()
	long := words("t", 80)
	pages := []string{
		"/Im1 Do " + textOps("Figure one"),
		textOps("Text page two", long),
		textOps("Text page three", long),
		"/Im1 Do " + textOps("Figure four"),
	}
	d := extract(t, markedPDF(t, pages, bookmark{"A", 1}, bookmark{"B", 2}, bookmark{"C", 4}))
	secs, _ := d.Outline(0)
	got := map[string]bool{}
	for _, s := range secs {
		got[s.Title] = s.ImageHeavy
	}
	if fmt.Sprint(got) != "map[A:true B:false C:true]" {
		t.Errorf("image heavy %v (%s)", got, outlineOf(d))
	}
	// One section over all pages.
	d = extract(t, markedPDF(t, pages[1:], bookmark{"All", 1}))
	secs, _ = d.Outline(0)
	if !secs[0].ImageHeavy {
		t.Errorf("last page not counted: %+v", secs)
	}
}

// Consecutive entries with the same title and level are one entry over
// the pages of all of them; the same title after another entry stays its
// own entry.
func TestOutlineMergesRepeatedEntries(t *testing.T) {
	t.Parallel()
	page := func(s string) string { return "BT /F1 12 Tf 72 700 Td (" + s + ") Tj ET\n" }
	pages := []string{page("Contents one"), page("Contents two"), page("Contents three"), page("Intro text"), page("More text"),
		page("Contents again")}
	d := extract(t, markedPDF(t, pages, bookmark{"Contents", 1}, bookmark{"Contents", 2}, bookmark{"contents ", 3},
		bookmark{"Introduction", 4}, bookmark{"Introduction", 5}, bookmark{"Contents", 6}))
	secs, _ := d.Outline(0)
	type entry struct {
		title    string
		from, to int
	}
	var got []entry
	for _, s := range secs {
		got = append(got, entry{s.Title, s.From, s.To})
	}
	want := []entry{{"Contents", 1, 3}, {"Introduction", 4, 5}, {"Contents", 6, 6}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("outline %v, want %v", got, want)
	}
	if repeated(heading{level: 2, title: "A"}, heading{level: 1, title: "A"}) ||
		repeated(heading{level: 1, title: pagesTitle}, heading{level: 1, title: pagesTitle}) ||
		!repeated(heading{level: 1, title: "A"}, heading{level: 2, title: "A"}) {
		t.Error("a heading above or entries named by their pages stay apart; one below with the same title repeats")
	}
}

// A long table of contents cut by size into parts that are each titled
// "Contents" is one entry over all its pages.
func TestOutlineMergesContentsParts(t *testing.T) {
	t.Parallel()
	var pages []string
	for pg := 1; pg <= 12; pg++ {
		var b strings.Builder
		b.WriteString("BT /F1 10 Tf 12 TL 72 750 Td ")
		for i := 1; i <= 60; i++ {
			fmt.Fprintf(&b, "(Section %d.%d about some topic here . . . . . . . %d) Tj T* ", pg, i, pg*10+i)
		}
		pages = append(pages, b.String()+"ET\n")
	}
	pages = append(pages, "BT /F1 12 Tf 72 700 Td (The introduction starts here.) Tj ET\n")
	d := extract(t, markedPDF(t, pages, bookmark{"Introduction", 13}))
	secs, _ := d.Outline(0)
	var titles []string
	contents := 0
	for _, s := range secs {
		titles = append(titles, s.Title)
		if s.Title == contentsTitle {
			contents++
			if s.To != 12 {
				t.Errorf("contents reaches pages %d-%d, want up to 12", s.From, s.To)
			}
		}
	}
	if contents != 1 || titles[len(titles)-1] != "Introduction" {
		t.Errorf("outline %q, want one Contents entry before Introduction", titles)
	}
}
