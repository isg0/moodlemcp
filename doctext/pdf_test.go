// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5" //nolint:gosec // test files built with PDF's standard security handler.
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// pdfB builds small PDFs in tests: objects by number, streams optionally
// compressed, optionally packed into an object stream.
type pdfB struct {
	objs []string
	// packed: object numbers to put into one object stream.
	packed map[int]bool
	// trailer extra entries.
	trailer string
	// crypt encrypts strings and streams with this key (RC4, per object).
	crypt []byte
}

func (p *pdfB) add(body string) int {
	p.objs = append(p.objs, body)
	return len(p.objs)
}

func (p *pdfB) set(n int, body string) { p.objs[n-1] = body }

func (p *pdfB) stream(dict string, data []byte, compress bool) int {
	n := len(p.objs) + 1
	if compress {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		_, _ = w.Write(data)
		_ = w.Close()
		data = b.Bytes()
		dict += " /Filter /FlateDecode"
	}
	if p.crypt != nil {
		data = rc4XOR(objKey(p.crypt, n), data)
	}
	return p.add(fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data))
}

func objKey(key []byte, n int) []byte {
	h := md5.New() //nolint:gosec // see the import.
	h.Write(key)
	h.Write([]byte{byte(n), byte(n >> 8), byte(n >> 16), 0, 0}) //nolint:gosec // G115: PDF object keys take the low bytes.
	return h.Sum(nil)[:min(len(key)+5, 16)]
}

func (p *pdfB) bytes(root int) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	var packed []int
	for i, o := range p.objs {
		if p.packed[i+1] {
			packed = append(packed, i+1)
			continue
		}
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	if len(packed) > 0 {
		var head, body bytes.Buffer
		for _, n := range packed {
			fmt.Fprintf(&head, "%d %d ", n, body.Len())
			body.WriteString(p.objs[n-1])
			body.WriteString("\n")
		}
		data := append(head.Bytes(), body.Bytes()...)
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		_, _ = w.Write(data)
		_ = w.Close()
		fmt.Fprintf(&b, "%d 0 obj\n<< /Type /ObjStm /N %d /First %d /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n",
			len(p.objs)+1, len(packed), head.Len(), z.Len(), z.Bytes())
	}
	fmt.Fprintf(&b, "xref\n0 1\n0000000000 65535 f \ntrailer\n<< /Size %d /Root %d 0 R %s >>\nstartxref\n0\n%%%%EOF\n", len(p.objs)+2, root, p.trailer)
	return b.Bytes()
}

// helv is a font dictionary of Helvetica in WinAnsiEncoding.
const helv = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"

// buildPDF makes a PDF with one page per content stream; every page has
// the font F1 (fontObj) and the image Im1.
func buildPDF(t testing.TB, p *pdfB, font string, compress bool, contents ...string) []byte {
	t.Helper()
	if p == nil {
		p = &pdfB{}
	}
	cat := p.add("")
	pagesN := p.add("")
	fontN := p.add(font)
	img := p.stream("/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8", []byte{0}, false)
	var kids []string
	for _, c := range contents {
		cs := p.stream("", []byte(c), compress)
		pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, cs))
		kids = append(kids, fmt.Sprintf("%d 0 R", pg))
	}
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /Resources << /Font << /F1 %d 0 R >> /XObject << /Im1 %d 0 R >> >> >>",
		strings.Join(kids, " "), len(kids), fontN, img))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	return p.bytes(cat)
}

// textOps lays out lines from the top of a page.
func textOps(lines ...string) string {
	var b strings.Builder
	b.WriteString("BT /F1 12 Tf 14 TL 72 760 Td\n")
	for i, l := range lines {
		if i > 0 {
			b.WriteString("T* ")
		}
		fmt.Fprintf(&b, "(%s) Tj\n", l)
	}
	b.WriteString("ET\n")
	return b.String()
}

func extract(t *testing.T, data []byte) *Doc {
	t.Helper()
	d, err := Extract(t.Context(), data, "x.pdf", "application/pdf", DefaultLimits())
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	return d
}

