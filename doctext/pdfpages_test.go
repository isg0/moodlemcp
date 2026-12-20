// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // test files built with PDF's standard security handler.
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

// subset makes a PDF of some pages with generous caps.
func subset(t testing.TB, data []byte, ranges ...PageRange) (*PageSet, error) {
	t.Helper()
	return PDFPages(t.Context(), data, ranges, 10, 5<<20, DefaultLimits())
}

// mustSubset is subset that must work; it reads the result back.
func mustSubset(t *testing.T, data []byte, ranges ...PageRange) (*PageSet, *Doc) {
	t.Helper()
	ps, err := subset(t, data, ranges...)
	if err != nil {
		t.Fatalf("PDFPages: %v", err)
	}
	return ps, extract(t, ps.Data)
}

func TestPDFPagesKeepsOnlyChosenPages(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, nil, helv, true, textOps("Page one"), textOps("Page two"), textOps("Page three"), textOps("Page four"))
	ps, d := mustSubset(t, data, PageRange{From: 3, To: 3}, PageRange{From: 2, To: 2}, PageRange{From: 3, To: 0})
	if fmt.Sprint(ps.Pages) != "[2 3 4]" || ps.Total != 4 || d.Units() != 3 {
		t.Fatalf("pages %v of %d, units %d", ps.Pages, ps.Total, d.Units())
	}
	got := readAll(t, d)
	if strings.Contains(got, "Page one") || !strings.Contains(got, "Page two") || !strings.Contains(got, "Page four") {
		t.Errorf("text %q", got)
	}
	// The font and image the pages share are copied once.
	if n := bytes.Count(ps.Data, []byte("/BaseFont")); n != 1 {
		t.Errorf("%d fonts", n)
	}
	// Packed objects (an object stream) are copied out of it.
	p := &pdfB{packed: map[int]bool{1: true, 2: true, 3: true}}
	_, d = mustSubset(t, buildPDF(t, p, helv, true, textOps("Packed one"), textOps("Packed two")), PageRange{From: 2, To: 2})
	if got := readAll(t, d); !strings.Contains(got, "Packed two") || strings.Contains(got, "Packed one") {
		t.Errorf("packed %q", got)
	}
}

// hostile is a PDF of two pages that carries everything a subset must
// leave behind.
func hostile(t *testing.T) []byte {
	t.Helper()
	p := &pdfB{}
	cat := p.add("")
	pagesN := p.add("")
	js := p.add("<< /S /JavaScript /JS (app.alert\\(1\\)) >>")
	file := p.stream("/Type /EmbeddedFile", []byte("MZ secret payload"), false)
	spec := p.add(fmt.Sprintf("<< /Type /Filespec /F (x.exe) /EF << /F %d 0 R >> >>", file))
	link := p.add(fmt.Sprintf("<< /Type /Annot /Subtype /Link /Rect [0 0 9 9] /A << /S /URI /URI (http://evil.example) >> /JSA %d 0 R >>", js))
	field := p.add(fmt.Sprintf("<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /AA << /K %d 0 R >> >>", js))
	// A font that hides an action and a way back to the page tree, an
	// image whose dictionary links an action without /Type.
	xmp := p.stream("/Type /Metadata /Subtype /XML", []byte("xmp packet"), false)
	font := p.add(fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding /AA %d 0 R /Extra %d 0 R /Back %d 0 R /Launch << /S /Launch /F (calc.exe) >> /Metadata %d 0 R >>",
		js, js, pagesN, xmp))
	img := p.stream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Metadata %d 0 R /F (outside.bin)", file), []byte{0}, false)
	c1 := p.stream("", []byte(textOps("First page")+"q /Im1 Do Q"), true)
	c2 := p.stream("", []byte(textOps("Second page")), true)
	pg1 := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R /Annots [%d 0 R %d 0 R] /AA << /O %d 0 R >> /Thumb %d 0 R >>",
		pagesN, c1, link, field, js, img))
	pg2 := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, c2))
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R %d 0 R] /Count 2 /MediaBox [0 0 500 700] /Rotate 90 "+
		"/Resources << /Font << /F1 %d 0 R >> /XObject << /Im1 %d 0 R >> >> >>", pg1, pg2, font, img))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /OpenAction %d 0 R /AcroForm << /Fields [%d 0 R] >> "+
		"/Names << /EmbeddedFiles << /Names [(x.exe) %d 0 R] >> /JavaScript << /Names [(a) %d 0 R] >> >> /Outlines << /Count 0 >> >>",
		pagesN, js, field, spec, js))
	return p.bytes(cat)
}

