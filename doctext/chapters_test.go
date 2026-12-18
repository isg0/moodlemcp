// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const helvBold = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>"

// twoFontPDF is buildPDF with a letter-size media box and two fonts: F1
// Helvetica and F2 Helvetica-Bold.
func twoFontPDF(t *testing.T, contents ...string) []byte {
	t.Helper()
	p := &pdfB{}
	cat, pagesN, f1, f2 := p.add(""), p.add(""), p.add(helv), p.add(helvBold)
	var kids []string
	for _, c := range contents {
		cs := p.stream("", []byte(c), true)
		kids = append(kids, fmt.Sprintf("%d 0 R", p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, cs))))
	}
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> >> >>",
		strings.Join(kids, " "), len(kids), f1, f2))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	return p.bytes(cat)
}

// headed is a page whose first line is set with font op (e.g. "/F2 12
// Tf" for bold, "/F1 18 Tf" for large), then body lines in the regular
// font, and the page number at the bottom.
func headed(op, head string, page int, body ...string) string {
	return "BT " + op + " 72 700 Td (" + head + ") Tj ET\n" +
		strings.Replace(textOps(body...), "760", "670", 1) +
		fmt.Sprintf("BT /F1 9 Tf 300 30 Td (%d) Tj ET\n", page)
}

type entryLevel struct {
	title string
	level int
}

func outlineEntries(d *Doc) []entryLevel {
	secs, _ := d.Outline(0)
	var got []entryLevel
	for _, s := range secs {
		if s.Title != startTitle {
			got = append(got, entryLevel{s.Title, s.Level})
		}
	}
	return got
}

const (
	bold  = "/F2 12 Tf"
	large = "/F1 18 Tf"
	plain = "/F1 12 Tf"
)

// A long manual without bookmarks: chapters "N Title" in a large font,
// sections "N.M Title" in bold or named in the table of contents, and
// appendices ("Appendix A", "Anhang B", "A.1", "A.1.2") become headings
// at their levels. Numbered steps, a date, an equation and the table of
// contents itself do not, not even in bold.
func TestPDFManualChaptersAndAppendices(t *testing.T) {
	t.Parallel()
	pages := []string{
		headed(large, "User Manual", 1, append([]string{"12 March 2024"}, bodyLines(1, 3)...)...),
		headed(bold, "Contents", 2, "1 Introduction ........ 3", "1.1 Scope 3", "2 Installation 5", "2.1 Requirements 5",
			"2.2 Setup 6", "3 Operation 8", "Appendix A Glossary 10", "A.1 Terms 10", "A.1.2 Units 11", "Anhang B Tabellen 12"),
		headed(large, "1 Introduction", 3, bodyLines(3, 6)...),
		headed(plain, "1.1 Scope", 4, bodyLines(4, 6)...),
		headed(large, "2 Installation", 5, append(bodyLines(5, 3), "1 Open the cover", "2 Insert the card", "3 Close the cover")...),
		headed(bold, "2.1 Requirements", 6, append(bodyLines(6, 3), "2 x + 3 y = 7")...),
		headed(bold, "2.2 Setup", 7, append(bodyLines(7, 3), "1 Open the cover", "2 Remove the card")...),
		headed(bold, "2 x + 1 = 5", 8, bodyLines(8, 6)...),
		headed(large, "3 Operation", 9, bodyLines(9, 6)...),
		headed(bold, "12. Mai", 10, bodyLines(10, 6)...),
		headed(large, "Appendix A Glossary", 11, bodyLines(11, 6)...),
		headed(bold, "A.1 Terms", 12, bodyLines(12, 6)...),
		headed(plain, "A.1.2 Units", 13, bodyLines(13, 6)...),
		headed(large, "Anhang B Tabellen", 14, bodyLines(14, 6)...),
	}
	got := outlineEntries(extract(t, twoFontPDF(t, pages...)))
	want := []entryLevel{
		{"1 Introduction", 1}, {"1.1 Scope", 2}, {"2 Installation", 1}, {"2.1 Requirements", 2}, {"2.2 Setup", 2},
		{"3 Operation", 1}, {"Appendix A Glossary", 1}, {"A.1 Terms", 2}, {"A.1.2 Units", 3}, {"Anhang B Tabellen", 1},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("outline\n got %v\nwant %v", got, want)
	}
}

