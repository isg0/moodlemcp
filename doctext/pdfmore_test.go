// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"compress/lzw"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5" //nolint:gosec // test files built with PDF's standard security handler.
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The lexer reads every object kind PDF has: names with #xx escapes,
// literal strings with escapes and nested parentheses, hex strings,
// numbers, booleans, null, arrays, dictionaries and references.
func TestPDFLexerObjects(t *testing.T) {
	t.Parallel()
	src := "% a comment\n/A#20B#2 (a\\nb\\r\\t\\b\\f\\(c\\)\\\\\\101\\12x\\\r\ny\\\nz\\q (in) out) <41 42 4> " +
		"[1 2.5 -.5 +3 true false null] << /K /V 7 /D << /X 1 >> > >> 5 0 R 1.2.3 ] {"
	l := &lexer{b: []byte(src)}
	want := []any{
		pname("A B#2"),
		pstring("a\nb\r\t\b\f(c)\\A\nxyzq (in) out"),
		pstring("AB@"),
		[]any{int64(1), 2.5, -0.5, int64(3), true, false, nil},
		pdict{"K": pname("V"), "D": pdict{"X": int64(1)}},
		pref{n: 5, g: 0},
		pkeyword("1.2.3"),
		pkeyword("]"),
		pkeyword("{"),
	}
	for i, w := range want {
		v, ok := l.object(0)
		if !ok || !reflect.DeepEqual(v, w) {
			t.Errorf("object %d: %#v %v, want %#v", i, v, ok, w)
		}
	}
	if _, ok := l.object(0); ok {
		t.Error("an object past the end")
	}
	// Cut short: each kind reports it.
	for _, bad := range []string{"(open", "(a\\", "<41", "[1 2", "<< /K", "<< /K /V", "[ (x"} {
		if _, ok := (&lexer{b: []byte(bad)}).object(0); ok {
			t.Errorf("%q read whole", bad)
		}
	}
	if v, _ := (&lexer{b: []byte("[[[[[[[[1]]]]]]]]")}).object(maxDepth - 2); v != nil && fmt.Sprint(v) == "[[[[[[[[1]]]]]]]]" {
		t.Error("depth not capped")
	}
	if n, kind := number([]byte("-")); kind != 0 || n != 0 {
		t.Error("a sign alone is a number")
	}
	if _, kind := number([]byte("99999999999999999999")); kind != 0 {
		t.Error("an overflowing integer is a number")
	}
	if unescapeName([]byte("a#zz#4")) != "a#zz#4" {
		t.Error("bad escapes changed")
	}
}

