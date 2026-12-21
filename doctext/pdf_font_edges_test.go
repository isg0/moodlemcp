// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
)

// catalogPDF has two pages whose objects stand in the file against their
// order; the font is only in the page tree. extra objects follow.
func catalogPDF(extra ...string) []byte {
	p := &pdfB{}
	cat, tree, font := p.add(""), p.add(""), p.add(helv)
	page := func(text string) int {
		cs := p.stream("", []byte(textOps(text)), false)
		return p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", tree, cs))
	}
	second, first := page("Second page"), page("First page")
	p.set(tree, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R %d 0 R] /Count 2 /Resources << /Font << /F1 %d 0 R >> >> >>", first, second, font))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", tree))
	for _, e := range extra {
		p.add(e)
	}
	return p.bytes(cat)
}

// A file whose trailer names no catalog is read through the catalog
// object; one that names it is, whatever other catalogs an older version
// left in the file. The objects are in a map, so each case runs often.
func TestPDFFindsItsCatalog(t *testing.T) {
	t.Parallel()
	lost := bytes.Replace(catalogPDF(), []byte("/Root "), []byte("/Xoot "), 1)
	two := catalogPDF("<< /Type /Catalog /Pages 99 0 R >>", "<< /Type /Catalog >>")
	for range 20 {
		for name, data := range map[string][]byte{"no Root": lost, "old catalogs": two} {
			if got := pageLines(t, data); !slices.Equal(got, []string{"First page", "Second page"}) {
				t.Fatalf("%s: %q", name, got)
			}
		}
	}
}

// A page box need not start at 0: size and edges count from its corner.
func TestPDFPageBoxWithAnOffset(t *testing.T) {
	t.Parallel()
	f := &pdfFile{}
	w, h, ok := f.boxSize([]any{int64(100), int64(200), int64(400), int64(300)})
	if !ok || w != 300 || h != 100 {
		t.Errorf("size %v x %v, %v", w, h, ok)
	}
	got := pageRegions([]float64{1090, 990, 210, 190}, [4]float64{0, 100, 500, 1100}, true)
	want := []region{regionTop, regionMiddle, regionMiddle, regionBottom}
	if !slices.Equal(got, want) {
		t.Errorf("regions %v, want %v", got, want)
	}
}

// When two sizes carry as much text, the smaller one is the body: the
// larger lines are the title and stand out. (The sizes are in a map.)
func TestBodySizeOfATie(t *testing.T) {
	t.Parallel()
	p := barsOn([]string{"Title here", "Body texts"}, []float64{700, 600})
	copy(p.heights, []float64{20, 10})
	for range 30 {
		if got := largestLine(p.lines, p.heights); got != "Title here" {
			t.Fatalf("title %q", got)
		}
		if got := emphasized(p.lines, p.heights, p.bolds); !slices.Equal(got, []bool{true, false}) {
			t.Fatalf("emphasized %v", got)
		}
	}
}

// The password hash of revision 6 ends at round 64 or later, once the
// last byte is small enough for the round. The hashes are of a separate
// implementation of ISO 32000-2, algorithm 2.B: the first ends at round
// 64 already, the second at round 66 with a last byte of exactly 34.
func TestPDFHashR6EndsAtTheRightRound(t *testing.T) {
	t.Parallel()
	for salt, want := range map[string]string{
		"salt0009": "e6e18434fc7288f50d721ce79132677179cb996a28a47e71fba05308a8ba5ae9",
		"salt0000": "36320fb56f7c9e24fa620e775a89d75ece91003478e009097e81a058323598ea",
	} {
		if got := hex.EncodeToString(hashV5(6, nil, []byte(salt), nil)); got != want {
			t.Errorf("%s: %s, want %s", salt, got, want)
		}
	}
}

// A range of a ToUnicode CMap that lists its characters may start at
// code 0, as subset fonts count their glyphs; stray values before a table
// do not matter.
func TestCMapRangeArrayFromCodeZero(t *testing.T) {
	t.Parallel()
	m, _ := parseCMap([]byte("1 2 3 4 5 beginbfrange <00> <02> [<0041> <00660069> <0043> <0044>] endbfrange"), 1)
	if len(m) != 3 || m[0] != "A" || m[1] != "fi" || m[2] != "C" {
		t.Errorf("map %v", m)
	}
}