func readAll(t *testing.T, d *Doc) string {
	t.Helper()
	c, err := d.Read(Selection{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return c.Text
}

func TestPDFPagesAndMarkers(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, nil, helv, true, textOps("Introduction to Graphs", "A graph has vertices."), textOps("Trees", "A tree is a graph."))
	d := extract(t, data)
	if d.Unit != UnitPage || d.Units() != 2 || d.Partial {
		t.Fatalf("unit %s units %d partial %v %v", d.Unit, d.Units(), d.Partial, d.Notes)
	}
	text := readAll(t, d)
	for _, want := range []string{"[page 1]\nIntroduction to Graphs\nA graph has vertices.", "[page 2]\nTrees\nA tree is a graph."} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q lacks %q", text, want)
		}
	}
	secs, _ := d.Outline(0)
	if len(secs) != 2 || secs[0].Title != "Introduction to Graphs" || secs[1].From != 2 {
		t.Errorf("outline %+v", secs)
	}
	c, err := d.Read(Selection{From: 2, To: 2}, 0)
	if err != nil || strings.Contains(c.Text, "Introduction") || c.From != 2 {
		t.Errorf("pages 2: %+v %v", c, err)
	}
}

func TestPDFUmlautsWinAnsiAndToUnicode(t *testing.T) {
	t.Parallel()
	// WinAnsi bytes: \344 is ä, \337 is ß.
	d := extract(t, buildPDF(t, nil, helv, false, textOps(`Pr\374fung \344ndert Gr\366\337e`)))
	if got := readAll(t, d); !strings.Contains(got, "Prüfung ändert Größe") {
		t.Errorf("WinAnsi: %q", got)
	}
	// A composite font with a ToUnicode map: codes 1..4 are "Ü", "b", "u", "ﬁ".
	p := &pdfB{}
	cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap\n1 begincodespacerange <0000> <FFFF> endcodespacerange\n" +
		"2 beginbfchar <0001> <00DC> <0004> <FB01> endbfchar\n1 beginbfrange <0002> <0003> [<0062> <0075>] endbfrange\nendcmap end end\n"
	tu := p.stream("", []byte(cmap), true)
	font := fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+Foo /Encoding /Identity-H /ToUnicode %d 0 R "+
		"/DescendantFonts [<< /Type /Font /Subtype /CIDFontType2 /DW 500 /W [1 [600 500] 3 4 550] >>] >>", tu)
	d = extract(t, buildPDF(t, p, font, true, "BT /F1 10 Tf 72 700 Td <000100020003> Tj 20 0 Td <0004> Tj ET"))
	if got := readAll(t, d); !strings.Contains(got, "Übu fi") || d.Partial {
		t.Errorf("ToUnicode: %q partial %v", got, d.Partial)
	}
}

func TestPDFTeXFontAccentsAndLigatures(t *testing.T) {
	t.Parallel()
	// An OT1 Computer Modern font without /Encoding: \177 is the
	// dieresis, \014 the fi ligature.
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /XYZABC+CMR10 >>"
	d := extract(t, buildPDF(t, nil, font, false, textOps(`\177Ubung: \014nde die L\177osung`)))
	if got := readAll(t, d); !strings.Contains(got, "Übung: finde die Lösung") {
		t.Errorf("OT1: %q", got)
	}
	// Differences with glyph names.
	font = "<< /Type /Font /Subtype /Type1 /BaseFont /Foo /Encoding << /Differences [1 /adieresis /germandbls /fi /uni00FC] >> >>"
	d = extract(t, buildPDF(t, nil, font, false, textOps(`Ma\001\002e \003t \004ber`)))
	if got := readAll(t, d); !strings.Contains(got, "Maäße fit über") {
		t.Errorf("Differences: %q", got)
	}
}

func TestPDFTwoColumnsStayWhole(t *testing.T) {
	t.Parallel()
	// Left column first, then the right one from the top again: the
	// reader keeps content order, so no line mixes both columns.
	content := "BT /F1 10 Tf 50 700 Td (Left one.) Tj 0 -12 Td (Left two.) Tj ET\n" +
		"BT /F1 10 Tf 300 700 Td (Right one.) Tj 0 -12 Td (Right two.) Tj ET\n"
	got := readAll(t, extract(t, buildPDF(t, nil, helv, false, content)))
	want := "Left one.\nLeft two.\nRight one.\nRight two."
	if !strings.Contains(got, want) {
		t.Errorf("columns: %q, want %q", got, want)
	}
}