// Streams pass through filter chains: hex, ASCII85, run length, LZW and
// Flate with the PNG predictors; an unsupported filter or predictor 2
// leaves the text out with a note.
func TestPDFFilterChains(t *testing.T) {
	t.Parallel()
	text := textOps("Filtered text")
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write([]byte(text))
	_ = zw.Close()
	var lz bytes.Buffer
	lw := lzw.NewWriter(&lz, lzw.MSB, 8)
	_, _ = lw.Write([]byte(text))
	_ = lw.Close()
	// PNG "sub" rows of width 4 over the text.
	var png []byte
	for i := 0; i < len(text); i += 4 {
		row := []byte(text[i:min(i+4, len(text))])
		for len(row) < 4 {
			row = append(row, ' ')
		}
		png = append(png, 1)
		prev := byte(0)
		for _, c := range row {
			png = append(png, c-prev)
			prev = c
		}
	}
	var zp bytes.Buffer
	zw = zlib.NewWriter(&zp)
	_, _ = zw.Write(png)
	_ = zw.Close()
	for name, c := range map[string]struct {
		dict string
		data []byte
	}{
		"hex then flate": {"/Filter [/AHx /Fl]", []byte(fmt.Sprintf("%x>", z.Bytes()))},
		"ascii85":        {"/Filter /A85", ascii85Encode([]byte(text))},
		"run length":     {"/Filter /RunLengthDecode", append(append([]byte{byte(len(text) - 1)}, text...), 128)}, //nolint:gosec // G115: a test stream shorter than 128 bytes.
		"lzw":            {"/Filter /LZWDecode", lz.Bytes()},
		"predictor":      {"/Filter /FlateDecode /DecodeParms << /Predictor 12 /Columns 4 >>", zp.Bytes()},
		"raw deflate":    {"/Filter /FlateDecode", rawDeflate(t, []byte(text))},
	} {
		d := extract(t, streamPDF(c.dict, c.data))
		if got := readAll(t, d); !strings.Contains(got, "Filtered text") {
			t.Errorf("%s: %q", name, got)
		}
	}
	for name, dict := range map[string]string{
		"dct":            "/Filter /DCTDecode",
		"early change":   "/Filter /LZWDecode /DecodeParms << /EarlyChange 0 >>",
		"tiff predictor": "/Filter /FlateDecode /DecodeParms << /Predictor 2 >>",
	} {
		data := []byte(text)
		if strings.Contains(dict, "Flate") {
			data = z.Bytes()
		}
		d, err := Extract(t.Context(), streamPDF(dict, data), "x.pdf", "", DefaultLimits())
		if err != nil || !strings.Contains(strings.Join(d.Notes, " "), NoteFilter) {
			t.Errorf("%s: %v %v", name, err, d)
		}
	}
	// Broken flate data: the stream is left out, the file is broken.
	d, err := Extract(t.Context(), streamPDF("/Filter /FlateDecode", []byte("not deflate")), "x.pdf", "", DefaultLimits())
	if err != nil || !d.Partial {
		t.Errorf("broken flate: %v %+v", err, d)
	}
	// The PNG predictors average and Paeth.
	if got := pngUnpredict([]byte{3, 2, 4, 3, 4, 2, 2}, 3, 1, 8); !bytes.Equal(got, []byte{2, 5, 5, 4, 7, 7}) {
		t.Errorf("average/paeth %v", got)
	}
	if got := pngUnpredict([]byte{1, 2}, 1<<22, 1, 8); !bytes.Equal(got, []byte{1, 2}) {
		t.Errorf("huge row %v", got)
	}
	if got := string(unbounded(ascii85([]byte("<~z!!~>"), -1))); got != "\x00\x00\x00\x00\x00" {
		t.Errorf("a85 z %q", got)
	}
	if got := unbounded(runLength([]byte{1, 'a'}, -1)); string(got) != "a" {
		t.Errorf("rl short %q", got)
	}
}

// ascii85Encode is the Adobe ASCII85 form of b.
func ascii85Encode(b []byte) []byte {
	out := []byte("<~")
	for i := 0; i < len(b); i += 4 {
		var g [4]byte
		n := copy(g[:], b[i:])
		v := uint32(g[0])<<24 | uint32(g[1])<<16 | uint32(g[2])<<8 | uint32(g[3])
		var c [5]byte
		for k := 4; k >= 0; k-- {
			c[k] = byte(v%85) + '!'
			v /= 85
		}
		out = append(out, c[:n+1]...)
	}
	return append(out, "~>"...)
}

func rawDeflate(t *testing.T, b []byte) []byte {
	t.Helper()
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return z.Bytes()[2:] // without the zlib header
}

// streamPDF is a one-page PDF whose content stream has dict and data.
func streamPDF(dict string, data []byte) []byte {
	p := &pdfB{}
	cat := p.add("")
	pages := p.add("")
	font := p.add(helv)
	cs := p.add(fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data))
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents [%d 0 R] /Resources << /Font << /F1 %d 0 R >> >> >>", pages, cs, font))
	p.set(pages, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pages))
	return p.bytes(cat)
}

