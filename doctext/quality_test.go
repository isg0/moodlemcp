// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// pdfWith makes a PDF with one page per content stream, the fonts (name
// to font dictionary) on every page and an optional media box ("0 0 720
// 540": landscape).
func pdfWith(t testing.TB, fonts map[string]string, box string, contents ...string) []byte {
	t.Helper()
	p := &pdfB{}
	cat := p.add("")
	pagesN := p.add("")
	var res []string
	names := make([]string, 0, len(fonts))
	for n := range fonts {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		res = append(res, fmt.Sprintf("/%s %d 0 R", n, p.add(fonts[n])))
	}
	var kids []string
	for _, c := range contents {
		cs := p.stream("", []byte(c), true)
		kids = append(kids, fmt.Sprintf("%d 0 R", p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, cs))))
	}
	mb := ""
	if box != "" {
		mb = "/MediaBox [" + box + "]"
	}
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d %s /Resources << /Font << %s >> >> >>",
		strings.Join(kids, " "), len(kids), mb, strings.Join(res, " ")))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	return p.bytes(cat)
}

// slidePage is a slide as PowerPoint exports it: the footer first, the
// diagram labels, the body, the title (large) last.
func slidePage(title string, labels []string, body ...string) string {
	var b strings.Builder
	b.WriteString("BT /F1 9 Tf 40 20 Td (WS 24/25 \\267 Rechnernetze \\267 Kapitel 3) Tj ET\n")
	for i, l := range labels {
		fmt.Fprintf(&b, "BT /F1 10 Tf %d %d Td (%s) Tj ET\n", 100+i*60, 200+i*17, l)
	}
	for i, l := range body {
		fmt.Fprintf(&b, "BT /F1 18 Tf 60 %d Td (%s) Tj ET\n", 400-i*24, l)
	}
	fmt.Fprintf(&b, "BT /F1 32 Tf 60 480 Td (%s) Tj ET\n", title)
	return b.String()
}

func titles(secs []Section) []string {
	var out []string
	for _, s := range secs {
		out = append(out, s.Title)
	}
	return out
}

// B1: a slide deck without bookmarks gets one entry per slide, titled by
// its largest text; diagram labels with units and "1." list items are no
// headings, and no entry spans many pages.
func TestOutlineSlidesWithoutBookmarks(t *testing.T) {
	t.Parallel()
	labels := [][]string{{"50 ms", "16 Bit"}, {"1 RTT", "41 Byte"}, {"0 Byte 10 ms", "20 ms"}, {"2 RTT", "8 Bit"}}
	var pages []string
	for i := range 12 {
		pages = append(pages, slidePage(fmt.Sprintf("Thema Nummer %c", 'A'+i), labels[i%4],
			"1. Verbindung aufbauen", "2. Daten senden", fmt.Sprintf("Inhalt der Folie %d ueber TCP und Zeitgeber.", i+1)))
	}
	d := extract(t, pdfWith(t, map[string]string{"F1": helv}, "0 0 720 540", pages...))
	secs, _ := d.Outline(0)
	got := titles(secs)
	if len(secs) != 12 {
		t.Fatalf("want one entry per slide, got %q", got)
	}
	for i, s := range secs {
		if s.Title != fmt.Sprintf("Thema Nummer %c", 'A'+i) || s.From != i+1 || s.To != i+1 {
			t.Errorf("entry %d: %+v", i, s)
		}
	}
}

// B1: a portrait manual without bookmarks: its table of contents lines
// and its numbered lists are no headings, quantities neither; the
// chapters are, and sparse chapters get page entries under them.
func TestOutlineManualWithoutBookmarks(t *testing.T) {
	t.Parallel()
	pages := []string{textOps("Inhalt", "1 Einleitung 3", "2 Grundlagen 5", "3 Werkzeuge 9")}
	for ch := 1; ch <= 3; ch++ {
		name := []string{"", "Einleitung", "Grundlagen", "Werkzeuge"}[ch]
		pages = append(pages, textOps(fmt.Sprintf("%d %s", ch, name), "Der Text des Kapitels steht hier.", "1. Erster Schritt",
			"2. Zweiter Schritt", "50 ms Wartezeit"))
		for k := range 3 {
			pages = append(pages, textOps(fmt.Sprintf("Weiter im Kapitel %d, Seite %d.", ch, k), "1. Noch ein Punkt", "16 Bit Adressen"))
		}
	}
	d := extract(t, pdfWith(t, map[string]string{"F1": helv}, "0 0 595 842", pages...))
	secs, _ := d.Outline(0)
	var top []string
	for _, s := range secs {
		if s.Level == 1 {
			top = append(top, s.Title)
		}
		if s.To-s.From > 4 {
			t.Errorf("entry spans pages %d-%d: %+v", s.From, s.To, s)
		}
		if strings.HasPrefix(s.Title, "1. ") || strings.HasPrefix(s.Title, "2. ") || strings.Contains(s.Title, "Bit") ||
			strings.Contains(s.Title, " ms") || strings.HasSuffix(s.Title, " 3") {
			t.Errorf("not a heading: %+v", s)
		}
	}
	want := []string{"Inhalt", "1 Einleitung", "2 Grundlagen", "3 Werkzeuge"}
	if !slices.Equal(top, want) {
		t.Errorf("level 1 %q, want %q (all %q)", top, want, titles(secs))
	}
}