// Numbered steps in bold on many pages make no chapters: their numbers
// start over instead of rising, so the outline stays one entry per page.
func TestPDFBoldStepsAreNoChapters(t *testing.T) {
	t.Parallel()
	var pages []string
	for p := 1; p <= 8; p++ {
		pages = append(pages, fmt.Sprintf("BT /F1 12 Tf 72 720 Td (Topic %c of the guide) Tj ET\n", 'a'+p)+
			"BT /F2 12 Tf 72 700 Td (1 Open the cover) Tj ET\n"+
			"BT /F2 12 Tf 72 680 Td (2 Insert the card) Tj ET\n"+
			strings.Replace(textOps(bodyLines(p, 4)...), "760", "660", 1))
	}
	for _, e := range outlineEntries(extract(t, twoFontPDF(t, pages...))) {
		if e.level != 1 || strings.HasPrefix(e.title, "1 ") || strings.HasPrefix(e.title, "2 ") {
			t.Errorf("entry %q at level %d", e.title, e.level)
		}
	}
}

// A reference to an appendix in running text is no heading.
func TestPDFAppendixReferenceIsNoHeading(t *testing.T) {
	t.Parallel()
	var pages []string
	for p := 1; p <= 4; p++ {
		pages = append(pages, headed(plain, fmt.Sprintf("Topic %c of the guide", 'a'+p), p,
			append(bodyLines(p, 3), "Appendix A lists the terms of this", "chapter and the units they use.")...))
	}
	for _, e := range outlineEntries(extract(t, twoFontPDF(t, pages...))) {
		if strings.HasPrefix(e.title, "Appendix") {
			t.Errorf("entry %q at level %d", e.title, e.level)
		}
	}
}

// A manual whose headings are all sections ("1.1 Scope", level 2) and
// whose front matter is long: the front matter's blocks take the level of
// the first heading, so none of them reaches over the headings after it,
// and a table of contents page is titled as such, not by its first line.
func TestPDFFrontMatterBlocksEndAtFirstHeading(t *testing.T) {
	t.Parallel()
	var pages []string
	for p := 1; p <= 12; p++ { // front matter: about 5,000 tokens
		pages = append(pages, headed(plain, fmt.Sprintf("Preface part %c", 'a'+p), p, bodyLines(p, 24)...))
	}
	pages = append(pages, headed(plain, "1.1 Scope . . . . . . . 1", 13, "1.2 Terms . . . . . . . 2",
		"2.1 Setup . . . . . . . 3", "2.2 Usage . . . . . . . 4"))
	for i, h := range []string{"1.1 Scope", "1.2 Terms", "2.1 Setup", "2.2 Usage"} {
		pages = append(pages, headed(bold, h, 14+i, bodyLines(14+i, 6)...))
	}
	d := extract(t, twoFontPDF(t, pages...))
	secs, _ := d.Outline(0)
	first := -1
	for i, s := range secs {
		if s.Title == "1.1 Scope" {
			first = i
		}
	}
	if first < 0 {
		t.Fatalf("no heading 1.1 Scope: %v", outlineEntries(d))
	}
	for _, s := range secs[:first] {
		if s.To >= secs[first].From || s.Level < secs[first].Level && s.Title != startTitle {
			t.Errorf("front matter entry %q level %d pages %d-%d reaches the headings (first at page %d, level %d)",
				s.Title, s.Level, s.From, s.To, secs[first].From, secs[first].Level)
		}
		if strings.Contains(s.Title, ". . .") {
			t.Errorf("entry titled by a contents line: %q", s.Title)
		}
	}
	if !slices.ContainsFunc(secs, func(s Section) bool { return s.Title == "Contents" && s.From == 13 }) {
		t.Errorf("no Contents entry at page 13: %v", outlineEntries(d))
	}
}