// The text operators: positioning (Tm, TD), the quote operators, TJ word
// gaps, form XObjects (with their own resources, recursion stopped) and
// inline images (skipped, counted).
func TestPDFTextOperators(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	cat := p.add("")
	pages := p.add("")
	font := p.add(helv)
	form := p.stream("/Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << /Font << /F2 3 0 R >> >>",
		[]byte("BT /F2 10 Tf 1 0 0 1 72 300 Tm (Inside the form) Tj ET"), true)
	self := p.add("")
	p.set(self, "<< /Type /XObject /Subtype /Form /Length 30 >>\nstream\nBT (Loop) Tj ET /Fm2 Do q Q    \nendstream")
	content := "BT /F1 12 Tf 0.5 Tc 1 Tw 100 Tz 1 0 0 1 72 700 Tm (First line) Tj 0 -20 TD (Second line) Tj T* " +
		"(Third line) ' 2 0.1 (Fourth line) \" [(Wo) -300 (rd) 20 (s)] TJ ET\n" +
		"/Fm1 Do /Fm2 Do /Nope Do BI /W 1 /H 1 /CS /G /BPC 8 ID \x00EI\x01 EI Q\nBT /F1 12 Tf 72 100 Td (After image) Tj ET"
	cs := p.stream("", []byte(content), false)
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> "+
		"/XObject << /Fm1 %d 0 R /Fm2 %d 0 R >> >> >>", pages, cs, font, form, self))
	p.set(pages, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pages))
	d := extract(t, p.bytes(cat))
	got := readAll(t, d)
	for _, want := range []string{"First line", "Second line", "Third line", "Fourth line", "Wo rds", "Inside the form", "Loop", "After image"} {
		if !strings.Contains(got, want) {
			t.Errorf("text lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "Loop") > maxFormDepth+1 {
		t.Errorf("recursion not stopped: %d", strings.Count(got, "Loop"))
	}
	if d.units[0].images != 1 {
		t.Errorf("images %d", d.units[0].images)
	}
	// An inline image without its end, and one without ID.
	for _, c := range []string{"BI /W 1 ID \x00\x00", "BI /W 1"} {
		if _, err := Extract(t.Context(), buildPDF(t, nil, helv, false, "BT (x) Tj ET "+c), "x.pdf", "", DefaultLimits()); err != nil {
			t.Errorf("%q: %v", c, err)
		}
	}
}

// Fonts: a base encoding with Differences (glyph names, uniXXXX, uXXXX,
// suffixed names, code names of TeX's T1 encoding), MacRoman, TrueType's
// WinAnsi default, Type3 font matrices, TeX's OT1 fonts, CID fonts with
// widths in both forms and a ToUnicode map with ranges.
func TestPDFFontEncodings(t *testing.T) {
	t.Parallel()
	diff := "<< /Type /Font /Subtype /Type1 /BaseFont /X /Encoding << /BaseEncoding /MacRomanEncoding " +
		"/Differences [65 /Adieresis /uni00DF /u1F600 /a.alt 70 /a228 /nonexistentglyph] >> >>"
	d := extract(t, buildPDF(t, nil, diff, false, "BT /F1 12 Tf 72 700 Td (ABCDF\x8a) Tj ET"))
	// F names a code that is not its own (a228 at 70): unknown, left out.
	if got := readAll(t, d); !strings.Contains(got, "Äß😀aä") {
		t.Errorf("differences: %q", got)
	}
	tt := "<< /Type /Font /Subtype /TrueType /BaseFont /Arial /FirstChar 32 /LastChar 33 /Widths [250 300] >>"
	if got := readAll(t, extract(t, buildPDF(t, nil, tt, false, "BT /F1 12 Tf 72 700 Td (Gr\xfc\xdfe) Tj ET"))); !strings.Contains(got, "Grüße") {
		t.Errorf("truetype: %q", got)
	}
	t3 := "<< /Type /Font /Subtype /Type3 /FontMatrix [0.01 0 0 0.01 0 0] /Encoding << /Differences [228 /a228 255 /a255 27 /a27 21 /a21] >> >>"
	if got := readAll(t, extract(t, buildPDF(t, nil, t3, false, "BT /F1 12 Tf 72 700 Td (\xe4\xff\x1b\x15) Tj ET"))); !strings.Contains(got, "äßff–") {
		t.Errorf("type3: %q", got)
	}
	ot1 := "<< /Type /Font /Subtype /Type1 /BaseFont /ABCDEF+CMR10 >>"
	if got := readAll(t, extract(t, buildPDF(t, nil, ot1, false, "BT /F1 12 Tf 72 700 Td (Text) Tj ET"))); !strings.Contains(got, "Text") {
		t.Errorf("ot1: %q", got)
	}
	cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap 1 begincodespacerange <0000> <FFFF> endcodespacerange " +
		"2 beginbfrange <0001> <0003> <0041> <0010> <0011> [<00E4> <00DF>] <0020> <0010> <0041> endbfrange " +
		"1 beginbfchar <0005> <0020> endbfchar endcmap"
	p := &pdfB{}
	tu := p.stream("", []byte(cmap), true)
	cid := fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /F /Encoding /UniJIS-UCS2-H /DescendantFonts [<< /Subtype /CIDFontType2 "+
		"/DW 500 /W [1 [600 700] 3 3 800 9] >>] /ToUnicode %d 0 R >>", tu)
	if got := readAll(t, extract(t, buildPDF(t, p, cid, false, "BT /F1 12 Tf 72 700 Td <000100020003000500100011> Tj ET"))); !strings.Contains(got, "ABC äß") {
		t.Errorf("cid: %q", got)
	}
	for c, want := range map[int]rune{0x10: '“', 0x11: '”', 0x16: '—', '\'': '’', '`': '‘', 0x7f: '-', 0xd7: 'Œ', 0xf7: 'œ', 0x01: 0} {
		if got := t1Rune(c); got != want {
			t.Errorf("t1 %#x: %q", c, got)
		}
	}
	if utf16BE([]byte{'x'}) != "x" || glyphRune("uniZZZZ") != 0 || glyphRune("u12") != 0 {
		t.Error("utf16BE or glyph names")
	}
}

// encPDF is a one-page PDF whose content stream is encrypted by enc; the
// encryption dictionary is encDict.
func encPDF(encDict, trailer string, enc func(n int, data []byte) []byte) []byte {
	p := &pdfB{}
	cat := p.add("")
	pages := p.add("")
	font := p.add(helv)
	data := enc(4, []byte(textOps("Locked text")))
	cs := p.add(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(data), data))
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> >>", pages, cs, font))
	ed := p.add(encDict)
	p.set(pages, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pages))
	p.trailer = fmt.Sprintf("/Encrypt %d 0 R %s", ed, trailer)
	return p.bytes(cat)
}