// B2: a footer in the bottom part of most pages is removed wherever it
// comes in the content stream, with and without its page number;
// removed names it without the number.
func TestRepeatedFooterAnywhere(t *testing.T) {
	t.Parallel()
	at := func(y int, s string) string { return fmt.Sprintf("BT /F1 12 Tf 72 %d Td (%s) Tj ET\n", y, s) }
	var pages []string
	for i := 1; i <= 8; i++ {
		c := 'a' + rune(i)
		foot := at(20, fmt.Sprintf("WS 24/25 - Rechnernetze - Kapitel 3 - %d", i))
		if i == 5 {
			foot = at(20, "WS 24/25 - Rechnernetze - Kapitel 3")
		}
		var b strings.Builder
		b.WriteString(at(780, fmt.Sprintf("Folie %c", c)))
		if i == 3 || i == 6 {
			// The footer comes between the body and the labels of a diagram.
			b.WriteString(at(700, fmt.Sprintf("Inhalt %c eins.", c)) + foot)
			for k := range 4 {
				b.WriteString(at(400-k*30, fmt.Sprintf("Label %c%d", c, k)))
			}
		} else {
			b.WriteString(foot)
			for k := range 3 {
				b.WriteString(at(700-k*20, fmt.Sprintf("Inhalt %c %d.", c, k)))
			}
		}
		pages = append(pages, b.String())
	}
	d := extract(t, pdfWith(t, map[string]string{"F1": helv}, "0 0 595 842", pages...))
	text := readAll(t, d)
	if strings.Contains(text, "Rechnernetze") || !strings.Contains(text, "Label g0") || !strings.Contains(text, "Folie e") {
		t.Errorf("footer stays or text lost:\n%s", text)
	}
	if got := strings.Join(d.Removed, "; "); got != "repeated header or footer: WS 24/25 - Rechnernetze - Kapitel 3" {
		t.Errorf("removed %q", got)
	}
}

// B3: a table after the title shape is not part of the title, and its
// rows stay rows.
func TestPptxTableAfterTitle(t *testing.T) {
	t.Parallel()
	cell := func(s string) string {
		return `<a:tc><a:txBody><a:p><a:r><a:t>` + s + `</a:t></a:r></a:p></a:txBody></a:tc>`
	}
	s := `<p:sld ` + pNS + `><p:cSld><p:spTree>` +
		`<p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Aufgabe 1</a:t></a:r></a:p></p:txBody></p:sp>` +
		`<p:graphicFrame><a:graphic><a:graphicData><a:tbl>` +
		`<a:tr>` + cell("Stunden") + cell("Tage") + `</a:tr><a:tr>` + cell("3") + cell("12") + `</a:tr>` +
		`</a:tbl></a:graphicData></a:graphic></p:graphicFrame></p:spTree></p:cSld></p:sld>`
	d := get(t, deck(t, s), "t.pptx")
	if got := outlineOf(d); got != "1:Aufgabe 1@1-1" {
		t.Errorf("outline %q", got)
	}
	if got := readAll(t, d); !strings.Contains(got, "[slide 1: Aufgabe 1]\nAufgabe 1\n| Stunden | Tage |\n| --- | --- |\n| 3 | 12 |") {
		t.Errorf("text %q", got)
	}
}

const mNS = `xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"`

