// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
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
