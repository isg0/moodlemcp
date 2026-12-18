// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// pageLines is the text of a one-page PDF in its lines, without markers.
func pageLines(t *testing.T, data []byte) []string {
	t.Helper()
	var out []string
	for l := range strings.SplitSeq(readAll(t, extract(t, data)), "\n") {
		if l != "" && !strings.HasPrefix(l, "[page") {
			out = append(out, l)
		}
	}
	return out
}

// widths1000 is a /Widths array of n glyphs, each 1000 units (1 em).
func widths1000(n int) string {
	return "[" + strings.TrimSpace(strings.Repeat("1000 ", n)) + "]"
}

// Text whose next piece starts exactly where it ended has no space in
// between; a piece that starts further on has one. This pins the glyph
// widths of every font kind, the text and line matrices, Tc, Tw, Tz, TJ
// kerning and the quote operators: any error in an advance moves the end
// by at least 1.5 units (0.15 of the font height), which reads as a gap.
func TestPDFPiecesThatContinueHaveNoSpace(t *testing.T) {
	t.Parallel()
	// Simple fonts whose glyphs 32..100 are 1 em wide (10 units at 10 pt),
	// unlike the 0.5 em default.
	trueType := "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 100 /Widths " + widths1000(69) + " >>"
	type3 := "<< /Type /Font /Subtype /Type3 /FontMatrix [0.01 0 0 0.01 0 0] /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 100 /Widths [" +
		strings.TrimSpace(strings.Repeat("100 ", 69)) + "] >>"
	for _, tc := range []struct {
		name, font, content string
		want                []string
	}{
		{"truetype", trueType, "BT /F1 10 Tf 100 700 Td (AB) Tj 20 0 Td (CD) Tj ET", []string{"ABCD"}},
		{"truetype gap", trueType, "BT /F1 10 Tf 100 700 Td (AB) Tj 22 0 Td (CD) Tj ET", []string{"AB CD"}},
		{"one unit past the end", trueType, "BT /F1 10 Tf 100 700 Td (AB) Tj 21 0 Td (CD) Tj ET", []string{"ABCD"}},
		{"type3 matrix", type3, "BT /F1 10 Tf 100 700 Td (AB) Tj 20 0 Td (CD) Tj ET", []string{"ABCD"}},
		{"scaled matrix", trueType, "BT /F1 1 Tf 10 0 0 10 100 700 Tm (AB) Tj 2 0 Td (CD) Tj ET", []string{"ABCD"}},
		{"scaled matrix gap", trueType, "BT /F1 1 Tf 10 0 0 10 100 700 Tm (AB) Tj 2.3 0 Td (CD) Tj ET", []string{"AB CD"}},
		{"scaled Tm continues", trueType, "BT /F1 1 Tf 10 0 0 10 100 700 Tm (AB) Tj 10 0 0 10 120 700 Tm (CD) Tj ET", []string{"ABCD"}},
		{"scaled line break", trueType, "BT /F1 1 Tf 10 0 0 10 100 700 Tm (AB) Tj 0 -1.2 Td (CD) Tj ET", []string{"AB", "CD"}},
		{"Tc and Tz", trueType, "BT /F1 10 Tf 2 Tc 50 Tz 100 700 Td (AB) Tj 12 0 Td (CD) Tj ET", []string{"ABCD"}},
		{"Tw on a space", trueType, "BT /F1 10 Tf 5 Tw 100 700 Td (A B) Tj 35 0 Td (CD) Tj ET", []string{"A BCD"}},
		{"TJ kerning", trueType, "BT /F1 10 Tf 100 700 Td [(AB) 200 (CD)] TJ 38 0 Td (EF) Tj ET", []string{"ABCDEF"}},
		{"TJ kerning negative", trueType, "BT /F1 10 Tf 100 700 Td [(AB) -100 (CD)] TJ 41 0 Td (EF) Tj ET", []string{"ABCDEF"}},
		{"quote with Tc", trueType, "BT /F1 10 Tf 14 TL 100 700 Td (X) Tj 0 2 (AB) \" 24 0 Td (CD) Tj ET", []string{"X", "ABCD"}},
		{"sub and superscript", trueType, "BT /F1 10 Tf 100 700 Td (A) Tj 10 -4 Td (B) Tj 10 4 Td (C) Tj ET", []string{"ABC"}},
		{"TD sets the leading", trueType, "BT /F1 10 Tf 100 700 Td (A) Tj 0 -20 TD (B) Tj T* (C) Tj 1 0 0 1 110 660 Tm (D) Tj ET",
			[]string{"A", "B", "CD"}},
		{"kerning of -180 is no gap", helv, "BT /F1 10 Tf 100 700 Td [(a) -180 (b)] TJ ET", []string{"ab"}},
		{"kerning past -180 is a gap", helv, "BT /F1 10 Tf 100 700 Td [(a) -181 (b)] TJ ET", []string{"a b"}},
	} {
		got := pageLines(t, buildPDF(t, nil, tc.font, false, tc.content))
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The same for composite (Type0) fonts: widths from /DW and from both
// forms of /W, the last code of a "cfirst clast w" range included.
func TestPDFCIDWidthsContinue(t *testing.T) {
	t.Parallel()
	cmap := "begincmap 1 begincodespacerange <0000> <FFFF> endcodespacerange " +
		"1 beginbfrange <0001> <0008> <0041> endbfrange endcmap"
	for _, tc := range []struct {
		name, desc, content, want string
	}{
		{"dw", "/DW 2000", "<00010002> Tj 40 0 Td <00030004> Tj", "ABCD"},
		{"w array form", "/DW 500 /W [1 [1000 1000]]", "<00010002> Tj 20 0 Td <00030004> Tj", "ABCD"},
		{"w range form", "/DW 500 /W [1 2 1000]", "<00010002> Tj 20 0 Td <00030004> Tj", "ABCD"},
		{"w range last code", "/DW 500 /W [1 1 3000 2 3 1000]", "<0003> Tj 10 0 Td <0004> Tj", "CD"},
		{"w both forms", "/DW 500 /W [5 [2000] 6 7 3000]", "<00050006> Tj 50 0 Td <0007> Tj 30 0 Td <0008> Tj", "EFGH"},
	} {
		p := &pdfB{}
		tu := p.stream("", []byte(cmap), false)
		font := fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /F /Encoding /Identity-H /DescendantFonts [<< /Subtype /CIDFontType2 %s >>] "+
			"/ToUnicode %d 0 R >>", tc.desc, tu)
		got := pageLines(t, buildPDF(t, p, font, false, "BT /F1 10 Tf 100 700 Td "+tc.content+" ET"))
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Malformed fonts and operators do not stop the page: a Type0 font
// without descendants, a Type3 font without a matrix, a /W cut short,
// Differences that run past code 255, a simple font with two-byte
// ToUnicode codes, and text operators without operands.
func TestPDFMalformedFontsAndOperators(t *testing.T) {
	t.Parallel()
	twoByte := "begincmap 1 begincodespacerange <0000> <FFFF> endcodespacerange 1 beginbfchar <0041> <0058> endbfchar endcmap"
	for _, tc := range []struct {
		name, font, content, want string
		cmap                      string
	}{
		{"type0 without descendants", "<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /ToUnicode TU >>", "<0041> Tj", "X", twoByte},
		{"type3 without matrix", "<< /Type /Font /Subtype /Type3 /Encoding /WinAnsiEncoding /Widths [500] /FirstChar 65 >>", "(AB) Tj", "AB", ""},
		{"w pair cut short", "<< /Type /Font /Subtype /Type0 /DescendantFonts [<< /W [1 3] >>] /ToUnicode TU >>", "<0041> Tj", "X", twoByte},
		{"w triple cut short", "<< /Type /Font /Subtype /Type0 /DescendantFonts [<< /W [1 3 500 7] >>] /ToUnicode TU >>", "<0041> Tj", "X", twoByte},
		{"differences past 255", "<< /Type /Font /Subtype /Type1 /Encoding << /Differences [255 /a /b /c] >> >>", "(\xff) Tj", "a", ""},
		{"differences at 0", "<< /Type /Font /Subtype /Type1 /Encoding << /Differences [0 /Adieresis] >> >>", "(\x00A) Tj", "ÄA", ""},
		{"simple font, two-byte codes", "<< /Type /Font /Subtype /Type1 /ToUnicode TU >>", "<00410100> Tj", "X", twoByte},
		{"operators without operands", helv, "Tj ' \" TJ Do (ok) Tj", "ok", ""},
	} {
		p := &pdfB{}
		font := tc.font
		if tc.cmap != "" {
			tu := p.stream("", []byte(tc.cmap), false)
			font = strings.Replace(font, "TU", fmt.Sprintf("%d 0 R", tu), 1)
		}
		got := pageLines(t, buildPDF(t, p, font, false, "BT /F1 10 Tf 100 700 Td "+tc.content+" ET"))
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Fonts the tests above do not reach: code spaces of one and four bytes,
// single-code and high ranges, a range array longer than its range,
// T1 codes at the edges of their blocks, uXXXX glyph names and
// StandardEncoding's DEL.
func TestPDFFontTables(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, cmap string
		codeLen    int
		want       map[uint32]string
	}{
		{"one-byte space", "begincodespacerange <00> <FF> endcodespacerange 1 beginbfchar <41> <0058> endbfchar", 1, map[uint32]string{0x41: "X"}},
		{"four-byte space", "begincodespacerange <00000000> <FFFFFFFF> endcodespacerange", 4, map[uint32]string{}},
		{"single-code range", "beginbfrange <0003> <0003> <0041> endbfrange", 2, map[uint32]string{3: "A"}},
		{"high range", "beginbfrange <9000> <9001> <0041> endbfrange", 2, map[uint32]string{0x9000: "A", 0x9001: "B"}},
		{"array past its range", "beginbfrange <0001> <0002> [<0041> <0042> <0043>] endbfrange", 2, map[uint32]string{1: "A", 2: "B"}},
	} {
		got, n := parseCMap([]byte(tc.cmap), 2)
		if n != tc.codeLen || fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: %v %d, want %v %d", tc.name, got, n, tc.want, tc.codeLen)
		}
	}
	for c, want := range map[int]rune{0x1b: 'ﬀ', 0x1f: 'ﬄ', 0x20: ' ', 0x7e: '~', 0xc0: 'À', 0xbf: 0} {
		if got := t1Rune(c); got != want {
			t.Errorf("t1 %#x: %q, want %q", c, got, want)
		}
	}
	for name, want := range map[string]rune{"u00FC": 'ü', "u1F600": '😀', "u10FFFF": 0x10FFFF, "u123": 0, "u1234567": 0} {
		if got := glyphRune(name); got != want {
			t.Errorf("glyph %s: %U, want %U", name, got, want)
		}
	}
	f := &pdfFile{objs: map[int64]any{}, ctx: t.Context()}
	std, _, _ := f.simpleEncoding(pdict{})
	if std[0x7e] != '~' || std[0x7f] != 0 {
		t.Errorf("StandardEncoding 7e %q 7f %q", std[0x7e], std[0x7f])
	}
	// A referenced font is loaded once per page set.
	f.objs[9] = pdict{"Subtype": pname("TrueType")}
	cache := map[any]*pfont{}
	if a, b := f.font(pref{9, 0}, cache), f.font(pref{9, 0}, cache); a != b {
		t.Error("a referenced font is loaded twice")
	}
	// Widths: exactly 256 are read; a zero width falls back to the default.
	ws := make([]any, 256)
	for i := range ws {
		ws[i] = int64(1000)
	}
	ws[66] = int64(0)
	ft := f.font(pdict{"Widths": ws}, cache)
	if ft.width(65) != 1 || ft.width(66) != ft.dw {
		t.Errorf("256 widths: %v %v", ft.width(65), ft.width(66))
	}
}

// Undecodable glyphs: a few among many known ones are no note; many are.
func TestPDFFontNote(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		unknown, known int
		note           bool
	}{
		{25, 1000, false},
		{25, 100, true},
		{20, 0, false},
		{21, 210, false},
		{21, 209, true},
	} {
		// StandardEncoding has no character at code 1.
		s := strings.Repeat("\x01", tc.unknown) + strings.Repeat("a", tc.known)
		d := extract(t, buildPDF(t, nil, "<< /Type /Font /Subtype /Type1 /BaseFont /X >>", false, fmt.Sprintf("BT /F1 10 Tf 100 700 Td <%x> Tj ET", s)))
		if hasNote(d, NoteFonts) != tc.note {
			t.Errorf("%d unknown, %d known: notes %q", tc.unknown, tc.known, d.Notes)
		}
	}
}

// Long pages: text after 8192 operators is kept; a context canceled in
// the middle of a page stops it; the operator cap stops a page that runs
// on.
func TestPDFLongPages(t *testing.T) {
	t.Parallel()
	long := "q Q " + strings.Repeat("q Q ", 4600) + "BT /F1 10 Tf 100 700 Td (After many operators) Tj ET"
	if got := pageLines(t, buildPDF(t, nil, helv, true, long)); fmt.Sprint(got) != "[After many operators]" {
		t.Errorf("long page: %q", got)
	}
	f := &pdfFile{objs: map[int64]any{}, lim: DefaultLimits(), ctx: cancelAfter(0)}
	p := newPageText(f, map[any]*pfont{})
	p.run([]byte(long), nil, 0)
	if !p.stopped || len(p.lines) > 0 || p.cur.Len() > 0 {
		t.Errorf("canceled: stopped %v lines %q", p.stopped, p.lines)
	}
	f = &pdfFile{objs: map[int64]any{}, lim: DefaultLimits(), ctx: t.Context()}
	p = newPageText(f, map[any]*pfont{})
	p.run([]byte(strings.Repeat("q ", maxOps)+"BT (Past the cap) Tj ET"), nil, 0)
	if !p.stopped || !f.capped || p.cur.Len() > 0 {
		t.Errorf("cap: stopped %v capped %v text %q", p.stopped, f.capped, p.cur.String())
	}
}

// Form XObjects: nested forms run down to maxFormDepth levels; a form
// uses its own resources; inline images end at their EI, even one that
// ends a form's data, and binary data that holds "EI" does not end them.
func TestPDFFormsAndInlineImages(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	cat := p.add("")
	pages := p.add("")
	font := p.add(helv)
	cmap := p.stream("", []byte("begincmap 1 begincodespacerange <0000> <FFFF> endcodespacerange 1 beginbfchar <0001> <005A> endbfchar endcmap"), false)
	own := p.add(fmt.Sprintf("<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /ToUnicode %d 0 R >>", cmap))
	// A chain of 12 forms, each showing its number and calling the next.
	const chain = 12
	first := len(p.objs) + 1
	for i := 1; i <= chain; i++ {
		next := ""
		if i < chain {
			next = fmt.Sprintf("/XObject << /Fn %d 0 R >>", first+i)
		}
		p.stream(fmt.Sprintf("/Type /XObject /Subtype /Form /Resources << /Font << /F1 %d 0 R >> %s >>", font, next),
			[]byte(fmt.Sprintf("BT /F1 10 Tf 100 %d Td (Form %d) Tj ET /Fn Do", 700-20*i, i)), false)
	}
	withOwn := p.stream(fmt.Sprintf("/Type /XObject /Subtype /Form /Resources << /Font << /F2 %d 0 R >> >>", own),
		[]byte("BT /F2 10 Tf 100 300 Td <0001> Tj ET BI /W 1 /H 1 ID \x00 EI"), false)
	content := "/Fn Do /Fo Do\n" +
		"BI /W 1 ID EI\nBT /F1 10 Tf 100 200 Td (After an empty image) Tj ET\n" +
		"BI /W 1 ID \x00EI(junk1) Tj \x00 EI\nBT /F1 10 Tf 100 180 Td (After binary EI) Tj ET\n" +
		"BI /W 1 ID x( EI\nBT /F1 10 Tf 100 160 Td (After a paren) Tj ET\n"
	cs := p.stream("", []byte(content), false)
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> "+
		"/XObject << /Fn %d 0 R /Fo %d 0 R >> >> >>", pages, cs, font, first, withOwn))
	p.set(pages, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pages))
	got := readAll(t, extract(t, p.bytes(cat)))
	for i := 1; i <= chain; i++ {
		if strings.Contains(got, fmt.Sprintf("Form %d\n", i)) != (i <= maxFormDepth) {
			t.Errorf("form %d at depth %d: %q", i, i, got)
		}
	}
	for _, want := range []string{"Z", "After an empty image", "After binary EI", "After a paren"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q: %q", want, got)
		}
	}
	if strings.Contains(got, "junk") {
		t.Errorf("image data read as text: %q", got)
	}
}