// B4: Office math keeps its structure as linear LaTeX-like text.
func TestOfficeMath(t *testing.T) {
	t.Parallel()
	r := func(s string) string { return `<m:r><m:t>` + s + `</m:t></m:r>` }
	math := `<m:oMath>` + r("x̄=") +
		`<m:f><m:num>` + r("1") + `</m:num><m:den>` + r("16") + `</m:den></m:f>` +
		`<m:nary><m:naryPr><m:chr m:val="∑"/></m:naryPr><m:sub>` + r("i=1") + `</m:sub><m:sup>` + r("16") + `</m:sup><m:e>` +
		`<m:sSub><m:e>` + r("x") + `</m:e><m:sub>` + r("i") + `</m:sub></m:sSub></m:e></m:nary>` +
		r("+") + `<m:sSup><m:e>` + r("K") + `</m:e><m:sup>` + r("N×N") + `</m:sup></m:sSup>` +
		r("+") + `<m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e>` + r("2") + `</m:e></m:rad>` +
		`<m:d><m:e>` + r("a") + `</m:e><m:e>` + r("b") + `</m:e></m:d></m:oMath>`
	want := `x̄=\frac{1}{16}∑_{i=1}^{16}x_i+K^{N×N}+\sqrt{2}(a,b)`
	s := `<p:sld ` + pNS + ` ` + mNS + `><p:cSld><p:spTree><p:sp><p:txBody><a:p>` + math + `</a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`
	if got := readAll(t, get(t, deck(t, s), "m.pptx")); !strings.Contains(got, want) {
		t.Errorf("pptx math %q, want %q", got, want)
	}
	doc := docxOf(t, `<w:p `+mNS+`><w:r><w:t>Mittel: </w:t></w:r>`+math+`</w:p>`)
	if got := readAll(t, get(t, doc, "m.docx")); !strings.Contains(got, "Mittel: "+want) {
		t.Errorf("docx math %q", got)
	}
}

// B4: raised and lowered smaller text in a PDF is a superscript or a
// subscript, on the same line.
func TestPDFScripts(t *testing.T) {
	t.Parallel()
	// Without /Widths a glyph is half the font size wide.
	content := "BT /F1 12 Tf 72 700 Td (det : K) Tj /F1 8 Tf 44 5 Td (N\\327N) Tj /F1 12 Tf 30 -5 Td (-> K) Tj ET\n" +
		"BT /F1 12 Tf 72 670 Td (\\(-1\\)) Tj /F1 8 Tf 26 5 Td (3) Tj /F1 12 Tf 12 -5 Td (det A) Tj /F1 8 Tf 31 5 Td (T) Tj ET\n" +
		"BT /F1 12 Tf 72 640 Td (x) Tj /F1 8 Tf 7 -3 Td (i) Tj /F1 12 Tf 8 3 Td (+ 1) Tj ET\n"
	got := readAll(t, extract(t, buildPDF(t, nil, helv, false, content)))
	for _, want := range []string{"det : K^{N×N} -> K", "(-1)^{3} det A^{T}", "x_{i} + 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("scripts %q lack %q", got, want)
		}
	}
}

// B5: symbol fonts map to their symbols, and a ligature glyph that the
// ToUnicode map names as a single letter is read as its letters.
func TestPDFSymbolFontsAndLigatures(t *testing.T) {
	t.Parallel()
	fonts := map[string]string{
		"F1": helv,
		"F2": "<< /Type /Font /Subtype /TrueType /BaseFont /ABCDEF+Wingdings-Regular /Encoding /WinAnsiEncoding >>",
		"F3": "<< /Type /Font /Subtype /Type1 /BaseFont /Symbol >>",
		"F4": "<< /Type /Font /Subtype /Type1 /BaseFont /Foo /Encoding << /Differences [1 /t_i /f_f_i] >> >>",
	}
	content := "BT /F2 12 Tf 72 700 Td (\\340\\350\\374\\237) Tj /F1 12 Tf ( also Fehler) Tj ET\n" +
		"BT /F3 12 Tf 72 680 Td (a \\256 b \\243 p) Tj ET\n" +
		"BT /F1 12 Tf 72 660 Td (poten) Tj /F4 12 Tf (\\001) Tj /F1 12 Tf (ell, O) Tj /F4 12 Tf (\\002) Tj /F1 12 Tf (ce) Tj ET\n"
	got := readAll(t, extract(t, pdfWith(t, fonts, "", content)))
	for _, want := range []string{"→➔✓• also Fehler", "α → β ≤ π", "potentiell, Office"} {
		if !strings.Contains(got, want) {
			t.Errorf("text %q lacks %q", got, want)
		}
	}
}

