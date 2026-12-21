// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/tar"
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
)

// The exact ends of what the readers of archives, pictures, formulas and
// Office files take.

func TestPageOfDrawingPaths(t *testing.T) {
	t.Parallel()
	if !(unitStat{drawings: drawingPaths}).figure() || (unitStat{drawings: drawingPaths - 1}).figure() {
		t.Error("a drawing starts at drawingPaths paths")
	}
}

func TestShortestPayload(t *testing.T) {
	t.Parallel()
	run := strings.Repeat("aB3", minPayloadRun/3)
	if out, dropped := dropPayloads(run); out != "" || !dropped {
		t.Errorf("%d letters of base64: %q", len(run), out)
	}
	if out, dropped := dropPayloads(run[1:]); out == "" || dropped {
		t.Errorf("%d letters of base64 were dropped", len(run)-1)
	}
}

func TestTestFileInTheRoot(t *testing.T) {
	t.Parallel()
	if !IsTestFile("/test_a.py") {
		t.Error("/test_a.py is a test file")
	}
}

func TestTarEntriesWithoutALimit(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, n := range []string{"a.txt", "b.txt"} {
		if err := w.WriteHeader(&tar.Header{Name: n, Typeflag: tar.TypeReg, Mode: 0o600}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	lim := DefaultLimits()
	for limit, want := range map[int]error{0: nil, 1: ErrTooLarge, 2: nil} {
		lim.MaxEntries = limit
		if es, err := Entries(b.Bytes(), "a.tar", lim); !errors.Is(err, want) || err == nil && len(es) != 2 {
			t.Errorf("a limit of %d: %d entries, %v", limit, len(es), err)
		}
	}
}

// The frame header is found behind markers without a length and empty
// segments, and as the last thing of the data.
func TestJPEGFrameEnds(t *testing.T) {
	t.Parallel()
	head := jpegHeader(0xc0, 30, 20, 0x11)
	soi, rest := head[:2:2], head[2:]
	for name, data := range map[string][]byte{
		"restart markers first": slices.Concat(soi, []byte{0xff, 0xd0, 0xff, 0xd7}, rest),
		"empty comment first":   slices.Concat(soi, []byte{0xff, 0xfe, 0, 2}, rest),
		"nothing after it":      head[:len(head)-2],
	} {
		if _, ok := jpegFrameOf(data); !ok {
			t.Errorf("%s: no frame", name)
		}
	}
	if _, ok := jpegFrameOf(head[:len(head)-3]); ok {
		t.Error("a frame header cut by a byte was read")
	}
}

func TestSmallestBMPHeader(t *testing.T) {
	t.Parallel()
	b := make([]byte, 26)
	copy(b, "BM")
	b[14], b[18], b[20] = 12, 7, 5
	if w, h, ok := bmpSize(b); !ok || w != 7 || h != 5 {
		t.Errorf("an OS/2 header alone: %d × %d, %v", w, h, ok)
	}
	if _, _, ok := bmpSize(b[:25]); ok {
		t.Error("25 bytes are a header")
	}
}

// Pictures at the size limits are decoded (these headers have no data,
// so that fails); those without a pixel never are.
func TestPictureSizeEnds(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"maxPixels":                     {pngHead(50_000, maxPixels/50_000, 8, 0), ErrBroken},
		"a row more":                    {pngHead(50_000, maxPixels/50_000+1, 8, 0), ErrTooLarge},
		"MaxDecodedBytes":               {pngHead(5120, MaxDecodedBytes/8/5120, 16, 6), ErrBroken},
		"MaxDecodedBytes, one row more": {pngHead(5120, MaxDecodedBytes/8/5120+1, 16, 6), ErrTooLarge},
		"no width":                      {[]byte("GIF89a\x00\x00\x01\x00\x00\x00\x00;"), ErrTooLarge},
		"no height":                     {[]byte("GIF89a\x01\x00\x00\x00\x00\x00\x00;"), ErrTooLarge},
	} {
		if _, _, _, _, err := Downscale(tc.data, 10); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	src := image.NewGray(image.Rect(0, 0, 20, 10))
	if got, err := boxScale(func() error { return nil }, src, 20); err != nil || got != image.Image(src) {
		t.Errorf("a picture of just the size asked for was scaled (%v)", err)
	}
}

// Formulas of Office files.

func mathStart(name string) xml.StartElement {
	return xml.StartElement{Name: xml.Name{Space: "m", Local: name}}
}

func TestFormulaCaps(t *testing.T) {
	t.Parallel()
	o := &officeXML{}
	o.token(mathStart("oMath"))
	for range maxMathNodes + 5 {
		o.token(mathStart("r"))
		o.token(xml.EndElement{})
	}
	if got := len(o.stack[0].kids); got != maxMathNodes {
		t.Errorf("%d parts kept, want %d", got, maxMathNodes)
	}
	o = &officeXML{}
	o.token(mathStart("oMath"))
	o.token(mathStart("t"))
	o.token(xml.CharData(strings.Repeat("x", 4096)))
	o.token(xml.CharData("y"))
	if got := o.stack[1].text.Len(); got != 4096 {
		t.Errorf("a text of %d letters kept", got)
	}
	if isMathName(xml.Name{Space: "w", Local: "oMath"}) || !isMathName(xml.Name{Space: "m", Local: "oMath"}) {
		t.Error("the name of a formula")
	}
}

// Every construct counts toward the depth a formula is read to.
func TestFormulaDepth(t *testing.T) {
	t.Parallel()
	node := func(name string, kids ...*mnode) *mnode { return &mnode{name: name, kids: kids} }
	for name, tc := range map[string]struct {
		wrap func(*mnode) *mnode
		per  int
	}{
		"run":      {func(n *mnode) *mnode { return node("r", n) }, 1},
		"fraction": {func(n *mnode) *mnode { return node("f", node("num", n)) }, 2},
		"brackets": {func(n *mnode) *mnode { return node("d", node("e", n)) }, 2},
		"matrix":   {func(n *mnode) *mnode { return node("m", node("mr", node("e", n))) }, 2},
		"lines":    {func(n *mnode) *mnode { return node("eqArr", node("e", n)) }, 2},
	} {
		for levels, want := range map[int]bool{64: true, 66: false, 80: false} {
			n := &mnode{name: "t"}
			n.text.WriteString("x")
			for range levels / tc.per {
				n = tc.wrap(n)
			}
			if got := strings.Contains(renderMath(n), "x"); got != want {
				t.Errorf("%s, %d deep: shown %v, want %v", name, levels, got, want)
			}
		}
	}
	n := &mnode{name: "t"}
	n.text.WriteString("x")
	for range 65 {
		n = node("r", n)
	}
	if got := renderMath(n); got != "" {
		t.Errorf("65 deep: %q", got)
	}
}

func TestRTFGroupDepth(t *testing.T) {
	t.Parallel()
	r := &rtfReader{s: []byte(strings.Repeat("{", maxRTFDepth+1))}
	for range r.s {
		r.step()
	}
	if len(r.stack) != maxRTFDepth || r.over != 1 {
		t.Errorf("%d groups kept, %d over", len(r.stack), r.over)
	}
}

func TestCloseTagAtTheEnd(t *testing.T) {
	t.Parallel()
	if got := indexCloseTag("x</script", "script"); got != 1 {
		t.Errorf("at %d, want 1", got)
	}
}

func TestZipReadAtItsLimits(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("ab", 1<<20)
	lim := DefaultLimits()
	open := func(content string) *archive {
		a, err := openArchive(zipOf(t, "f", content), lim)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := open("")
	a.used = lim.MaxUncompressed
	if _, err := a.read("f"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("an empty entry with no bytes left: %v", err)
	}
	f := open(body).files["f"]
	lim.MaxRatio = int64(f.UncompressedSize64 / f.CompressedSize64) //nolint:gosec // G115: a small ratio.
	if b, err := open(body).read("f"); err != nil || len(b) != len(body) {
		t.Errorf("an entry packed %d times: %d bytes, %v", lim.MaxRatio, len(b), err)
	}
	lim.MaxRatio--
	if _, err := open(body).read("f"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("one packed more than %d times: %v", lim.MaxRatio, err)
	}
}

// A row without cells is no row: the header goes on the next.
func TestSlideTableWithAnEmptyRow(t *testing.T) {
	t.Parallel()
	text := func(row string) string {
		cell := func(s string) string {
			return `<a:tc><a:txBody><a:p><a:r><a:t>` + s + `</a:t></a:r></a:p></a:txBody></a:tc>`
		}
		d := get(t, deck(t, `<p:sld `+pNS+`><p:cSld><p:spTree><p:graphicFrame><a:graphic><a:graphicData><a:tbl>`+row+
			`<a:tr>`+cell("a")+cell("b")+`</a:tr><a:tr>`+cell("c")+cell("d")+`</a:tr></a:tbl></a:graphicData></a:graphic></p:graphicFrame></p:spTree></p:cSld></p:sld>`), "a.pptx")
		return readAll(t, d)
	}
	if with, without := text("<a:tr></a:tr>"), text(""); with != without || !strings.Contains(with, "c | d") {
		t.Errorf("%q, without the empty row %q", with, without)
	}
}

// A slide without a title spends nothing of the line budget on one.
func TestSlideWithoutATitleAtTheLineLimit(t *testing.T) {
	t.Parallel()
	lim := DefaultLimits()
	lim.MaxLines = 1
	data := deck(t, `<p:sld `+pNS+`><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>text</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`)
	d, err := Extract(t.Context(), data, "a.pptx", "", lim)
	if err != nil || len(d.lines) != 1 || d.lines[0].text != "text" {
		t.Errorf("%+v, %v", d, err)
	}
}

func TestSheetStopsInTheMiddle(t *testing.T) {
	t.Parallel()
	g := grid{cols: 1}
	for i := range 5000 {
		g.rows, g.cells = append(g.rows, i+1), append(g.cells, []string{"x"})
	}
	b := newBuilder(cancelAfter(2), KindXlsx, UnitSheet, DefaultLimits())
	b.sheet("S", g)
	if n := len(b.d.lines); n >= 5000 {
		t.Errorf("%d lines after the time was up", n)
	}
}

func TestLastSpreadsheetColumn(t *testing.T) {
	t.Parallel()
	ods := func(empty string) *Doc {
		return get(t, zipOf(t, "content.xml", odfDoc(`<office:spreadsheet><table:table table:name="T"><table:table-row><table:table-cell table:number-columns-repeated="`+empty+
			`"/><table:table-cell><text:p>x</text:p></table:table-cell></table:table-row></table:table></office:spreadsheet>`)), "a.ods")
	}
	if c, err := ods("16383").Cells(1, "XFD1", 0); err != nil || !strings.Contains(c.Text, "x") {
		t.Errorf("column %d: %+v, %v", maxSheetCols, c, err)
	}
	if got := len(ods("16384").sheets[0].rows); got != 0 {
		t.Errorf("a cell past the last column: %d rows", got)
	}
	// 1<<20 in letters, the largest column number that is read at all.
	if col, _, ok := parseCell("BGQCV1"); !ok || col != 1<<20 {
		t.Errorf("column %d, %v", col, ok)
	}
	if _, _, ok := parseCell("BGQCW1"); ok {
		t.Error("a column past the largest was read")
	}
}

func TestPresentationTextBeforeTheSlides(t *testing.T) {
	t.Parallel()
	d := get(t, zipOf(t, "content.xml", odfDoc(`<office:presentation><text:p>before</text:p><draw:page><text:p>on it</text:p></draw:page></office:presentation>`)), "a.odp")
	if len(d.lines) != 1 || d.lines[0].text != "on it" {
		t.Errorf("%+v", d.lines)
	}
}
