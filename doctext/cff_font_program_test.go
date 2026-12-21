// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Bare CFF font programs (FontFile3 /Type1C) are what Ghostscript
// (ps2pdf) and Acrobat Distiller embed for Type 1 fonts: a lecture
// script printed to PostScript and then converted, or an old scan
// whose text layer came out of Distiller. Their glyph names are how
// symbols such as ≤ or ß are read when the PDF has no ToUnicode.

// cffShortOp is a DICT operand in its shortest form, as Ghostscript and
// fontTools write every number of a Top DICT.
func cffShortOp(v int) []byte {
	switch {
	case v >= -107 && v <= 107:
		return []byte{lb(v + 139)}
	case v >= 108 && v <= 1131:
		v -= 108
		return []byte{lb(247 + v/256), lb(v)}
	case v >= -1131 && v <= -108:
		v = -v - 108
		return []byte{lb(251 + v/256), lb(v)}
	case v >= -32768 && v <= 32767:
		return []byte{28, hb(v), lb(v)}
	}
	return cffInt(v)
}

// cffIndexSized is a CFF INDEX whose offsets take size bytes (0: the
// fewest that hold the offsets, as font writers choose).
func cffIndexSized(size int, items ...[]byte) []byte {
	if len(items) == 0 {
		return []byte{0, 0}
	}
	total := 1
	for _, it := range items {
		total += len(it)
	}
	if size == 0 {
		size = 1
		for v := total >> 8; v > 0; v >>= 8 {
			size++
		}
	}
	out := []byte{hb(len(items)), lb(len(items)), lb(size)}
	put := func(v int) {
		for s := size - 1; s >= 0; s-- {
			out = append(out, lb(v>>(8*s)))
		}
	}
	off := 1
	put(off)
	for _, it := range items {
		off += len(it)
		put(off)
	}
	for _, it := range items {
		out = append(out, it...)
	}
	return out
}

// cffFont lays a CFF font out the way Distiller does: header, Name,
// Top DICT, String and Global Subr INDEXes, then the charset, the
// encoding and the CharStrings last. Top DICT numbers are in their
// shortest form; subrs bytes of global subroutines move the offsets
// into the range of each operand form. charset and enc are the raw
// structures (enc nil: the standard encoding); topExtra goes first in
// the Top DICT.
func cffFont(names []string, charset, enc []byte, subrs int, topExtra []byte) []byte {
	var custom [][]byte
	for _, n := range names {
		if !slices.Contains(cffStandardStrings, n) {
			custom = append(custom, []byte(n))
		}
	}
	cs := make([][]byte, len(names))
	for i := range cs {
		cs[i] = []byte{14} // endchar
	}
	var gsubrs [][]byte
	if subrs > 0 {
		gsubrs = [][]byte{make([]byte, subrs)}
	}
	head := []byte{1, 0, 4, 1}
	nameIdx := cffIndexSized(0, []byte("ABCDEF+Font"))
	strIdx := cffIndexSized(0, custom...)
	gsubrIdx := cffIndexSized(0, gsubrs...)
	charStrings := cffIndexSized(0, cs...)
	var dict []byte
	for dictLen := 0; ; {
		base := len(head) + len(nameIdx) + len(cffIndexSized(0, make([]byte, dictLen))) + len(strIdx) + len(gsubrIdx)
		charsetOff, encOff := base, base+len(charset)
		csOff := encOff + len(enc)
		dict = slices.Concat(topExtra, cffShortOp(charsetOff), []byte{15})
		if enc != nil {
			dict = slices.Concat(dict, cffShortOp(encOff), []byte{16})
		}
		dict = slices.Concat(dict, cffShortOp(csOff), []byte{17})
		if len(dict) == dictLen {
			break
		}
		dictLen = len(dict)
	}
	return slices.Concat(head, nameIdx, cffIndexSized(0, dict), strIdx, gsubrIdx, charset, enc, charStrings)
}

