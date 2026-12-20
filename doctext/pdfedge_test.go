// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// scanned is a pdfFile after the object scan of data.
func scanned(data string, lim Limits) *pdfFile {
	f := &pdfFile{objs: map[int64]any{}, lim: lim, ctx: context.Background()}
	_ = f.scanObjects([]byte(data))
	return f
}

func zlibOf(b []byte) []byte {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_, _ = w.Write(b)
	_ = w.Close()
	return z.Bytes()
}

// A file whose catalog, page tree, font, page and bookmarks live only in
// an object stream reads whole: the catalog is the first object of the
// stream (offset 0) and the bookmarks need the trailer's /Root.
func TestPDFObjectStreamHoldsTheStructure(t *testing.T) {
	t.Parallel()
	p := &pdfB{packed: map[int]bool{}}
	buildPDF(t, p, helv, false, textOps("Packed page"))
	o1 := p.add("")
	b1 := p.add("<< /Title (Packed mark) /Dest [6 0 R /Fit] >>")
	p.set(o1, fmt.Sprintf("<< /First %d 0 R >>", b1))
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages 2 0 R /Outlines %d 0 R >>", o1))
	for _, n := range []int{1, 2, 3, 6, o1, b1} {
		p.packed[n] = true
	}
	d := extract(t, p.bytes(1))
	if got := readAll(t, d); !strings.Contains(got, "Packed page") {
		t.Errorf("text %q", got)
	}
	if d.Partial || len(d.Notes) > 0 {
		t.Errorf("partial %v notes %q", d.Partial, d.Notes)
	}
	if got := outlineOf(d); !strings.Contains(got, "Packed mark") {
		t.Errorf("outline %q", got)
	}
}

// An object stream whose header names an offset past its data reads the
// objects it can.
func TestPDFObjectStreamOffsetPastTheEnd(t *testing.T) {
	t.Parallel()
	head := "7 0 8 99999 "
	body := "<< /K (seven) >>\n"
	data := zlibOf([]byte(head + body))
	raw := fmt.Sprintf("%%PDF-1.5\n1 0 obj\n<< /Type /ObjStm /N 2 /First %d /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n",
		len(head), len(data), data)
	f := scanned(raw, DefaultLimits())
	f.loadObjectStreams()
	d, ok := f.objs[7].(pdict)
	if !ok || string(d["K"].(pstring)) != "seven" {
		t.Errorf("object 7: %#v", f.objs[7])
	}
	if _, ok := f.objs[8]; ok {
		t.Errorf("object 8 read from past the end: %#v", f.objs[8])
	}
}

// MaxObjects caps the objects read, both in the file and in object
// streams; 0 is no cap.
func TestPDFMaxObjects(t *testing.T) {
	t.Parallel()
	// Two pages: 8 objects, the second page last.
	plain := buildPDF(t, nil, helv, false, textOps("One"), textOps("Two"))
	p := &pdfB{packed: map[int]bool{1: true, 2: true, 3: true, 6: true, 8: true}}
	packed := buildPDF(t, p, helv, false, textOps("One"), textOps("Two")) // 4 direct, 5 packed
	for _, tc := range []struct {
		name   string
		data   []byte
		max    int
		capped bool
	}{
		{"plain exact", plain, 8, false},
		{"plain over", plain, 7, true},
		{"plain no cap", plain, 0, false},
		{"packed exact", packed, 9, false},
		{"packed over", packed, 8, true},
		{"packed no cap", packed, 0, false},
	} {
		lim := DefaultLimits()
		lim.MaxObjects = tc.max
		d, err := Extract(t.Context(), tc.data, "x.pdf", "", lim)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if hasNote(d, NoteCapped) != tc.capped || d.Partial != tc.capped {
			t.Errorf("%s: notes %q partial %v", tc.name, d.Notes, d.Partial)
		}
	}
}