// aesEncrypt is AES-CBC with the IV in front and PKCS#7 padding.
func aesEncrypt(key, data []byte) []byte {
	block, _ := aes.NewCipher(key)
	pad := 16 - len(data)%16
	data = append(append([]byte{}, data...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	iv := []byte("0123456789abcdef")
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data) //nolint:gosec // G407: a fixed IV makes the test file reproducible.
	return append(append([]byte{}, iv...), out...)
}

// Encrypted files that open with the empty password: AES-128 (R4,
// AESV2), AES-256 (R5 and R6, AESV3), an Identity crypt filter; other
// security handlers and missing dictionaries are refused.
func TestPDFEncryptionAES(t *testing.T) {
	t.Parallel()
	id := []byte("0123456789abcdef")
	o := bytes.Repeat([]byte{9}, 32)
	key := fileKey(4, 16, o, -4, id, true)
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
	r4 := fmt.Sprintf("<< /Filter /Standard /V 4 /R 4 /Length 128 /P -4 /O <%x> /U <%x> /CF << /StdCF << /CFM /AESV2 >> >> "+
		"/StmF /StdCF /StrF /StdCF >>", o, u)
	data := encPDF(r4, fmt.Sprintf("/ID [<%x> <%x>]", id, id), func(n int, b []byte) []byte {
		hh := md5.New() //nolint:gosec // see the import.
		hh.Write(key)
		hh.Write([]byte{byte(n), 0, 0, 0, 0, 's', 'A', 'l', 'T'}) //nolint:gosec // G115: XOR with a round number below 20.
		return aesEncrypt(hh.Sum(nil), b)
	})
	if got := readAll(t, extract(t, data)); !strings.Contains(got, "Locked text") {
		t.Errorf("aes-128: %q", got)
	}
	for _, r := range []int{5, 6} {
		fk := bytes.Repeat([]byte{0x42}, 32)
		vs, ks := []byte("valsalt1"), []byte("keysalt1")
		uu := append(append(hashV5(r, nil, vs, nil), vs...), ks...)
		block, _ := aes.NewCipher(hashV5(r, nil, ks, nil))
		ue := make([]byte, 32)
		cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(ue, fk) //nolint:gosec // G407: the UE key is encrypted with a zero IV, as PDF requires.
		dict := fmt.Sprintf("<< /Filter /Standard /V 5 /R %d /Length 256 /P -4 /O <%x> /U <%x> /UE <%x> /OE <%x> "+
			"/CF << /StdCF << /CFM /AESV3 >> >> /StmF /StdCF /StrF /StdCF >>", r, bytes.Repeat([]byte{1}, 48), uu, ue, ue)
		data := encPDF(dict, "", func(_ int, b []byte) []byte { return aesEncrypt(fk, b) })
		if got := readAll(t, extract(t, data)); !strings.Contains(got, "Locked text") {
			t.Errorf("aes-256 r%d: %q", r, got)
		}
		// A U that does not match: a password is needed.
		bad := strings.Replace(dict, fmt.Sprintf("/U <%x>", uu), fmt.Sprintf("/U <%x>", bytes.Repeat([]byte{3}, 48)), 1)
		if _, err := Extract(t.Context(), encPDF(bad, "", func(_ int, b []byte) []byte { return b }), "x.pdf", "", DefaultLimits()); !errors.Is(err, ErrEncrypted) {
			t.Errorf("r%d password: %v", r, err)
		}
	}
	// An Identity stream filter: the stream is not encrypted.
	ident := fmt.Sprintf("<< /Filter /Standard /V 4 /R 4 /Length 128 /P -4 /O <%x> /U <%x> /StmF /Identity /StrF /Identity >>", o, u)
	if got := readAll(t, extract(t, encPDF(ident, fmt.Sprintf("/ID [<%x> <%x>]", id, id), func(_ int, b []byte) []byte { return b }))); !strings.Contains(got, "Locked text") {
		t.Errorf("identity: %q", got)
	}
	for _, dict := range []string{"<< /Filter /Adobe.PubSec /V 4 >>", "42"} {
		if _, err := Extract(t.Context(), encPDF(dict, "", func(_ int, b []byte) []byte { return b }), "x.pdf", "", DefaultLimits()); !errors.Is(err, ErrEncrypted) {
			t.Errorf("%s: %v", dict, err)
		}
	}
	if aesCBC(make([]byte, 16), []byte("short")) != nil || aesCBC([]byte("bad key"), make([]byte, 32)) != nil {
		t.Error("aesCBC accepts bad input")
	}
	if _, ok := userKeyV5(6, nil, nil); ok {
		t.Error("userKeyV5 accepts short keys")
	}
}

// Damaged structure: a page tree without a catalog's pages, an object
// stream with a bad header, a stream whose Length is wrong or missing
// its end, and bookmarks through a named destination in the catalog's
// Dests and a page index.
func TestPDFDamagedStructure(t *testing.T) {
	t.Parallel()
	raw := "%PDF-1.4\n1 0 obj << /Type /Page /Contents 2 0 R /Resources << /Font << /F1 3 0 R >> >> >> endobj\n" +
		"2 0 obj << /Length 999 >> stream\nBT /F1 12 Tf 72 700 Td (Orphan page) Tj ET\nendstream endobj\n" +
		"3 0 obj " + helv + " endobj\n" +
		"4 0 obj << /Type /ObjStm /N 5 /First 9999 /Length 3 >> stream\nabc\nendstream endobj\n" +
		"5 0 obj << /Length 4 >> stream\nno end"
	d, err := Extract(t.Context(), []byte(raw), "x.pdf", "", DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, d); !strings.Contains(got, "Orphan page") || !d.Partial {
		t.Errorf("orphan: %q partial %v", got, d.Partial)
	}
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("One"), textOps("Two"))
	o1 := p.add("")
	b1 := p.add("")
	b2 := p.add("")
	p.set(o1, fmt.Sprintf("<< /First %d 0 R >>", b1))
	p.set(b1, fmt.Sprintf("<< /Title (By name) /Dest /two /Next %d 0 R >>", b2))
	p.set(b2, fmt.Sprintf("<< /Title (By index) /Dest [0 /Fit] /Next %d 0 R >>", b1))
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages 2 0 R /Outlines %d 0 R /Dests << /two << /D [8 0 R /Fit] >> >> >>", o1))
	d = extract(t, p.bytes(1))
	if got := outlineOf(d); !strings.Contains(got, "By name@2") || !strings.Contains(got, "By index@1") {
		t.Errorf("bookmarks %q", got)
	}
	if textString([]byte("\xef\xbb\xbfutf-8 ü")) != "utf-8 ü" {
		t.Error("textString utf-8")
	}
}