func TestPDFPagesLeavesActiveContentBehind(t *testing.T) {
	t.Parallel()
	data := hostile(t)
	ps, d := mustSubset(t, data, PageRange{From: 1, To: 2})
	if got := readAll(t, d); !strings.Contains(got, "First page") || !strings.Contains(got, "Second page") {
		t.Errorf("text %q", got)
	}
	for _, bad := range []string{"JavaScript", "/JS", "app.alert", "EmbeddedFile", "/EF", "MZ secret", "/Annots", "/AA", "/URI",
		"evil", "/Launch", "calc", "/OpenAction", "/AcroForm", "/Outlines", "/Names", "/Metadata", "/Thumb", "outside", "/Filespec", "xmp packet"} {
		if bytes.Contains(ps.Data, []byte(bad)) {
			t.Errorf("subset carries %q:\n%s", bad, ps.Data)
		}
	}
	// The inherited size, rotation and resources stay; the image is used.
	for _, want := range []string{"/MediaBox [0 0 500 700]", "/Rotate 90", "/Subtype /Image", "/BaseFont /Helvetica"} {
		if !bytes.Contains(ps.Data, []byte(want)) && !bytes.Contains(ps.Data, []byte(strings.ReplaceAll(want, " ", ""))) {
			t.Errorf("subset lacks %q", want)
		}
	}
	// Page 2 does not use the image: it is not copied.
	ps, _ = mustSubset(t, data, PageRange{From: 2, To: 2})
	if bytes.Contains(ps.Data, []byte("/Image")) {
		t.Error("unused image copied")
	}
}

func TestPDFPagesHostileStructure(t *testing.T) {
	t.Parallel()
	// A form XObject that draws itself, a parent chain in a cycle, a
	// missing content stream and a missing font.
	p := &pdfB{}
	cat := p.add("")
	pagesN := p.add("")
	form := p.add("")
	p.set(form, fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 9 9] /Resources << /XObject << /X1 %d 0 R >> >> /Length 6 >>\nstream\n/X1 Do\nendstream", form))
	c := p.stream("", []byte("/X1 Do "+textOps("Loop page")), false)
	node := p.add("")
	p.set(node, fmt.Sprintf("<< /Type /Pages /Parent %d 0 R /Kids [] >>", node))
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents [%d 0 R 999 0 R] /Resources << /XObject << /X1 %d 0 R >> /Font << /F1 998 0 R >> >> >>",
		node, c, form))
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	ps, d := mustSubset(t, p.bytes(cat), PageRange{From: 1, To: 1})
	if d.Units() != 1 || bytes.Count(ps.Data, []byte("/Subtype /Form")) != 1 {
		t.Errorf("units %d:\n%s", d.Units(), ps.Data)
	}
	if !bytes.Contains(ps.Data, []byte("/MediaBox [0 0 612 792]")) {
		t.Error("no default page size")
	}
	// A stream with a crypt filter is not copied; a stray keyword is null.
	p = &pdfB{}
	cat = p.add("")
	pagesN = p.add("")
	cs := p.stream("/Filter /Crypt", []byte("x"), false)
	pg = p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R /CropBox [0 0 foo 1] >>", pagesN, cs))
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	ps, err := subset(t, p.bytes(cat), PageRange{From: 1, To: 1})
	if err != nil || bytes.Contains(ps.Data, []byte("Crypt")) || bytes.Contains(ps.Data, []byte("/Contents")) {
		t.Errorf("crypt filter: %v\n%s", err, ps.Data)
	}
}