func TestPDFWordGaps(t *testing.T) {
	t.Parallel()
	// TJ kerning: small numbers join, large ones are word gaps; a Td on
	// the same line past the text is a gap too.
	content := "BT /F1 10 Tf 50 700 Td [(Gra) -20 (ph) -400 (theory)] TJ 100 0 Td (is) Tj ET"
	got := readAll(t, extract(t, buildPDF(t, nil, helv, false, content)))
	if !strings.Contains(got, "Graph theory is") {
		t.Errorf("gaps: %q", got)
	}
}

func TestPDFScannedPage(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, nil, helv, false, textOps("Lecture 3"), "q 500 0 0 700 0 0 cm /Im1 Do Q")
	d := extract(t, data)
	us := d.UnitInfos()
	if len(us) != 2 || us[0].ImageHeavy || !us[1].ImageHeavy || !us[1].LittleText || us[1].Chars != 0 {
		t.Errorf("units %+v", us)
	}
	c, _ := d.Read(Selection{From: 2, To: 2}, 0)
	if c.Text != "" || c.From != 2 || c.To != 2 {
		t.Errorf("empty page chunk %+v", c)
	}
	// Only images: no text at all.
	d = extract(t, buildPDF(t, nil, helv, false, "/Im1 Do", "BI /W 1 /H 1 /CS /G /BPC 8 ID \x00 EI"))
	if !d.Partial || !strings.Contains(strings.Join(d.Notes, " "), NoteNoText) || d.UnitInfos()[1].ImageHeavy != true {
		t.Errorf("scanned: %v %v %+v", d.Partial, d.Notes, d.UnitInfos())
	}
}

func TestPDFBookmarks(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("Title page"), textOps("1 Basics", "Some text"), textOps("1.1 Sets", "More"))
	// Pages are objects 6, 8, 10 (catalog 1, pages 2, font 3, image 4,
	// content then page per page).
	o1 := p.add("") // outline root
	b1 := p.add("")
	b2 := p.add("")
	p.set(o1, fmt.Sprintf("<< /Type /Outlines /First %d 0 R /Last %d 0 R >>", b1, b1))
	p.set(b1, fmt.Sprintf("<< /Title (Basics) /Parent %d 0 R /Dest [8 0 R /Fit] /First %d 0 R /Last %d 0 R >>", o1, b2, b2))
	p.set(b2, fmt.Sprintf("<< /Title <FEFF00530065007400730020004D0065006E00670065006E> /Parent %d 0 R /A << /S /GoTo /D (sets) >> >>", b1))
	names := p.add("<< /Names [(sets) [10 0 R /XYZ 0 0 0]] >>")
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages 2 0 R /Outlines %d 0 R /Names << /Dests %d 0 R >> >>", o1, names))
	d := extract(t, p.bytes(1))
	secs, _ := d.Outline(0)
	var got []string
	for _, s := range secs {
		got = append(got, fmt.Sprintf("%d:%s@%d-%d", s.Level, s.Title, s.From, s.To))
	}
	want := "1:Basics@2-3 2:Sets Mengen@3-3"
	if strings.Join(got, " ") != want {
		t.Errorf("outline %q, want %q", strings.Join(got, " "), want)
	}
}