// cffSID is the string id a font gives a glyph name: its standard
// string, else the next custom string in the order of names.
func cffSID(names []string, name string) int {
	if i := slices.Index(cffStandardStrings, name); i >= 0 {
		return i
	}
	n := len(cffStandardStrings)
	for _, x := range names {
		if x == name {
			return n
		}
		if !slices.Contains(cffStandardStrings, x) {
			n++
		}
	}
	return -1
}

// Every operand form of a Top DICT reads as the number it stands for.
// Fonts use all of them: small numbers in one byte, offsets of a
// few hundred bytes in two, the CharStrings offset of a larger font in
// three or five, negative numbers in FontBBox and UnderlinePosition.
func TestCFFOperandForms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		b    []byte
		v, n int
	}{
		{[]byte{139}, 0, 1},
		{[]byte{32}, -107, 1},
		{[]byte{246}, 107, 1},
		{[]byte{247, 0}, 108, 2},
		{[]byte{248, 10}, 374, 2},
		{[]byte{250, 255}, 1131, 2},
		{[]byte{251, 0}, -108, 2},
		{[]byte{251, 42}, -150, 2},
		{[]byte{254, 255}, -1131, 2},
		{[]byte{28, 0x04, 0x6c}, 1132, 3},
		{[]byte{29, 0, 1, 0, 0}, 65536, 5},
	} {
		if v, n := cffOperand(tc.b); int(v) != tc.v || n != tc.n {
			t.Errorf("cffOperand(%v) = %v, %d; want %d, %d", tc.b, v, n, tc.v, tc.n)
		}
		if got := cffShortOp(tc.v); !slices.Equal(got, tc.b) {
			t.Errorf("cffShortOp(%d) = %v, want %v (the test's writer)", tc.v, got, tc.b)
		}
	}
}

// A Type1C font's glyph names and its encoding are read whatever form
// its Top DICT gives the offsets: a tiny subset (one-byte offsets), a
// subset of a few hundred bytes (two bytes), a font of some kilobytes
// (three bytes) and one past 64 KB, whose INDEXes also need three-byte
// offsets. The charset is in ranges (format 1) and the encoding in
// ranges as well, as Distiller writes them for runs of glyphs.
func TestCFFOffsetsInEveryOperandForm(t *testing.T) {
	t.Parallel()
	names := []string{".notdef", "lessequal", "greaterequal", "plusminus", "germandbls", "uni2208"}
	sid := func(n string) int { return cffSID(names, n) }
	// lessequal, greaterequal, plusminus are three ranges of one
	// glyph each in the standard strings; germandbls is one more;
	// uni2208 is the first custom string.
	charset := []byte{1}
	for _, n := range names[1:] {
		charset = append(charset, hb(sid(n)), lb(sid(n)), 0)
	}
	// Codes 0x14-0x16 are one range of three glyphs, 0xFF and 0x32 one
	// glyph each (T1 encoding has ß at 0xFF).
	enc := []byte{1, 3, 0x14, 2, 0xff, 0, 0x32, 0}
	want := map[int]string{0x14: "lessequal", 0x15: "greaterequal", 0x16: "plusminus", 0xff: "germandbls", 0x32: "uni2208"}
	for _, tc := range []struct {
		name  string
		subrs int
		// lo, hi: the range of the CharStrings offset, which picks the
		// operand form.
		lo, hi int
	}{
		{"one byte", 0, 0, 107},
		{"two bytes", 300, 108, 1131},
		{"three bytes", 3000, 1132, 32767},
		{"five bytes", 70000, 32768, 1 << 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			font := cffFont(names, charset, enc, tc.subrs, nil)
			c, ok := parseCFF(font)
			if !ok {
				t.Fatal("parseCFF failed")
			}
			if got := c.glyphNames(); !slices.Equal(got, names) {
				t.Errorf("glyph names %q, want %q", got, names)
			}
			pn := cffNames(font)
			if pn == nil {
				t.Fatal("no encoding")
			}
			for code, n := range want {
				if pn.names[code] != n {
					t.Errorf("code %#x is %q, want %q", code, pn.names[code], n)
				}
			}
			if c.charStrings < tc.lo || c.charStrings > tc.hi {
				t.Errorf("CharStrings at %d, not in the operand form's range %d-%d", c.charStrings, tc.lo, tc.hi)
			}
		})
	}
}

