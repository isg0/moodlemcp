// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/zip"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// Counts: characters (a line break each), tokens (four characters a
// token, rounded up) and page numbers from 1.
func TestCharsTokensUnitNumbers(t *testing.T) {
	t.Parallel()
	if d := get(t, []byte("ab\ncd\n"), "a.txt"); d.Chars() != 6 || d.Tokens() != 2 {
		t.Errorf("chars %d tokens %d", d.Chars(), d.Tokens())
	}
	for n, want := range map[int]int{0: 0, 1: 1, 4: 1, 5: 2, 8: 2, 9: 3} {
		if got := EstimateTokens(n); got != want {
			t.Errorf("EstimateTokens(%d) = %d, want %d", n, got, want)
		}
	}
	// Pages of 79, 80, 299 and 300 characters, each with an image.
	var pages []string
	for _, n := range []int{79, 80, 299, 300} {
		pages = append(pages, "/Im1 Do "+textOps(strings.Repeat("x", n)))
	}
	d := extract(t, buildPDF(t, nil, helv, false, pages...))
	want := []UnitInfo{
		{N: 1, Chars: 79, ImageHeavy: true, LittleText: true},
		{N: 2, Chars: 80, ImageHeavy: true},
		{N: 3, Chars: 299, ImageHeavy: true},
		{N: 4, Chars: 300},
	}
	if got := d.UnitInfos(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("units %+v", got)
	}
}

// Notes and removed kinds are named once each, in order.
func TestNotesOnce(t *testing.T) {
	t.Parallel()
	d := &Doc{}
	d.note(NoteCapped)
	d.note(NoteNoText)
	d.note(NoteCapped)
	d.removed("a")
	d.removed("b")
	d.removed("a")
	if fmt.Sprint(d.Notes) != fmt.Sprint([]string{NoteCapped, NoteNoText}) || fmt.Sprint(d.Removed) != "[a b]" || !d.Partial {
		t.Errorf("notes %q removed %q", d.Notes, d.Removed)
	}
}

// MaxLines and MaxText: 0 is no cap; a cap keeps exactly what fits and
// notes the rest.
func TestLineAndTextCaps(t *testing.T) {
	t.Parallel()
	text := strings.TrimSuffix(strings.Repeat("abcd\n", 10), "\n") // 10 lines, 40 bytes of text
	for _, tc := range []struct {
		lines  int
		text   int64
		kept   int
		capped bool
	}{
		{0, 0, 10, false},
		{10, 40, 10, false},
		{3, 0, 3, true},
		{0, 39, 9, true},
		{0, 8, 2, true},
	} {
		lim := DefaultLimits()
		lim.MaxLines, lim.MaxText = tc.lines, tc.text
		d, err := Extract(t.Context(), []byte(text), "a.txt", "", lim)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.lines) != tc.kept || hasNote(d, NoteCapped) != tc.capped {
			t.Errorf("lines %d text %d: kept %d notes %q", tc.lines, tc.text, len(d.lines), d.Notes)
		}
	}
}