// Bookmarks of a hostile or broken outline: entries that point nowhere
// (a missing object, an empty destination, a destination that names no
// page, a named destination that names itself, a title that is no
// string) are left out, a name tree
// whose kids loop back or are missing is read once, and the good entries
// around them still give their sections. The reader must end and must not
// invent a page for a bookmark.
func TestPDFBookmarksHostile(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("Title page"), textOps("1 Basics", "Some text"), textOps("2 Sets", "More"))
	// Pages are objects 6, 8, 10.
	o1 := p.add("")
	good := p.add("")
	missing := p.add("")
	empty := p.add("")
	nameless := p.add("")
	selfName := p.add("")
	named := p.add("")
	p.set(o1, fmt.Sprintf("<< /Type /Outlines /First %d 0 R >>", good))
	p.set(good, fmt.Sprintf("<< /Title (Basics) /Dest [8 0 R /Fit] /Next %d 0 R /First 999 0 R >>", missing))
	p.set(missing, fmt.Sprintf("<< /Title (Missing) /Dest [998 0 R /Fit] /Next %d 0 R >>", empty))
	p.set(empty, fmt.Sprintf("<< /Title (Empty) /Dest [] /Next %d 0 R >>", nameless))
	p.set(nameless, fmt.Sprintf("<< /Title (Nameless) /Dest [/Fit] /Next %d 0 R >>", selfName))
	p.set(selfName, fmt.Sprintf("<< /Title (Loop) /Dest (loop) /Next %d 0 R >>", named))
	p.set(named, fmt.Sprintf("<< /Title (Sets) /Dest (sets) /Next %d 0 R >>", p.add("<< /Title /NoString /Dest [6 0 R /Fit] >>")))
	// The name tree: a root whose kids are a leaf, a missing object and
	// the root itself.
	root := p.add("")
	leaf := p.add("<< /Names [(sets) [10 0 R /XYZ 0 0 0] (loop) (loop)] >>")
	p.set(root, fmt.Sprintf("<< /Kids [%d 0 R 997 0 R %d 0 R] >>", leaf, root))
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages 2 0 R /Outlines %d 0 R /Names << /Dests %d 0 R >> >>", o1, root))
	d := extract(t, p.bytes(1))
	secs, _ := d.Outline(0)
	var got []string
	for _, s := range secs {
		got = append(got, fmt.Sprintf("%d:%s@%d-%d", s.Level, s.Title, s.From, s.To))
	}
	if want := "1:Basics@2-2 1:Sets@3-3"; strings.Join(got, " ") != want {
		t.Errorf("outline %q, want %q", strings.Join(got, " "), want)
	}
}

// A page tree that loops back on itself, or nests deeper than any real
// file, is walked once and to a bound; the pages are still found by
// their type, so the text is read and the reader ends.
func TestPDFPageTreeLoopsAndDepth(t *testing.T) {
	t.Parallel()
	// A tree whose root lists itself before its page.
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("Looped tree"))
	// Objects: catalog 1, pages 2, font 3, image 4, content 5, page 6.
	p.set(2, "<< /Type /Pages /Kids [2 0 R 6 0 R] /Count 1 /Resources << /Font << /F1 3 0 R >> >> >>")
	if got := readAll(t, extract(t, p.bytes(1))); !strings.Contains(got, "Looped tree") {
		t.Errorf("loop: %q", got)
	}
	// A chain of 80 page tree nodes above the page.
	p = &pdfB{}
	buildPDF(t, p, helv, false, textOps("Deep tree"))
	top := 2
	for range 80 {
		n := p.add(fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", top))
		top = n
	}
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", top))
	d := extract(t, p.bytes(1))
	if got := readAll(t, d); d.Units() != 1 || !strings.Contains(got, "Deep tree") {
		t.Errorf("deep: %d units, %q", d.Units(), got)
	}
}

// A deadline that passes at any point while a PDF is read gives the
// context's error or a document, never a panic, a hang or another error:
// the check is asked once more per run until a run reads every page. The
// file uses an object stream and compressed streams, so the checks inside
// those are hit. A deadline is never reported as a damaged file, and a
// document that comes back whole (not partial) holds every page: a page
// cut short by the deadline must mark the text partial with the timeout
// note, or the agent reads a gap as the whole file.
func TestPDFDeadlineAnywhere(t *testing.T) {
	t.Parallel()
	p := &pdfB{packed: map[int]bool{1: true, 3: true}}
	data := buildPDF(t, p, helv, true, textOps("Deadline one"), textOps("Deadline two"), textOps("Deadline three"))
	done := false
	for n := int64(0); n < 300 && !done; n++ {
		d, err := Extract(cancelAfter(n), data, "x.pdf", "", DefaultLimits())
		switch {
		case errors.Is(err, context.Canceled):
		case err != nil:
			t.Fatalf("after %d checks: %v", n, err)
		case d.Partial:
			if !strings.Contains(strings.Join(d.Notes, " "), NoteTimeout) {
				t.Errorf("after %d checks: partial without the timeout note: %v", n, d.Notes)
			}
		default:
			text := readAll(t, d)
			for _, want := range []string{"Deadline one", "Deadline two", "Deadline three"} {
				if !strings.Contains(text, want) {
					t.Fatalf("after %d checks: whole document lacks %q:\n%s", n, want, text)
				}
			}
			done = true
		}
	}
	if !done {
		t.Error("no run read every page")
	}
}