// B5: in a composite font whose ToUnicode names the "ti" ligature glyph
// "I", the glyph is read as "ti" by its width (the real "I" is narrow).
func TestPDFLigatureByWidth(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	// Codes: 1 t, 2 i, 3 I (the real one), 4 "I" (the ti ligature), 5 e, 6 n, 7 f, 8 l.
	cmap := "begincmap\n1 begincodespacerange <0000> <FFFF> endcodespacerange\n8 beginbfchar <0001> <0074> <0002> <0069> " +
		"<0003> <0049> <0004> <0049> <0005> <0065> <0006> <006E> <0007> <0066> <0008> <006C> endbfchar\nendcmap\n"
	tu := p.stream("", []byte(cmap), true)
	font := fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+Calibri /Encoding /Identity-H /ToUnicode %d 0 R "+
		"/DescendantFonts [<< /Type /Font /Subtype /CIDFontType2 /DW 500 /W [1 [335 229 252 560 498 525 305 229]] >>] >>", tu)
	// "potenIell" with the ligature, "In" with the real I.
	content := "BT /F1 10 Tf 72 700 Td <00050006000400050008000800050006> Tj 100 0 Td <00030006> Tj ET"
	got := readAll(t, extract(t, buildPDF(t, p, font, true, content)))
	if !strings.Contains(got, "entiellen") || !strings.Contains(got, " In") {
		t.Errorf("ligature by width: %q", got)
	}
}

// Find folds written-out umlauts both ways and finds the words of a
// query across a line break.
func TestFindUmlautsAndWords(t *testing.T) {
	t.Parallel()
	d := get(t, []byte("Die Überlastkontrolle von TCP\nreagiert auf ein doppeltes\nACK mit Halbierung.\n\nGrüße aus der Straße\n"), "a.txt")
	for q, want := range map[string]int{
		"Ueberlastkontrolle": 1, "Überlastkontrolle": 1, "uberlastkontrolle": 1, "gruesse": 1, "Strasse": 1, "Straße": 1,
		"kontrolle ACK": 1, "doppeltes ACK": 1,
	} {
		if _, total := d.Find(q, 5); total != want {
			t.Errorf("find %q: %d, want %d", q, total, want)
		}
	}
}

// Overlay pages: a page whose text the next page repeats (Beamer
// overlays, animation steps) is shown once, on the last page; reading
// one of the earlier pages gives the last one's text.
func TestPDFOverlaysCollapsed(t *testing.T) {
	t.Parallel()
	pages := []string{
		textOps("Einleitung", "Worum es geht."),
		textOps("Schichten", "Bit\\374bertragung"),
		textOps("Schichten", "Bit\\374bertragung", "Sicherung"),
		textOps("Schichten", "Bit\\374bertragung", "Sicherung", "Netzwerk"),
	}
	for i := range 6 {
		pages = append(pages, textOps(fmt.Sprintf("Thema %c", 'A'+i), fmt.Sprintf("Text %c.", 'a'+i)))
	}
	d := extract(t, buildPDF(t, nil, helv, false, pages...))
	text := readAll(t, d)
	if strings.Count(text, "Bitübertragung") != 1 || !strings.Contains(text, "[pages 2-4]\nSchichten\nBitübertragung\nSicherung\nNetzwerk") {
		t.Errorf("overlays:\n%s", text)
	}
	if !slices.ContainsFunc(d.Removed, func(s string) bool { return strings.Contains(s, "overlay") }) {
		t.Errorf("removed %q", d.Removed)
	}
	c, err := d.Read(Selection{From: 3, To: 3}, 0)
	if err != nil || !strings.Contains(c.Text, "Netzwerk") {
		t.Errorf("page 3: %+v %v", c, err)
	}
	if d.Tokens() >= EstimateTokens(len(text)+40) {
		t.Errorf("cost %d counts the repeats", d.Tokens())
	}
}

// A page of vector drawings with a few labels is image-heavy.
func TestPDFVectorDiagramIsImageHeavy(t *testing.T) {
	t.Parallel()
	var draw strings.Builder
	for i := range 20 {
		fmt.Fprintf(&draw, "%d 100 m %d 300 l S\n", 50+i*20, 60+i*20)
	}
	draw.WriteString("BT /F1 10 Tf 72 700 Td (Router A) Tj ET\n")
	d := extract(t, buildPDF(t, nil, helv, false, textOps("Plain text page with words."), draw.String()))
	if us := d.UnitInfos(); us[0].ImageHeavy || !us[1].ImageHeavy {
		t.Errorf("units %+v", us)
	}
}