// Object headers: "N G obj" needs a delimiter on both sides; a file cut
// right after a header, or one that starts with a header, does not
// panic; object numbers have up to ten digits.
func TestPDFObjectHeaders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src  string
		want []int64
	}{
		{"%PDF-1.4\n1 0 obj", nil},
		{"3 0 objx 5 endobj", nil},
		{"3 0 obj 5 endobj", []int64{3}},
		{"foo7 0 obj 5 endobj", nil},
		{"endobj7 0 obj 5 endobj", nil},
		{"(x)7 0 obj 5 endobj", []int64{7}},
		{"x 1 0 objective 5 endobj", nil},
		{"x 1234567890 0 obj 5 endobj", []int64{1234567890}},
		{"x 123456789 0 obj 5 endobj", []int64{123456789}},
		{"x 12345678901 0 obj 5 endobj", nil},
	} {
		f := scanned(tc.src, DefaultLimits())
		var got []int64
		for n := range f.objs {
			got = append(got, n)
		}
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%q: objects %v, want %v", tc.src, got, tc.want)
		}
	}
	// A last object without endobj reads fine and is not damage.
	data := buildPDF(t, nil, helv, false, textOps("Last"))
	i := bytes.LastIndex(data, []byte("endobj"))
	data = append(data[:i:i], data[i+len("endobj"):]...)
	d := extract(t, data)
	if got := readAll(t, d); !strings.Contains(got, "Last") || d.Partial {
		t.Errorf("no last endobj: %q partial %v notes %q", got, d.Partial, d.Notes)
	}
}

// Stream data: the EOL after "stream" (LF or CR LF), a direct /Length
// that ends at endstream (kept byte for byte), the endstream fallback,
// and files cut off inside a stream.
func TestPDFStreamData(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src string
		length    any
		raw       string
		end       int // -1: len(src)
	}{
		{"lf", "stream\nabc\nendstream", int64(3), "abc", -1},
		{"crlf", "stream\r\nabc\r\nendstream", int64(3), "abc", -1},
		{"length keeps endstream bytes", "stream\nab endstream cd\nendstream", int64(15), "ab endstream cd", -1},
		{"length keeps newlines", "stream\nab\n\n\nendstream", int64(4), "ab\n\n", -1},
		{"no length", "stream\nabc\r\nendstream 9 0 obj", nil, "abc", len("stream\nabc\r\nendstream")},
		{"empty, indirect length", "stream\nendstream\nendobj 9 0 obj", pref{3, 0}, "", len("stream\nendstream")},
		{"cut after stream", "stream", nil, "", -1},
		{"cut after CR", "stream\r", nil, "", -1},
		{"length to the end", "stream\nno end", int64(6), "no end", -1},
		{"length then spaces", "stream\nno end  ", int64(6), "no end  ", -1},
	} {
		d := pdict{}
		if tc.length != nil {
			d["Length"] = tc.length
		}
		raw, end := streamData([]byte(tc.src), len("stream"), d)
		want := tc.end
		if want < 0 {
			want = len(tc.src)
		}
		if string(raw) != tc.raw || end != want {
			t.Errorf("%s: %q end %d, want %q end %d", tc.name, raw, end, tc.raw, want)
		}
	}
	// Text inside a stream without a usable /Length that looks like an
	// object does not define one.
	src := "%PDF-1.4\n3 0 obj 42 endobj\n4 0 obj << /Length 5 0 R >> stream\n3 0 obj 99 endobj\nendstream\nendobj\n"
	if got := scanned(src, DefaultLimits()).objs[3]; got != int64(42) {
		t.Errorf("object 3 is %#v", got)
	}
	// A Flate content stream written with CR LF after "stream" reads.
	p := &pdfB{}
	data := buildPDF(t, p, helv, true, textOps("Windows line ends"))
	data = bytes.ReplaceAll(data, []byte(">>\nstream\n"), []byte(">>\nstream\r\n"))
	d := extract(t, data)
	if got := readAll(t, d); !strings.Contains(got, "Windows line ends") || d.Partial {
		t.Errorf("crlf: %q notes %q", got, d.Notes)
	}
}