func TestPDFExerciseSheet(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, nil, helv, true,
		textOps("Mathematik I - Blatt 3", "Abgabe bis Freitag, 12 Uhr. Gruppenarbeit erlaubt.", "Aufgabe 1 (4 Punkte)", "Zeigen Sie die Aussage.",
			`a\) Fuer n = 1.`, `b\) Fuer alle n.`),
		textOps("Aufgabe 2: Matrizen", "Berechnen Sie A B.", "Aufgabe 3", "Bonus."))
	d := extract(t, data)
	secs, _ := d.Outline(0)
	var got []string
	for _, s := range secs {
		got = append(got, fmt.Sprintf("%d:%s", s.Level, s.Title))
	}
	want := "1:(start) 1:Aufgabe 1 (4 Punkte) 2:a) Fuer n = 1. 2:b) Fuer alle n. 1:Aufgabe 2: Matrizen 1:Aufgabe 3"
	if strings.Join(got, "|") != strings.ReplaceAll(want, " 1:", "|1:") && strings.Join(got, " ") != want {
		t.Errorf("outline %q\nwant %q", strings.Join(got, " "), want)
	}
	c, err := d.Read(Selection{Section: 2}, 0)
	if err != nil || !strings.Contains(c.Text, "b) Fuer alle n.") || strings.Contains(c.Text, "Aufgabe 2") {
		t.Errorf("exercise 1: %q %v", c.Text, err)
	}
	hits, total := d.Find("matrizen", 5)
	if total != 1 || hits[0].Unit != 2 || hits[0].Title != "Aufgabe 2: Matrizen" {
		t.Errorf("find %+v %d", hits, total)
	}
}

func TestPDFObjectStreams(t *testing.T) {
	t.Parallel()
	p := &pdfB{packed: map[int]bool{1: true, 2: true, 3: true}}
	d := extract(t, buildPDF(t, p, helv, true, textOps("Packed objects work")))
	if got := readAll(t, d); !strings.Contains(got, "Packed objects work") {
		t.Errorf("objstm: %q", got)
	}
}

func TestPDFUndecodableFontIsPartial(t *testing.T) {
	t.Parallel()
	font := "<< /Type /Font /Subtype /Type0 /BaseFont /Foo /Encoding /Identity-H /DescendantFonts [<< /Subtype /CIDFontType2 >>] >>"
	d := extract(t, buildPDF(t, nil, font, false, "BT /F1 10 Tf 72 700 Td <001100110011001100110011001100110011001100110011001100110011001100110011001100110011001100110011001100110011001100110011> Tj (abc) Tj ET"))
	if !d.Partial || !strings.Contains(strings.Join(d.Notes, " "), NoteFonts) {
		t.Errorf("partial %v notes %v", d.Partial, d.Notes)
	}
}