// INDEX offsets take one to four bytes: a String INDEX over 255 bytes
// (a subset with many glyphs named uniXXXX) needs two, CharStrings past
// 64 KB need three. The names read the same in each.
func TestCFFIndexOffsetSizes(t *testing.T) {
	t.Parallel()
	items := [][]byte{[]byte("uni2264"), []byte("uni2265"), []byte("summationtext")}
	for size := 1; size <= 4; size++ {
		data := append([]byte{0xaa}, cffIndexSized(size, items...)...)
		got, end, ok := cffIndex(data, 1)
		if !ok || end != len(data) || len(got) != len(items) {
			t.Fatalf("offSize %d: %d items, end %d of %d, ok %v", size, len(got), end, len(data), ok)
		}
		for i := range items {
			if string(got[i]) != string(items[i]) {
				t.Errorf("offSize %d: item %d is %q, want %q", size, i, got[i], items[i])
			}
		}
	}
	// Forty custom names make the String INDEX longer than 255 bytes,
	// so its offsets take two bytes; each glyph keeps its name.
	names := []string{".notdef"}
	for i := range 40 {
		names = append(names, fmt.Sprintf("uni22%02X", 0x40+i))
	}
	charset := []byte{2}
	first := cffSID(names, names[1])
	charset = append(charset, hb(first), lb(first), 0, 39) // one range: the custom strings in order
	font := cffFont(names, charset, nil, 0, nil)
	c, ok := parseCFF(font)
	if !ok {
		t.Fatal("parseCFF failed")
	}
	if len(c.strings) != 40 {
		t.Fatalf("%d strings", len(c.strings))
	}
	if got := c.glyphNames(); !slices.Equal(got, names) {
		t.Errorf("glyph names %q, want %q", got, names)
	}
	// A font cut off anywhere (a damaged download) gives no names or
	// some, never a crash.
	for i := range font {
		if c, ok := parseCFF(font[:i:i]); ok {
			_ = c.glyphNames()
		}
		_ = cffNames(font[:i:i])
	}
}

// The charset in formats 1 and 2 gives runs of consecutive string ids;
// the count after each first id is the glyphs that follow it. A subset
// mixes runs of standard strings with its own names.
func TestCFFCharsetRanges(t *testing.T) {
	t.Parallel()
	names := []string{".notdef", "A", "B", "C", "germandbls", "uni2264", "uni2265", "uni2208"}
	sid := func(n string) int { return cffSID(names, n) }
	for _, format := range []byte{1, 2} {
		charset := []byte{format}
		for _, r := range []struct {
			first string
			left  int
		}{{"A", 2}, {"germandbls", 0}, {"uni2264", 2}} {
			charset = append(charset, hb(sid(r.first)), lb(sid(r.first)))
			if format == 2 {
				charset = append(charset, hb(r.left))
			}
			charset = append(charset, lb(r.left))
		}
		c, ok := parseCFF(cffFont(names, charset, nil, 0, nil))
		if !ok {
			t.Fatalf("format %d: parseCFF failed", format)
		}
		if got := c.glyphNames(); !slices.Equal(got, names) {
			t.Errorf("format %d: glyph names %q, want %q", format, got, names)
		}
	}
}