// A format 4 segment with a glyph array and a delta adds the delta to
// the glyph it lists; one that lists 0 has no glyph.
func TestCmap4GlyphArrayWithADelta(t *testing.T) {
	t.Parallel()
	u := func(vs ...int) (b []byte) {
		for _, v := range vs {
			b = append(b, hb(v), lb(v))
		}
		return b
	}
	// One segment 0x41-0x43, delta 5, its glyphs 10, 0 and 12 right after
	// the ranges; then the closing segment.
	sub := u(4, 38, 0, 4, 0, 0, 0, 0x43, 0xffff, 0, 0x41, 0xffff, 5, 1, 4, 0, 10, 0, 12)
	for c, want := range map[uint32]uint16{0x40: 0, 0x41: 15, 0x42: 0, 0x43: 17, 0x44: 0} {
		if got := cmapLookup(sub, c); got != want {
			t.Errorf("%#x: glyph %d, want %d", c, got, want)
		}
	}
	for n := range sub {
		for c := uint32(0x40); c < 0x45; c++ {
			_ = cmapLookup(sub[:n], c) // cut short: no glyph, no crash
		}
	}
}

// A CFF font cut off anywhere is read as far as it goes, without a
// crash, and whole with every name. Its encoding (ranges of codes and a
// supplement) is the last thing in the file.
func TestCFFCutOffAnywhere(t *testing.T) {
	t.Parallel()
	names := []string{".notdef", "alpha", "beta", "gamma", "uni2264"}
	sup := slices.Index(cffStandardStrings, "A")
	enc := []byte{0x81, 2, 0x30, 1, 0x40, 1, 2, 0x50, hb(sup), lb(sup), 0x51, hb(sup + 1), lb(sup + 1)}
	for format := range 3 {
		data := cffProg(names, format, enc, nil)
		for n := range data {
			_ = cffNames(data[:n:n])
		}
		pn := cffNames(data)
		if pn == nil {
			t.Fatalf("charset %d: no names", format)
		}
		for code, want := range map[int]string{0x30: "alpha", 0x31: "beta", 0x40: "gamma", 0x41: "uni2264", 0x50: "A", 0x51: "B", 0x32: ""} {
			if got := pn.names[code]; got != want {
				t.Errorf("charset %d, code %#x: %q, want %q", format, code, got, want)
			}
		}
	}
}

// An empty INDEX is its count alone; what follows it starts there.
func TestCFFEmptyIndex(t *testing.T) {
	t.Parallel()
	for off := range 3 {
		data := make([]byte, off+2)
		if items, end, ok := cffIndex(data, off); !ok || len(items) != 0 || end != off+2 {
			t.Errorf("at %d: %d items, end %d, %v", off, len(items), end, ok)
		}
		if _, _, ok := cffIndex(data, off+1); ok {
			t.Errorf("at %d: half a count is an INDEX", off+1)
		}
	}
}

// Ranges of a CFF font that run past its glyphs or past code 255 name
// what there is, without a crash.
func TestCFFRangesPastTheEnd(t *testing.T) {
	t.Parallel()
	names := []string{".notdef", "A", "B"}
	data := cffProg(names, 1, []byte{1, 2, 0x30, 9, 0xff, 9}, nil)
	at := bytes.LastIndex(data, []byte{1, hb(slices.Index(cffStandardStrings, "A")), lb(slices.Index(cffStandardStrings, "A")), 1})
	if at < 0 {
		t.Fatal("no charset range in the font")
	}
	data[at+3] = 200 // the range names 201 glyphs of 2
	pn := cffNames(data)
	if pn == nil || pn.names[0x30] != "A" || pn.names[0x31] != "B" || pn.names[0x32] != "" || pn.names[0xff] != "" {
		t.Errorf("names %+v", pn)
	}
}