func TestPDFEncryptedEmptyPassword(t *testing.T) {
	t.Parallel()
	id := []byte("0123456789abcdef")
	o := bytes.Repeat([]byte{7}, 32)
	key := fileKey(3, 16, o, -4, id, true)
	// U for R3: RC4 of MD5(padding + id), 19 more rounds, padded.
	h := md5.New() //nolint:gosec // see the import.
	h.Write(padding)
	h.Write(id)
	x := rc4XOR(key, h.Sum(nil))
	for i := 1; i <= 19; i++ {
		k := make([]byte, len(key))
		for j := range key {
			k[j] = key[j] ^ byte(i)
		}
		x = rc4XOR(k, x)
	}
	u := append(append([]byte{}, x...), make([]byte, 16)...)
	p := &pdfB{crypt: key}
	enc := p.add(fmt.Sprintf("<< /Filter /Standard /V 2 /R 3 /Length 128 /P -4 /O <%x> /U <%x> >>", o, u))
	p.trailer = fmt.Sprintf("/Encrypt %d 0 R /ID [<%x> <%x>]", enc, id, id)
	d := extract(t, buildPDF(t, p, helv, true, textOps("Secret but open")))
	if got := readAll(t, d); !strings.Contains(got, "Secret but open") {
		t.Errorf("decrypted: %q", got)
	}
	// A file that needs a password.
	p = &pdfB{}
	enc = p.add(fmt.Sprintf("<< /Filter /Standard /V 2 /R 3 /Length 128 /P -4 /O <%x> /U <%x> >>", o, bytes.Repeat([]byte{1}, 32)))
	p.trailer = fmt.Sprintf("/Encrypt %d 0 R /ID [<%x> <%x>]", enc, id, id)
	_, err := Extract(t.Context(), buildPDF(t, p, helv, true, textOps("x")), "x.pdf", "", DefaultLimits())
	if !errors.Is(err, ErrEncrypted) {
		t.Errorf("password: %v", err)
	}
}

func TestPDFLimits(t *testing.T) {
	t.Parallel()
	big := textOps(strings.Repeat("word ", 4000))
	lim := DefaultLimits()
	lim.MaxStream = 1000
	d, err := Extract(t.Context(), buildPDF(t, nil, helv, true, big), "x.pdf", "", lim)
	if err != nil || !d.Partial || !strings.Contains(strings.Join(d.Notes, " "), NoteCapped) {
		t.Errorf("stream cap: %v %v", err, d)
	}
	lim = DefaultLimits()
	lim.MaxUnits = 1
	d, err = Extract(t.Context(), buildPDF(t, nil, helv, false, textOps("one"), textOps("two")), "x.pdf", "", lim)
	if err != nil || d.Units() != 1 || !d.Partial {
		t.Errorf("page cap: %v %+v", err, d)
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := Extract(ctx, buildPDF(t, nil, helv, false, textOps("x")), "x.pdf", "", DefaultLimits()); err == nil {
		t.Log("an expired context still read a tiny file; fine as long as it ends")
	}
	for _, bad := range [][]byte{[]byte("%PDF-1.4 nothing"), []byte("not a pdf"), nil} {
		if _, err := Extract(t.Context(), bad, "x.pdf", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestPDFFilters(t *testing.T) {
	t.Parallel()
	if got := string(unbounded(asciiHex([]byte("48 65 6c6C6f7>"), -1))); got != "Hellop" {
		t.Errorf("hex %q", got)
	}
	if got := string(unbounded(ascii85([]byte("<~87cURD]i,\"Ebo80~>"), -1))); got != "Hello World!" {
		t.Errorf("a85 %q", got)
	}
	if got := string(unbounded(runLength([]byte{2, 'a', 'b', 'c', 254, 'x', 128}, -1))); got != "abcxxx" {
		t.Errorf("rl %q", got)
	}
	// PNG "up" predictor over two rows of 3.
	if got := pngUnpredict([]byte{2, 1, 2, 3, 2, 1, 1, 1}, 3, 1, 8); !bytes.Equal(got, []byte{1, 2, 3, 2, 3, 4}) {
		t.Errorf("png %v", got)
	}
}

func FuzzPDF(f *testing.F) {
	f.Add(buildPDF(f, nil, helv, true, textOps("Hello", "World")))
	f.Add(buildPDF(f, &pdfB{packed: map[int]bool{1: true, 3: true}}, helv, true, textOps("packed")))
	f.Add([]byte("%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj 2 0 obj << /Kids [3 0 R] >> endobj 3 0 obj << /Type /Page /Contents 4 0 R >> endobj 4 0 obj << /Length 9 >> stream\nBT (a) Tj\nendstream endobj"))
	f.Fuzz(func(t *testing.T, data []byte) {
		inTime(t, func(ctx context.Context) {
			lim := DefaultLimits()
			lim.MaxUncompressed = 4 << 20
			d, err := Extract(ctx, data, "x.pdf", "", lim)
			if err == nil {
				_, _ = d.Outline(50)
				_, _ = d.Read(Selection{}, 2000)
				d.Find("a b", 3)
			}
		})
	})
}