// Sheet cells may use half of MaxText; 0 is no cap.
func TestSheetCellsHalfOfMaxText(t *testing.T) {
	t.Parallel()
	var s strings.Builder
	s.WriteString(`<worksheet><sheetData>`)
	for r := 1; r <= 20; r++ {
		fmt.Fprintf(&s, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>cell%02d</t></is></c></row>`, r, r, r)
	}
	s.WriteString(`</sheetData></worksheet>`)
	data := xlsxOf(t, zip.Deflate, s.String(), "")
	lim := DefaultLimits()
	lim.MaxText = 0
	d, err := Extract(t.Context(), data, "a.xlsx", "", lim)
	if err != nil || hasNote(d, NoteCapped) || !strings.Contains(readAll(t, d), "R20: cell20") {
		t.Errorf("no cap: %v %q", err, d.Notes)
	}
	lim.MaxText = 2 * 10 * (6 + slotCost) // room for 10 cells in the cells' half
	d, err = Extract(t.Context(), data, "a.xlsx", "", lim)
	if err != nil || !hasNote(d, NoteCapped) {
		t.Fatalf("cap: %v %q", err, d.Notes)
	}
	got := readAll(t, d)
	if !strings.Contains(got, "R9: cell09") || strings.Contains(got, "R12: cell12") {
		t.Errorf("cap keeps about 10 cells: %q", got)
	}
}

// No-text notes: a PDF with text has none, a PDF without has one, an
// empty text file has none.
func TestNoTextNote(t *testing.T) {
	t.Parallel()
	if d := extract(t, buildPDF(t, nil, helv, false, textOps("Some text"))); len(d.Notes) != 0 {
		t.Errorf("text pdf: %q", d.Notes)
	}
	if d := extract(t, buildPDF(t, nil, helv, false, "")); !hasNote(d, NoteNoText) {
		t.Errorf("empty pdf: %q", d.Notes)
	}
	for _, s := range []string{"", "  \n\n"} {
		if d := get(t, []byte(s), "a.txt"); len(d.Notes) != 0 {
			t.Errorf("%q: %q", s, d.Notes)
		}
	}
}

// bodyWords is a line of page i without digits (footers are compared
// with their numbers left out).
func bodyWords(i int) string {
	return strings.TrimSpace(strings.Repeat("abcdefghijklmnop"[i:i+1]+"word ", 4))
}

// Headers, footers and page numbers: removed when they repeat on most
// pages (three at least), kept on fewer; their characters leave the page
// counts.
func TestRepeatedEdges(t *testing.T) {
	t.Parallel()
	page := func(i int, top string) string {
		lines := []string{}
		if top != "" {
			lines = append(lines, top)
		}
		lines = append(lines, fmt.Sprintf("Body of page %d", i), bodyWords(i), strconv.Itoa(i))
		return textOps(lines...)
	}
	// Two pages: bare page numbers go.
	d := extract(t, buildPDF(t, nil, helv, false, page(1, ""), page(2, "")))
	if got := readAll(t, d); strings.Contains(got, "\n1\n") || strings.Contains(got, "\n2\n") {
		t.Errorf("two pages keep numbers: %q", got)
	}
	// Three pages with one header: removed, and not counted.
	d = extract(t, buildPDF(t, nil, helv, false, page(1, "Course header"), page(2, "Course header"), page(3, "Course header")))
	if got := readAll(t, d); strings.Contains(got, "Course header") {
		t.Errorf("header kept: %q", got)
	}
	for i, u := range d.UnitInfos() {
		want := utf8.RuneCountInString(fmt.Sprintf("Body of page %d", i+1)) + utf8.RuneCountInString(bodyWords(i+1))
		if u.Chars != want {
			t.Errorf("page %d: %d chars, want %d", i+1, u.Chars, want)
		}
	}
	// Ten pages, a header on four: kept (it needs six).
	var pages []string
	for i := 1; i <= 10; i++ {
		top := ""
		if i <= 4 {
			top = "Sometimes header"
		}
		pages = append(pages, page(i, top))
	}
	d = extract(t, buildPDF(t, nil, helv, false, pages...))
	if got := readAll(t, d); strings.Count(got, "Sometimes header") != 4 {
		t.Errorf("header on 4 of 10 pages: %d", strings.Count(got, "Sometimes header"))
	}
}

// Blank lines of paged documents: kept inside a page, dropped at the
// edges of pages and at the end.
func TestBlankLinesOfPages(t *testing.T) {
	t.Parallel()
	b := newBuilder(t.Context(), KindPptx, UnitSlide, DefaultLimits())
	u1 := b.unit("")
	b.add("\none\n\ntwo\n", u1, 0)
	u2 := b.unit("")
	b.add("\nthree\n\nfour\n\n", u2, 0)
	d := b.finish()
	var got []string
	for _, l := range d.lines {
		got = append(got, fmt.Sprintf("%d:%s", l.unit, l.text))
	}
	if want := "[1:one 1: 1:two 2:three 2: 2:four]"; fmt.Sprint(got) != want {
		t.Errorf("lines %v, want %s", got, want)
	}
}

// Text clean-up and wrapping.
func TestCleanAndWrap(t *testing.T) {
	t.Parallel()
	if got := cleanLine("abc豈"); got != "abc豈" {
		t.Errorf("private use: %q", got)
	}
	if parts := wrap(strings.Repeat("ä", 1000)); len(parts) != 1 {
		t.Errorf("1000 runes: %d parts", len(parts))
	}
	s := strings.Repeat("a", 500) + " " + strings.Repeat("b", 999)
	if parts := wrap(s); len(parts) != 2 || utf8.RuneCountInString(parts[0]) != 1000 {
		t.Errorf("space at 500: %d parts, first %d runes", len(parts), utf8.RuneCountInString(parts[0]))
	}
	s = strings.Repeat("a", 750) + " " + strings.Repeat("b", 999)
	if parts := wrap(s); utf8.RuneCountInString(parts[0]) != 1000 {
		t.Errorf("space at 750: first %d runes", utf8.RuneCountInString(parts[0]))
	}
	s = strings.Repeat("a", 900) + " " + strings.Repeat("b", 999)
	if parts := wrap(s); parts[0] != strings.Repeat("a", 900) {
		t.Errorf("space at 900: first %d runes", utf8.RuneCountInString(parts[0]))
	}
}

// Encodings of text files: a UTF-8 BOM is dropped (so a Markdown heading
// and a CSV header still count), UTF-16 in both byte orders, odd UTF-16,
// Windows-1252 bytes.
func TestTextEncodings(t *testing.T) {
	t.Parallel()
	d := get(t, []byte("\xef\xbb\xbf# Title\ntext\n"), "a.md")
	if got := outlineOf(d); got != "1:Title@1-2" {
		t.Errorf("bom markdown %q", got)
	}
	for in, want := range map[string]string{
		"\xfe\xff\x00h\x00i": "hi",
		"\xff\xfeh\x00i\x00": "hi",
		"\xff\xfeh\x00i":     "h",
		"\xfe\xff":           "",
		"ab\xbfc":            "ab¿c",
		"a\x80\x93\xe4":      "a€“ä",
		"\xef\xbb":           "ï»",
	} {
		if got := toUTF8([]byte(in)); got != want {
			t.Errorf("toUTF8(%q) = %q, want %q", in, got, want)
		}
	}
	if Detect("", "", []byte("%PDF-")) != KindPDF {
		t.Error("%PDF- alone is not a PDF")
	}
}