func TestPDFPagesLimits(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, nil, helv, true, textOps("a"), textOps("b"), textOps("c"))
	ctx := t.Context()
	cases := []struct {
		ranges   []PageRange
		maxPages int
		maxBytes int
		want     error
	}{
		{[]PageRange{{4, 4}}, 10, 1 << 20, ErrRange},
		{[]PageRange{{0, 1}}, 10, 1 << 20, ErrRange},
		{[]PageRange{{2, 1}}, 10, 1 << 20, ErrRange},
		{nil, 10, 1 << 20, ErrRange},
		{[]PageRange{{1, 0}}, 2, 1 << 20, ErrManyPages},
		{[]PageRange{{1, 1}, {2, 2}, {3, 3}}, 2, 1 << 20, ErrManyPages},
		{[]PageRange{{1, 1}}, 10, 100, ErrPagesTooLarge},
	}
	for _, c := range cases {
		if _, err := PDFPages(ctx, data, c.ranges, c.maxPages, c.maxBytes, DefaultLimits()); !errors.Is(err, c.want) {
			t.Errorf("%v: %v, want %v", c.ranges, err, c.want)
		}
	}
	// A big stream stops the copy before the file is written.
	big := buildPDF(t, nil, helv, false, textOps(strings.Repeat("word ", 4000)))
	if _, err := PDFPages(ctx, big, []PageRange{{1, 1}}, 10, 10_000, DefaultLimits()); !errors.Is(err, ErrPagesTooLarge) {
		t.Errorf("big stream: %v", err)
	}
	for _, bad := range [][]byte{nil, []byte("not a pdf"), []byte("%PDF-1.4 nothing"), []byte("%PDF-1.4\n1 0 obj << /Type /Font >> endobj")} {
		if _, err := subset(t, bad, PageRange{1, 1}); !errors.Is(err, ErrBroken) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := PDFPages(canceled, data, []PageRange{{1, 1}}, 10, 1<<20, DefaultLimits()); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	// The object cap of text extraction holds here too: a file past it
	// keeps only what was read.
	lim := DefaultLimits()
	lim.MaxObjects = 3
	if _, err := PDFPages(ctx, data, []PageRange{{1, 1}}, 10, 1<<20, lim); err == nil {
		t.Log("a capped file still gave a page")
	}
	// A content stream past the unpacking budget is copied as it is,
	// with all of the page's resources.
	lim = DefaultLimits()
	lim.MaxStream = 10
	ps, err := PDFPages(ctx, buildPDF(t, nil, helv, true, textOps("budget")), []PageRange{{1, 1}}, 10, 1<<20, lim)
	if err != nil || !bytes.Contains(ps.Data, []byte("/Image")) {
		t.Errorf("budget: %v", err)
	}
}

func TestPDFPagesEncrypted(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"r2", "r4rc4", "r4meta", "r6"} {
		data, err := os.ReadFile("testdata/qpdf-" + name + ".pdf") //nolint:gosec // G304: a fixed test file.
		if err != nil {
			t.Fatal(err)
		}
		ps, d := mustSubset(t, data, PageRange{1, 1})
		if got := readAll(t, d); !strings.Contains(got, "Locked text in a real file") {
			t.Errorf("%s: %q", name, got)
		}
		if bytes.Contains(ps.Data, []byte("/Encrypt")) {
			t.Errorf("%s: still encrypted", name)
		}
	}
	p := &pdfB{}
	enc := p.add("<< /Filter /Standard /V 2 /R 3 /Length 128 /P -4 /O <00> /U <01> >>")
	p.trailer = fmt.Sprintf("/Encrypt %d 0 R /ID [<00> <00>]", enc)
	if _, err := subset(t, buildPDF(t, p, helv, true, textOps("x")), PageRange{1, 1}); !errors.Is(err, ErrEncrypted) {
		t.Errorf("password: %v", err)
	}
}

func TestPDFPagesWriter(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	writeObj(&b, []any{pname("a b#/("), math.NaN(), 1.5, true, pkeyword("x"), pstring{0, 0xff}, pdict{"K": nil}}, 0)
	if got := b.String(); got != "[/a#20b#23#2F#28 0 1.5 true null <00ff> <</K null>>]" {
		t.Errorf("got %s", got)
	}
	b.Reset()
	var deep any = int64(1)
	for range maxDepth + 5 {
		deep = []any{deep}
	}
	writeObj(&b, deep, 0)
	if !bytes.Contains(b.Bytes(), []byte("null")) {
		t.Error("depth not bounded")
	}
	w := &subsetWriter{f: &pdfFile{objs: map[int64]any{}}}
	if w.conv(deep, pref{}, 0) == nil || w.conv(struct{}{}, pref{}, 0) != nil {
		t.Error("conv")
	}
	if pad10(42) != "0000000042" {
		t.Error("pad10")
	}
}