// A cross-reference stream is a trailer: its /Root leads to the
// bookmarks; other streams are not.
func TestPDFXRefStreamTrailer(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("Xref"))
	o1 := p.add("")
	b1 := p.add("<< /Title (Xref mark) /Dest [6 0 R /Fit] >>")
	p.set(o1, fmt.Sprintf("<< /First %d 0 R >>", b1))
	p.set(1, fmt.Sprintf("<< /Pages 2 0 R /Outlines %d 0 R >>", o1))
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	for i, o := range p.objs {
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	fmt.Fprintf(&b, "%d 0 obj\n<< /Type /XRef /Root 1 0 R /Size 9 /Length 0 >>\nstream\n\nendstream\nendobj\n", len(p.objs)+1)
	// A later ordinary stream with a /Root of its own changes nothing.
	fmt.Fprintf(&b, "%d 0 obj\n<< /Root 99 0 R /Length 0 >>\nstream\n\nendstream\nendobj\n", len(p.objs)+2)
	d := extract(t, b.Bytes())
	if got := outlineOf(d); !strings.Contains(got, "Xref mark") {
		t.Errorf("outline %q", got)
	}
}

// The unpacking limits: 0 is no limit; a stream that unpacks to exactly
// MaxStream bytes fits, one byte more is capped.
func TestPDFStreamLimits(t *testing.T) {
	t.Parallel()
	content := textOps("Compressed text")
	data := buildPDF(t, nil, helv, true, content)
	for _, tc := range []struct {
		name      string
		stream    int64
		total     int64
		capped    bool
		wantsText bool
	}{
		{"no stream limit", 0, 96 << 20, false, true},
		{"no total limit", 32 << 20, 0, false, true},
		{"exact", int64(len(content)), 96 << 20, false, true},
		{"one short", int64(len(content) - 1), 96 << 20, true, false},
	} {
		lim := DefaultLimits()
		lim.MaxStream, lim.MaxUncompressed = tc.stream, tc.total
		d, err := Extract(t.Context(), data, "x.pdf", "", lim)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		got := readAll(t, d)
		if strings.Contains(got, "Compressed text") != tc.wantsText || hasNote(d, NoteCapped) != tc.capped {
			t.Errorf("%s: %q notes %q", tc.name, got, d.Notes)
		}
	}
}

// Broken Flate data: nothing unpacked is damage; a stream cut short keeps
// what it unpacked; an empty stream is fine.
func TestPDFFlateDamage(t *testing.T) {
	t.Parallel()
	var long strings.Builder
	long.WriteString(textOps("Kept before the cut"))
	for i := range 20000 {
		fmt.Fprintf(&long, "%% filler %d\n", i*7919%100003)
	}
	full := zlibOf([]byte(long.String()))
	for _, tc := range []struct {
		name   string
		data   []byte
		text   string
		broken bool
	}{
		{"garbage", []byte("this is not flate at all"), "", true},
		{"cut short", full[:len(full)/2], "Kept before the cut", false},
		{"empty", zlibOf(nil), "", false},
	} {
		d := extract(t, streamPDF("/Filter /FlateDecode", tc.data))
		got := readAll(t, d)
		if hasNote(d, NoteBroken) != tc.broken || tc.text != "" && !strings.Contains(got, tc.text) {
			t.Errorf("%s: %q notes %q", tc.name, got, d.Notes)
		}
	}
}