// A table of contents with spaced dot leaders and numbers glued to their
// titles ("1.1Scope") gives the chapters the text sets apart only as
// "Chapter 1" over "Introduction": the printed page numbers, offset by the
// front matter, place them on their pages.
func TestPDFContentsPlacesChapters(t *testing.T) {
	t.Parallel()
	pages := []string{
		headed(large, "Simulation Manual", 1, bodyLines(1, 4)...),
		headed(plain, "Contents", 2, "1 Introduction . . . . . . 1", "1.1Scope . . . . . . 1", "1.2 Terms . . . . . . 2",
			"2 Modeling . . . . . . 3", "2.1Networks . . . . . . 3", "2.2 Messages . . . . . . 4"),
		"BT /F1 12 Tf 72 740 Td (Chapter 1) Tj ET\nBT /F1 12 Tf 72 720 Td (Introduction) Tj ET\n" +
			headed(bold, "1.1 Scope", 1, bodyLines(3, 5)...),
		headed(bold, "1.2 Terms", 2, bodyLines(4, 6)...),
		"BT /F1 12 Tf 72 740 Td (Chapter 2) Tj ET\nBT /F1 12 Tf 72 720 Td (Modeling) Tj ET\n" +
			headed(bold, "2.1 Networks", 3, bodyLines(5, 5)...),
		headed(bold, "2.2 Messages", 4, bodyLines(6, 6)...),
	}
	got := outlineEntries(extract(t, twoFontPDF(t, pages...)))
	want := []entryLevel{
		{"1 Introduction", 1}, {"1.1 Scope", 2}, {"1.2 Terms", 2}, {"2 Modeling", 1}, {"2.1 Networks", 2}, {"2.2 Messages", 2},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("outline\n got %v\nwant %v", got, want)
	}
}

// A cut outline keeps the parts of an entry too large to read at once:
// no entry it lists has more than about 4,500 tokens of its own text up
// to the next entry listed.
func TestOutlineCutKeepsPartsOfLargeEntries(t *testing.T) {
	t.Parallel()
	var pages []string
	p := 0
	for c := 1; c <= 10; c++ {
		for s := range 13 {
			p++
			head, op := fmt.Sprintf("%d.%d Section on %s", c, s, fillWords[(c+s)%len(fillWords)]), bold
			if s == 0 {
				head, op = fmt.Sprintf("%d Chapter on %s", c, fillWords[c%len(fillWords)]), large
			}
			pages = append(pages, headed(op, head, p, bodyLines(p, 3)...))
		}
	}
	for k := range 20 { // a long tail under 10.12: about 9,000 tokens
		p++
		pages = append(pages, headed(plain, fmt.Sprintf("Listing part %d", k), p, bodyLines(p, 24)...))
	}
	d := extract(t, twoFontPDF(t, pages...))
	secs, cut := d.Outline(120)
	if !cut {
		t.Fatalf("outline of %d entries not cut", len(secs))
	}
	for i, s := range secs {
		own := s.end
		if i+1 < len(secs) && secs[i+1].start < own {
			own = secs[i+1].start
		}
		if tok := EstimateTokens(textRunes(d.lines[s.start:own])); tok > 4_500 {
			t.Errorf("entry %d %q (pages %d-%d): own text %d tokens", s.Index, s.Title, s.From, s.To, tok)
		}
	}
}

// Pages without a heading-like first line (a sentence going on from the
// page before, a figure caption, a numbered step, a contents line) are
// titled by their pages, and such pages in a row share one entry.
func TestPDFPagesWithoutTitleGetPageRange(t *testing.T) {
	t.Parallel()
	body := func(n int) string { return fmt.Sprintf("Body text %d on the page.", n*7) }
	pages := []string{
		textOps("Introduction", body(1)),
		textOps("connected on the two selected modules. The tool will offer", body(2)),
		textOps("Figure 2.3. Graphical NED Editor", body(3)),
		textOps("13.To add a constant value as a scalar", body(4)),
		textOps("Trees", body(5)),
		textOps("Heaps", body(6)), textOps("Hashing", body(7)), textOps("Sorting", body(8)), textOps("Summary", body(9)),
	}
	secs, _ := extract(t, buildPDF(t, nil, helv, false, pages...)).Outline(0)
	var got []string
	for _, s := range secs {
		got = append(got, s.Title)
	}
	want := []string{"Introduction", "pp. 2–4", "Trees", "Heaps", "Hashing", "Sorting", "Summary"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("titles %q, want %q", got, want)
	}
}