func FuzzPDFPages(f *testing.F) {
	f.Add(buildPDF(f, nil, helv, true, textOps("Hello"), textOps("World")))
	f.Add(buildPDF(f, &pdfB{packed: map[int]bool{1: true, 3: true}}, helv, true, textOps("packed")))
	f.Add([]byte("%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj 2 0 obj << /Kids [3 0 R] /Parent 2 0 R >> endobj 3 0 obj << /Type /Page /Parent 2 0 R /Resources 3 0 R /Contents 4 0 R >> endobj 4 0 obj << /Length 9 >> stream\nBT (a) Tj\nendstream endobj"))
	f.Fuzz(func(t *testing.T, data []byte) {
		inTime(t, func(ctx context.Context) {
			lim := DefaultLimits()
			lim.MaxUncompressed = 4 << 20
			ps, err := PDFPages(ctx, data, []PageRange{{1, 3}}, 10, 1<<20, lim)
			if err != nil {
				return
			}
			if len(ps.Data) > 1<<20 {
				t.Fatalf("%d bytes", len(ps.Data))
			}
			if _, err := Extract(ctx, ps.Data, "x.pdf", "", lim); err != nil && ctx.Err() == nil {
				t.Fatalf("the subset does not read back: %v\n%s", err, ps.Data)
			}
		})
	})
}

// PDFPageCount counts the pages of the page tree, packed or not; a file
// that is no PDF or has no pages has no count.
func TestPDFPageCount(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for _, c := range []struct {
		data []byte
		want int
	}{
		{buildPDF(t, nil, helv, true, textOps("a"), textOps("b"), textOps("c")), 3},
		{buildPDF(t, &pdfB{packed: map[int]bool{1: true, 2: true}}, helv, true, textOps("one")), 1},
	} {
		if n, err := PDFPageCount(ctx, c.data, DefaultLimits()); err != nil || n != c.want {
			t.Errorf("count %d %v, want %d", n, err, c.want)
		}
	}
	for _, bad := range [][]byte{nil, []byte("not a pdf"), []byte("%PDF-1.4\n1 0 obj << /Type /Font >> endobj")} {
		if n, err := PDFPageCount(ctx, bad, DefaultLimits()); !errors.Is(err, ErrBroken) || n != 0 {
			t.Errorf("%q: %d %v", bad, n, err)
		}
	}
}

// Resources given by reference keep what the content names: the page's
// own fonts and their non-resource entries (/ProcSet) stay, a font the
// content never names is left behind, and so is an embedded file or a
// stream behind a crypt filter even when the content names it (a hostile
// file that names its payload as a resource still does not ship it).
func TestPDFPagesResourcesByReference(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	cat := p.add("")
	pagesN := p.add("")
	font := p.add(helv)
	unused := p.add("<< /Type /Font /Subtype /Type1 /BaseFont /Courier-Unused >>")
	payload := p.stream("/Type /EmbeddedFile", []byte("MZ payload one"), false)
	crypted := p.stream("/Subtype /Image /Filter [/FlateDecode /Crypt]", []byte("MZ payload two"), false)
	fonts := p.add(fmt.Sprintf("<< /F1 %d 0 R /F2 %d 0 R >>", font, unused))
	res := p.add(fmt.Sprintf("<< /ProcSet [/PDF /Text] /Font %d 0 R /XObject << /P1 %d 0 R /P2 %d 0 R /P3 %d 0 R >> >>",
		fonts, payload, crypted, payload))
	c := p.stream("", []byte(textOps("Referenced resources")+"/P1 Do /P2 Do /P3 Do"), false)
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R /Resources %d 0 R >>", pagesN, c, res))
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	ps, d := mustSubset(t, p.bytes(cat), PageRange{From: 1, To: 1})
	if got := readAll(t, d); !strings.Contains(got, "Referenced resources") {
		t.Errorf("text %q", got)
	}
	if !bytes.Contains(ps.Data, []byte("/ProcSet")) || !bytes.Contains(ps.Data, []byte("/Helvetica")) {
		t.Errorf("used resources lost:\n%s", ps.Data)
	}
	for _, bad := range []string{"Courier-Unused", "MZ payload", "EmbeddedFile", "Crypt"} {
		if bytes.Contains(ps.Data, []byte(bad)) {
			t.Errorf("subset carries %q:\n%s", bad, ps.Data)
		}
	}
}