// The encoding of a Type1C font: format 0 lists a code per glyph,
// format 1 runs of codes; a supplement adds second codes for glyphs
// that have two, such as the space at 0x20 and 0xA0 or the hyphen at
// 0x2D and 0xAD in a Latin-1 font. The expert encoding (offset 1, old
// Expert fonts) is no builtin encoding to read.
func TestCFFEncodingFormats(t *testing.T) {
	t.Parallel()
	names := []string{".notdef", "space", "hyphen", "adieresis", "odieresis", "udieresis", "germandbls"}
	sid := func(n string) int { return cffSID(names, n) }
	charset := []byte{0}
	for _, n := range names[1:] {
		charset = append(charset, hb(sid(n)), lb(sid(n)))
	}
	supplement := []byte{2, 0xa0, hb(sid("space")), lb(sid("space")), 0xad, hb(sid("hyphen")), lb(sid("hyphen"))}
	latin := map[int]string{0x20: "space", 0x2d: "hyphen", 0xe4: "adieresis", 0xf6: "odieresis", 0xfc: "udieresis", 0xdf: "germandbls"}
	twice := map[int]string{0xa0: "space", 0xad: "hyphen"}
	for _, tc := range []struct {
		name string
		enc  []byte
		top  []byte
		want map[int]string
	}{
		{"format 0", []byte{0, 6, 0x20, 0x2d, 0xe4, 0xf6, 0xfc, 0xdf}, nil, latin},
		{"format 1 runs", []byte{1, 4, 0x20, 0, 0x2d, 0, 0xe4, 0, 0xf6, 0}, nil,
			map[int]string{0x20: "space", 0x2d: "hyphen", 0xe4: "adieresis", 0xf6: "odieresis"}},
		{"format 1 run of three", []byte{1, 2, 0x20, 1, 0xe4, 2}, nil,
			map[int]string{0x20: "space", 0x21: "hyphen", 0xe4: "adieresis", 0xe5: "odieresis", 0xe6: "udieresis"}},
		{"format 0 with supplement", slices.Concat([]byte{0x80, 6, 0x20, 0x2d, 0xe4, 0xf6, 0xfc, 0xdf}, supplement), nil, twice},
		{"format 1 with supplement", slices.Concat([]byte{0x81, 3, 0x20, 1, 0xe4, 1, 0xdf, 0}, supplement), nil, twice},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pn := cffNames(cffFont(names, charset, tc.enc, 0, tc.top))
			if pn == nil {
				t.Fatal("no encoding")
			}
			for code, n := range tc.want {
				if pn.names[code] != n {
					t.Errorf("code %#x is %q, want %q", code, pn.names[code], n)
				}
			}
		})
	}
	// Encoding 1 is the predefined expert encoding: nothing to read
	// from the font, though the offset points into its header.
	expert := cffFont(names, charset, nil, 0, []byte{140, 16})
	if c, ok := parseCFF(expert); !ok || c.encoding != 1 {
		t.Fatalf("expert font: ok %v, encoding %d", ok, c.encoding)
	}
	if pn := cffNames(expert); pn != nil {
		t.Errorf("expert encoding read as %q", pn.names)
	}
}

// End to end: a Distiller-made Type1C math font without ToUnicode,
// charset and encoding in ranges and a supplement, reads its symbols.
func TestPDFType1CSymbolsByGlyphName(t *testing.T) {
	t.Parallel()
	names := []string{".notdef", "lessequal", "greaterequal", "plusminus", "multiply"}
	sid := func(n string) int { return cffSID(names, n) }
	charset := []byte{1, hb(sid("lessequal")), lb(sid("lessequal")), 0, hb(sid("greaterequal")), lb(sid("greaterequal")), 0,
		hb(sid("plusminus")), lb(sid("plusminus")), 0, hb(sid("multiply")), lb(sid("multiply")), 0}
	// 0x14, 0x15: ≤ ≥ in one run; 0x06: ±; ×, also at 0x02 by the
	// supplement.
	enc := []byte{0x81, 3, 0x14, 1, 0x06, 0, 0x03, 0, 1, 0x02, hb(sid("multiply")), lb(sid("multiply"))}
	p := &pdfB{}
	font := embedded(p, "Type1", "ABCDEF+MathSymbols", "FontFile3", cffFont(names, charset, enc, 0, nil), 4, "", "/Subtype /Type1C")
	content := "BT /F1 10 Tf 72 700 Td (a ) Tj /F2 10 Tf (\\024) Tj /F1 10 Tf ( b ) Tj /F2 10 Tf (\\025) Tj /F1 10 Tf ( c ) Tj " +
		"/F2 10 Tf (\\006) Tj /F1 10 Tf ( d ) Tj /F2 10 Tf (\\002) Tj /F1 10 Tf ( e) Tj ET\n"
	got := readAll(t, extract(t, fontsPDF(t, p, content, helv, font)))
	if want := "a ≤ b ≥ c ± d × e"; !strings.Contains(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