// The simple filters at their limits: output of exactly the limit fits, a
// limit of 0 (budget spent) refuses any output, a negative one is none.
func TestPDFFilterLimits(t *testing.T) {
	t.Parallel()
	type filt func([]byte, int64) ([]byte, bool)
	lit := make([]byte, 0, 640)
	for range 5 {
		lit = append(lit, 119)
		lit = append(lit, bytes.Repeat([]byte("x"), 120)...)
	}
	for _, tc := range []struct {
		name  string
		fn    filt
		in    string
		limit int64
		out   string
		fit   bool
	}{
		{"hex exact", asciiHex, "414243>", 3, "ABC", true},
		{"hex odd exact", asciiHex, "4142 4>", 3, "AB@", true},
		{"hex over", asciiHex, "414243>", 2, "AB", false},
		{"hex spent", asciiHex, "41>", 0, "", false},
		{"a85 hello", ascii85, "<~87cURDZ~>", -1, "Hello", true},
		{"a85 hello exact", ascii85, "<~87cURDZ~>", 5, "Hello", true},
		{"a85 hello over", ascii85, "<~87cURDZ~>", 4, "Hell", false},
		{"a85 z spent", ascii85, "z~>", 0, "", false},
		{"rl repeat exact", runLength, "\x81a\x80", 128, strings.Repeat("a", 128), true},
		{"rl repeat over", runLength, "\x81a\x80", 127, "", false},
		{"rl spent", runLength, "\x81a", 0, "", false},
		{"rl repeat without byte", runLength, "\x81", -1, "", true},
		{"rl literals", runLength, string(lit), 1024, strings.Repeat("x", 600), true},
		// The last half byte of an odd hex string, a full ASCII85 group and
		// a literal run are each refused past the limit; spaces inside
		// ASCII85 data are skipped.
		{"hex odd over", asciiHex, "4142 4>", 2, "AB", false},
		{"a85 group over", ascii85, "<~87cURDZ~>", 3, "", false},
		{"a85 spaces", ascii85, "<~87c UR\nDZ~>", -1, "Hello", true},
		{"rl literal over", runLength, "\x02abc", 2, "", false},
	} {
		out, fit := tc.fn([]byte(tc.in), tc.limit)
		if string(out) != tc.out || fit != tc.fit {
			t.Errorf("%s: %q %v, want %q %v", tc.name, out, fit, tc.out, tc.fit)
		}
	}
	// Once MaxUncompressed is spent, a RunLength bomb is capped.
	f := &pdfFile{objs: map[int64]any{}, lim: Limits{MaxUncompressed: 10}, ctx: t.Context(), used: 10}
	if out, err := f.filter("RunLengthDecode", nil, []byte{0x81, 'a', 0x81, 'b'}); !errors.Is(err, errCapped) || out != nil {
		t.Errorf("spent budget: %q %v", out, err)
	}
	// So is a Flate stream: nothing is unpacked once the budget is spent.
	if out, err := f.filter("FlateDecode", nil, zlibOf([]byte("abc"))); !errors.Is(err, errCapped) || out != nil {
		t.Errorf("spent budget, flate: %q %v", out, err)
	}
}

// Filter chains: up to maxFilters filters run, one more is refused.
func TestPDFFilterChainLength(t *testing.T) {
	t.Parallel()
	f := &pdfFile{objs: map[int64]any{}, lim: DefaultLimits(), ctx: t.Context()}
	enc := []byte("Hi")
	for range maxFilters {
		enc = []byte(fmt.Sprintf("%x>", enc))
	}
	chain := func(n int) []any {
		var a []any
		for range n {
			a = append(a, pname("AHx"))
		}
		return a
	}
	if out, err := f.decode(&pstream{dict: pdict{"Filter": chain(maxFilters)}, raw: enc}); err != nil || string(out) != "Hi" {
		t.Errorf("%d filters: %q %v", maxFilters, out, err)
	}
	if _, err := f.decode(&pstream{dict: pdict{"Filter": chain(maxFilters + 1)}, raw: enc}); !errors.Is(err, errCapped) {
		t.Errorf("%d filters: %v", maxFilters+1, err)
	}
}