// An encrypted file that opens without a password gives a subset with
// its strings in the clear: the new file has no /Encrypt, so a string
// copied still encrypted would read as garbage.
func TestPDFPagesDecryptsStrings(t *testing.T) {
	t.Parallel()
	id := []byte("0123456789abcdef")
	o := bytes.Repeat([]byte{7}, 32)
	key := fileKey(3, 16, o, -4, id, true)
	h := md5.New() //nolint:gosec // PDF's standard security handler, as in TestPDFEncryptedEmptyPassword.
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
	// buildPDF makes the font object 3; its extra string is encrypted with
	// that object's key.
	secret := rc4XOR(objKey(key, 3), []byte("Plain note"))
	p := &pdfB{crypt: key}
	buildPDF(t, p, fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding /Note <%x> >>", secret),
		true, textOps("Secret but open"))
	enc := p.add(fmt.Sprintf("<< /Filter /Standard /V 2 /R 3 /Length 128 /P -4 /O <%x> /U <%x> >>", o, u))
	p.trailer = fmt.Sprintf("/Encrypt %d 0 R /ID [<%x> <%x>]", enc, id, id)
	ps, d := mustSubset(t, p.bytes(1), PageRange{From: 1, To: 1})
	if got := readAll(t, d); !strings.Contains(got, "Secret but open") {
		t.Errorf("text %q", got)
	}
	if !bytes.Contains(ps.Data, []byte(fmt.Sprintf("<%x>", "Plain note"))) {
		t.Errorf("string not decrypted:\n%s", ps.Data)
	}
}

// The size cap holds for the whole file, the cross-reference table and
// trailer included: a cap that the objects fit but the table does not is
// refused, never a file cut short.
func TestPDFPagesSizeCapCountsTheTrailer(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, nil, helv, true, textOps("Trailer counts"))
	ps, err := subset(t, data, PageRange{From: 1, To: 1})
	if err != nil {
		t.Fatal(err)
	}
	xref := bytes.LastIndex(ps.Data, []byte("xref\n"))
	if xref < 0 {
		t.Fatalf("no xref:\n%s", ps.Data)
	}
	if _, err := PDFPages(t.Context(), data, []PageRange{{1, 1}}, 10, xref, DefaultLimits()); !errors.Is(err, ErrPagesTooLarge) {
		t.Errorf("cap at the table: %v", err)
	}
	if got, err := PDFPages(t.Context(), data, []PageRange{{1, 1}}, 10, len(ps.Data), DefaultLimits()); err != nil || !bytes.Equal(got.Data, ps.Data) {
		t.Errorf("cap at the exact size: %v", err)
	}
}

// A deadline that passes at any point of the work gives the context's
// error or a complete subset, never a file cut short: the check is
// asked once more per run until one run finishes.
func TestPDFPagesDeadlineAnywhere(t *testing.T) {
	t.Parallel()
	p := &pdfB{packed: map[int]bool{1: true, 3: true}}
	data := buildPDF(t, p, helv, true, textOps("Deadline one"), textOps("Deadline two"))
	done := false
	for n := int64(0); n < 200 && !done; n++ {
		ps, err := PDFPages(cancelAfter(n), data, []PageRange{{1, 2}}, 10, 1<<20, DefaultLimits())
		switch {
		case errors.Is(err, context.Canceled):
		case err != nil:
			t.Fatalf("after %d checks: %v", n, err)
		default:
			done = true
			if got := readAll(t, extract(t, ps.Data)); !strings.Contains(got, "Deadline one") || !strings.Contains(got, "Deadline two") {
				t.Errorf("after %d checks: %q", n, got)
			}
		}
	}
	if !done {
		t.Error("no run finished")
	}
}

// A page without /Parent still gets the resources its page tree gave it
// on the way down: a broken back link must not cost the page its fonts.
func TestPDFPagesInheritsWithoutParent(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	cat := p.add("")
	pagesN := p.add("")
	font := p.add(helv)
	c := p.stream("", []byte(textOps("Orphan page")), false)
	pg := p.add(fmt.Sprintf("<< /Type /Page /Contents %d 0 R >>", c))
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 /Resources << /Font << /F1 %d 0 R >> >> >>", pg, font))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	ps, d := mustSubset(t, p.bytes(cat), PageRange{From: 1, To: 1})
	if got := readAll(t, d); !strings.Contains(got, "Orphan page") || !bytes.Contains(ps.Data, []byte("/Helvetica")) {
		t.Errorf("text %q:\n%s", got, ps.Data)
	}
}
