// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"
)

func rtfText(t *testing.T, src string) (string, *Doc) {
	t.Helper()
	d, err := Extract(t.Context(), []byte(src), "a.rtf", "", DefaultLimits())
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	return readAll(t, d), d
}

// RTF cut off anywhere reads what came before; control words take
// letters of both cases (z and Z too) up to 32, parameters up to 11
// characters; \u without a number is nothing; \u0 and \u65535 are
// characters whose fallback is skipped; surrogate pairs join.
func TestRTFEdges(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		`{\rtf1 a}}b`:                    "ab",
		`{\rtf1 a\`:                      "a",
		`{\rtf1 a\par`:                   "a",
		`{\rtf1 a\par1`:                  "a",
		`{\rtf1 a\'e`:                    "ae",
		`{\rtf1 a\'e9`:                   "aé",
		`{\rtf1 \viewzk2 \Abc\viewZz x}`: "x",
		`{\rtf1 \` + strings.Repeat("a", 32) + `Q x}`: "Q x",
		`{\rtf1 \li123456789012 x}`:                   "2 x",
		`{\rtf1 a\u b}`:                               "ab",
		`{\rtf1 a\u0?b}`:                              "ab",
		`{\rtf1 a\u65535?b}`:                          "a\uffffb",
		`{\rtf1 \u-10179?\u-9216?}`:                   "🐀",
	} {
		if got, _ := rtfText(t, src); got != want+"\n" {
			t.Errorf("%q: %q, want %q", src, got, want)
		}
	}
	// Outline level 9 is body text.
	if _, d := rtfText(t, `{\rtf1 \outlinelevel9 Body\par \pard\outlinelevel0 Head\par}`); outlineOf(d) != "1:Head@2-2" {
		t.Errorf("outline %q", outlineOf(d))
	}
	// Groups nested past the depth cap inside a skipped destination: the
	// destination stays skipped to its end.
	deep := `{\rtf1 {\*\fonttbl ` + strings.Repeat("{", maxRTFDepth+50) + "x" + strings.Repeat("}", maxRTFDepth+50) +
		` hidden font text} visible\par}`
	if got, _ := rtfText(t, deep); got != "visible\n" {
		t.Errorf("deep: %q", got)
	}
	// A deadline during a long RTF stops it with a note.
	long := `{\rtf1 ` + strings.Repeat("x", 3*8192) + `END\par}`
	d, err := Extract(cancelAfter(1), []byte(long), "a.rtf", "", DefaultLimits())
	if err != nil || !hasNote(d, NoteTimeout) || strings.Contains(readAll(t, d), "END") {
		t.Errorf("deadline: %v %q", err, d.Notes)
	}
}

// A deadline in a long text, Markdown, HTML or SVG file stops it with a
// note after the first stretch.
func TestTextReadersStopOnDeadline(t *testing.T) {
	t.Parallel()
	lines := strings.Repeat("line\n", 3*4096) + "END\n"
	for name, data := range map[string]string{
		"a.txt":  lines,
		"a.md":   lines,
		"a.html": strings.Repeat("<p>x</p>", 3*4096) + "<p>END</p>",
	} {
		d, err := Extract(cancelAfter(1), []byte(data), name, "", DefaultLimits())
		if err != nil || !hasNote(d, NoteTimeout) || strings.Contains(readAll(t, d), "END") {
			t.Errorf("%s: %v %q", name, err, d.Notes)
		}
	}
}

// Text formats: a Markdown title without a line break, code without a
// license header, indented declarations, HTML edge cases.
func TestTextFormatEdges(t *testing.T) {
	t.Parallel()
	if d := get(t, []byte("Title"), "a.md"); readAll(t, d) != "Title\n" {
		t.Errorf("markdown %q", readAll(t, d))
	}
	d := get(t, []byte("package a\n\nfunc F() {}\n"), "a.go")
	if strings.Contains(readAll(t, d), "license header") || len(d.Removed) > 0 {
		t.Errorf("no license: %q %q", readAll(t, d), d.Removed)
	}
	if d := get(t, []byte("// a\n// b\n// c"), "c.go"); readAll(t, d) != "// a\n// b\n// c\n" {
		t.Errorf("all comments: %q", readAll(t, d))
	}
	for name, want := range map[string]string{
		"A.java": "1:class A {@1-1 | 1:public class Inner {@2-4",
		"a.pyw":  "1:class A:@1-2 | 2:def m(self):@2-2",
		"a.kts":  "1:class A {@1-3 | 2:fun m() {}@2-3",
	} {
		src := map[string]string{
			"A.java": "class A {\n    public class Inner {\n    }\n}\n",
			"a.pyw":  "class A:\n    def m(self):\n",
			"a.kts":  "class A {\n    fun m() {}\n}\n",
		}[name]
		if got := outlineOf(get(t, []byte(src), name)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	for in, want := range map[string]string{
		"<script></script><p>after</p>":        "after",
		"<style></style><p>after</p>":          "after",
		"<p>a<b>b</b>c</p>":                    "abc",
		"<pre>x</pre><p>a   b</p>":             "x\na b",
		"<table><tr><th>A</th><th>B</th></tr>": "A B",
	} {
		if got := HTMLText(in); got != want {
			t.Errorf("HTMLText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := outlineOf(get(t, []byte("<h6>Six</h6><p>text</p>"), "a.html")); got != "6:Six@1-2" {
		t.Errorf("h6: %q", got)
	}
}

// Markers: 0 is all of them, a limit caps them.
func TestMarkersLimit(t *testing.T) {
	t.Parallel()
	d := get(t, []byte("// TODO one\nx\n// TODO two\n// FIXME three\n"), "a.go")
	if n := len(d.Markers(0)); n != 3 {
		t.Errorf("all: %d", n)
	}
	if m := d.Markers(2); len(m) != 2 || m[1].Line != 3 {
		t.Errorf("2: %+v", m)
	}
	if m := d.Markers(1); len(m) != 1 {
		t.Errorf("1: %+v", m)
	}
}

// SVG: the title is the heading; a drawing without text reads; one that
// breaks after some text keeps it; one broken before is ErrBroken. The
// source view keeps the markup up to a break.
func TestSVGEdges(t *testing.T) {
	t.Parallel()
	d, err := Extract(t.Context(), []byte(`<svg><title>Plan</title><desc>About it</desc><text>Label</text></svg>`), "a.svg", "", DefaultLimits())
	if err != nil || outlineOf(d) != "1:Plan@1-3" {
		t.Errorf("title: %v %q", err, outlineOf(d))
	}
	if _, err := Extract(t.Context(), []byte(`<svg/>`), "a.svg", "", DefaultLimits()); err != nil {
		t.Errorf("empty: %v", err)
	}
	d, err = Extract(t.Context(), []byte(`<svg><text>t</text><<`), "b.svg", "", DefaultLimits())
	if err != nil || !strings.Contains(readAll(t, d), "t") {
		t.Errorf("broken after text: %v", err)
	}
	if _, err := Extract(t.Context(), []byte(`<<<`), "c.svg", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("broken: %v", err)
	}
	d, err = SVGSource(t.Context(), []byte(`<svg><g id="a"><<`), DefaultLimits())
	if err != nil || !strings.Contains(readAll(t, d), `<g id="a"`) || !hasNote(d, NoteBroken) {
		t.Errorf("source broken: %v", err)
	}
	if _, err := SVGSource(t.Context(), []byte(`<<<`), DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("source broken first: %v", err)
	}
}

// A gzip file: MaxStream 0 is no cap; content of exactly MaxStream bytes
// reads whole, one byte more is too large. A tar archive: exactly
// MaxEntries entries list, one more is too large; an entry of exactly
// MaxStream bytes reads whole.
func TestArchiveLimitEdges(t *testing.T) {
	t.Parallel()
	content := "Hallo Welt, the whole text\n"
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(content))
	_ = zw.Close()
	for _, tc := range []struct {
		max int64
		ok  bool
	}{{0, true}, {int64(len(content)), true}, {int64(len(content) - 1), false}} {
		lim := DefaultLimits()
		lim.MaxStream = tc.max
		d, err := ExtractEntry(t.Context(), gz.Bytes(), "n.txt.gz", "n.txt", lim)
		if tc.ok && (err != nil || readAll(t, d) != content) {
			t.Errorf("gz max %d: %v", tc.max, err)
		}
		if !tc.ok && !errors.Is(err, ErrTooLarge) {
			t.Errorf("gz max %d: %v", tc.max, err)
		}
	}
	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	for i := range 3 {
		_ = tw.WriteHeader(&tar.Header{Name: fmt.Sprintf("f%d.txt", i), Mode: 0o600, Size: int64(len(content)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(content))
	}
	_ = tw.Close()
	lim := DefaultLimits()
	lim.MaxEntries = 3
	if es, err := Entries(tb.Bytes(), "a.tar", lim); err != nil || len(es) != 3 {
		t.Errorf("3 entries: %d %v", len(es), err)
	}
	lim.MaxEntries = 2
	if _, err := Entries(tb.Bytes(), "a.tar", lim); !errors.Is(err, ErrTooLarge) {
		t.Errorf("2 entries: %v", err)
	}
	lim = DefaultLimits()
	lim.MaxStream = int64(len(content))
	if d, err := ExtractEntry(t.Context(), tb.Bytes(), "a.tar", "f2.txt", lim); err != nil || readAll(t, d) != content {
		t.Errorf("tar entry at the cap: %v", err)
	}
	lim.MaxStream--
	if _, err := ExtractEntry(t.Context(), tb.Bytes(), "a.tar", "f2.txt", lim); !errors.Is(err, ErrTooLarge) {
		t.Errorf("tar entry over the cap: %v", err)
	}
}

// The box filter averages each block of source pixels, from the image's
// own origin; maxSide 0 keeps the size.
func TestBoxScalePixels(t *testing.T) {
	t.Parallel()
	src := image.NewNRGBA(image.Rect(0, 0, 6, 6))
	for y := range 6 {
		for x := range 6 {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(10 * x), G: uint8(10 * y), B: uint8(x + y), A: 255})
		}
	}
	sub := src.SubImage(image.Rect(1, 1, 5, 5))
	out, err := boxScale(func() error { return nil }, sub, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := map[[2]int]color.NRGBA{
		{0, 0}: {15, 15, 3, 255}, {1, 0}: {35, 15, 5, 255},
		{0, 1}: {15, 35, 5, 255}, {1, 1}: {35, 35, 7, 255},
	}
	if out.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatalf("bounds %v", out.Bounds())
	}
	for p, c := range want {
		if got := color.NRGBAModel.Convert(out.At(p[0], p[1])).(color.NRGBA); got != c {
			t.Errorf("pixel %v: %v, want %v", p, got, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, src)
	if _, _, w, h, err := Downscale(buf.Bytes(), 0); err != nil || w != 6 || h != 6 {
		t.Errorf("maxSide 0: %dx%d %v", w, h, err)
	}
}

// PDF pages: MaxUnits caps them (0 is none, exactly the count is no cap);
// a page without /Type is a page; without a usable page tree the pages
// in object order still take the bookmarks; a bookmark without a target
// is left out; an odd name tree and a hyphen at the end of a page do no
// harm.
func TestPDFPageEdges(t *testing.T) {
	t.Parallel()
	three := buildPDF(t, nil, helv, false, textOps("One"), textOps("Two"), textOps("Three"))
	for _, tc := range []struct {
		max, units int
		capped     bool
	}{{0, 3, false}, {3, 3, false}, {2, 2, true}} {
		lim := DefaultLimits()
		lim.MaxUnits = tc.max
		d, err := Extract(t.Context(), three, "a.pdf", "", lim)
		if err != nil || d.Units() != tc.units || hasNote(d, NoteCapped) != tc.capped {
			t.Errorf("max %d: %v units %d notes %q", tc.max, err, d.Units(), d.Notes)
		}
	}
	untyped := bytes.Replace(buildPDF(t, nil, helv, false, textOps("Untyped page")), []byte("<< /Type /Page /Parent"), []byte("<< /Parent"), 1)
	if got := readAll(t, extract(t, untyped)); !strings.Contains(got, "Untyped page") {
		t.Errorf("untyped: %q", got)
	}
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("First"), textOps("Second"))
	o1, b1, b2, b3 := p.add(""), p.add(""), p.add(""), p.add("")
	p.set(o1, fmt.Sprintf("<< /First %d 0 R >>", b1))
	p.set(b1, fmt.Sprintf("<< /Title (To second) /Dest [8 0 R /Fit] /Next %d 0 R >>", b2))
	p.set(b2, fmt.Sprintf("<< /Title (No target) /Next %d 0 R >>", b3))
	p.set(b3, "<< /Title (Named) /Dest (b) >>")
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages 99 0 R /Outlines %d 0 R /Names << /Dests << /Names [(a) [6 0 R /Fit] (b)] >> >> >>", o1))
	d := extract(t, p.bytes(1))
	if got := outlineOf(d); got != "1:First@1-1 | 1:To second@2-2" {
		t.Errorf("object order: %q", got)
	}
	for in, want := range map[string]string{
		"ab Lösun-":           "ab Lösun-",
		"Lösun-\ngen finden":  "Lösungen\nfinden",
		"Lösun-\nGen":         "Lösun-\nGen",
		"a Lösun-\ngen\nnext": "a Lösungen\nnext",
	} {
		if got := strings.Join(joinHyphens(strings.Split(in, "\n")), "\n"); got != want {
			t.Errorf("joinHyphens(%q) = %q, want %q", in, got, want)
		}
	}
	if !slices.Equal(joinHyphens(nil), []string{}) {
		t.Error("joinHyphens(nil)")
	}
}