// PNG predictors after Flate: /Predictor 10 and up undo the row tags;
// Average and Paeth use the row above; more colors than one make wider
// pixels; a last row one byte short is not decoded.
func TestPDFPNGPredictors(t *testing.T) {
	t.Parallel()
	f := &pdfFile{objs: map[int64]any{}, lim: DefaultLimits(), ctx: t.Context()}
	out, err := f.filter("FlateDecode", pdict{"Predictor": int64(10), "Columns": int64(3)}, zlibOf([]byte{0, 'a', 'b', 'c', 0, 'd', 'e', 'f'}))
	if err != nil || string(out) != "abcdef" {
		t.Errorf("predictor 10: %q %v", out, err)
	}
	for _, tc := range []struct {
		name              string
		data              []byte
		cols, colors, bpc int
		want              []byte
	}{
		{"average", []byte{0, 10, 20, 3, 1, 2}, 2, 1, 8, []byte{10, 20, 6, 15}}, // 1+10/2, 2+(6+20)/2
		{"paeth picks c", []byte{0, 15, 20, 4, 251, 0}, 2, 1, 8, []byte{15, 20, 10, 15}},
		{"three colors", []byte{1, 1, 2, 3, 1, 1, 1}, 2, 3, 8, []byte{1, 2, 3, 2, 3, 4}},
		{"short last row", []byte{2, 1, 2, 3, 2, 1}, 3, 1, 8, []byte{1, 2, 3}},
	} {
		if got := pngUnpredict(tc.data, tc.cols, tc.colors, tc.bpc); !bytes.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct{ a, b, c, want byte }{
		{10, 20, 15, 15}, // pc smallest
		{8, 11, 10, 8},   // pa == pc < pb: a
		{11, 8, 10, 8},   // pb == pc < pa: b
		{10, 20, 0, 20},
	} {
		if got := paeth(tc.a, tc.b, tc.c); got != tc.want {
			t.Errorf("paeth(%d, %d, %d) = %d, want %d", tc.a, tc.b, tc.c, got, tc.want)
		}
	}
}

// A text string that is only a byte order mark is empty.
func TestPDFTextStringBOMOnly(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"\xfe\xff", "\xef\xbb\xbf"} {
		if got := textString([]byte(s)); got != "" {
			t.Errorf("%q: %q", s, got)
		}
	}
}

// A context canceled during the trailer scan, the object scan or the
// object streams stops the reader there.
func TestPDFScanStopsOnLateCancel(t *testing.T) {
	t.Parallel()
	const n = 3 * scanCheck
	var trailers, objects strings.Builder
	trailers.WriteString("%PDF-1.4\n1 0 obj 1 endobj\n")
	objects.WriteString("%PDF-1.4\ntrailer << /Size 9 >>\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&trailers, "trailer << /Size %d >>\n", i)
		fmt.Fprintf(&objects, "%d 0 obj %d endobj\n", i, i)
	}
	for name, data := range map[string]string{"trailers": trailers.String(), "objects": objects.String()} {
		f := &pdfFile{objs: map[int64]any{}, lim: DefaultLimits(), ctx: cancelAfter(2)}
		if err := f.scanObjects([]byte(data)); err == nil {
			t.Errorf("%s: no error", name)
		}
		if len(f.objs) >= scanCheck+1 {
			t.Errorf("%s: read %d objects after the cancel", name, len(f.objs))
		}
	}
	// An object stream of n objects: the context is asked before the
	// stream, by the filter and then every scanCheck objects.
	var head, body strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&head, "%d %d ", i, body.Len())
		body.WriteString("7 ")
	}
	packed := zlibOf([]byte(head.String() + body.String()))
	raw := fmt.Sprintf("%%PDF-1.5\n%d 0 obj\n<< /Type /ObjStm /N %d /First %d /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n",
		n+1, n, head.Len(), len(packed), packed)
	f := scanned(raw, DefaultLimits())
	f.ctx = cancelAfter(3)
	f.loadObjectStreams()
	if len(f.objs) < 2 || len(f.objs) > scanCheck+1 {
		t.Errorf("object stream: %d objects", len(f.objs))
	}
}

// Damaged object framing still reads: a file that lost every "endobj"
// keeps its objects (each read up to where it parses), two objects that
// share one "endobj" are both read, and "obj" fragments that are no
// object header (letters glued to the numbers) are skipped.
func TestPDFDamagedObjectFraming(t *testing.T) {
	t.Parallel()
	data := buildPDF(t, nil, helv, false, textOps("Lost keywords"))
	if got := readAll(t, extract(t, bytes.ReplaceAll(data, []byte("endobj"), nil))); !strings.Contains(got, "Lost keywords") {
		t.Errorf("no endobj: %q", got)
	}
	f := scanned("%PDF-1.4\n3 0 obj 42\n4 0 obj (four) endobj\n5x0 obj (junk) endobj 6 0x obj (junk) endobj\n", DefaultLimits())
	if f.objs[3] != int64(42) || string(f.objs[4].(pstring)) != "four" {
		t.Errorf("shared endobj: %#v", f.objs)
	}
	if len(f.objs) != 2 {
		t.Errorf("junk headers read as objects: %#v", f.objs)
	}
}

// An object stream whose header lists fewer pairs than its /N claims, or
// a pair that is no pair of numbers, reads the pairs before the damage
// and stops there: it never reads offsets out of the object data.
func TestPDFObjectStreamShortHeader(t *testing.T) {
	t.Parallel()
	head := "7 0 (eight) 9 "
	body := "<< /K (seven) >>\n"
	data := zlibOf([]byte(head + body))
	raw := fmt.Sprintf("%%PDF-1.5\n1 0 obj\n<< /Type /ObjStm /N 3 /First %d /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n",
		len(head), len(data), data)
	f := scanned(raw, DefaultLimits())
	f.loadObjectStreams()
	if d, ok := f.objs[7].(pdict); !ok || string(d["K"].(pstring)) != "seven" {
		t.Errorf("object 7: %#v", f.objs[7])
	}
	if len(f.objs) != 2 {
		t.Errorf("objects after the damage: %#v", f.objs)
	}
}

// A reference that points to itself, or a chain of references longer
// than any real file uses, resolves to nothing and ends: a hostile file
// cannot make the reader loop.
func TestPDFReferenceLoops(t *testing.T) {
	t.Parallel()
	f := scanned("%PDF-1.4\n1 0 obj 1 0 R endobj\n2 0 obj 3 0 R endobj\n3 0 obj 2 0 R endobj\n4 0 obj 5 0 R endobj\n5 0 obj (end) endobj\n", DefaultLimits())
	for _, n := range []int64{1, 2} {
		if v := f.resolve(pref{n: n}); v != nil {
			t.Errorf("loop %d resolves to %#v", n, v)
		}
	}
	if v, ok := f.resolve(pref{n: 4}).(pstring); !ok || string(v) != "end" {
		t.Errorf("short chain: %#v", v)
	}
	// A catalog whose /Pages is such a loop: the page is still found by
	// its type.
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("Found by type"))
	loop := p.add("")
	p.set(loop, fmt.Sprintf("%d 0 R", loop))
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", loop))
	if got := readAll(t, extract(t, p.bytes(1))); !strings.Contains(got, "Found by type") {
		t.Errorf("pages loop: %q", got)
	}
}

// Filter parameters given as an array (one per filter, null for none),
// and a media box that is no box of numbers, still read the page.
func TestPDFParmsArrayAndBadMediaBox(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("x"))
	// Objects: catalog 1, pages 2, font 3, image 4, content 5, page 6.
	z := zlibOf([]byte(textOps("Parms as array")))
	p.set(5, fmt.Sprintf("<< /Filter [/FlateDecode] /DecodeParms [null] /Length %d >>\nstream\n%s\nendstream", len(z), z))
	p.set(6, "<< /Type /Page /Parent 2 0 R /Contents 5 0 R /MediaBox [0 0 /Wide (tall)] >>")
	d := extract(t, p.bytes(1))
	if got := readAll(t, d); !strings.Contains(got, "Parms as array") {
		t.Errorf("text %q", got)
	}
}
