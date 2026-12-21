// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"testing"
)

// The exact ends of the tables of embedded font programs: a table, a
// range or an entry that ends where the file ends is read whole, and one
// that needs a byte more is not.

// cffTop is a CFF font with the given Top DICT and one string.
func cffTop(top ...byte) []byte {
	return slices.Concat([]byte{1, 0, 4, 1}, cffIdx([]byte("F")), cffIdx(top), cffIdx([]byte("one")))
}

func TestCFFIndexEnds(t *testing.T) {
	t.Parallel()
	// Items without bytes: the offsets are the end of the file.
	items, end, ok := cffIndex([]byte{0, 2, 1, 1, 1, 1}, 0)
	if !ok || len(items) != 2 || len(items[0])+len(items[1]) != 0 || end != 6 {
		t.Errorf("two empty items: %d items, end %d, %v", len(items), end, ok)
	}
	// Three offsets of two bytes, cut inside the last.
	if _, _, ok := cffIndex([]byte{0, 2, 2, 0, 0, 0, 0, 0}, 0); ok {
		t.Error("an INDEX with a cut offset array was read")
	}
}

func TestCFFTopDictEnds(t *testing.T) {
	t.Parallel()
	chars := func(n int) []byte { return append(cffShortOp(n), 17) }
	many := bytes.Repeat(cffShortOp(1), 47)
	for _, tc := range []struct {
		name string
		top  []byte
		ok   bool
		at   int
	}{
		{"no CharStrings", nil, false, 0},
		{"CharStrings at 0", chars(0), false, 0},
		{"CharStrings", chars(9), true, 9},
		{"an escape as the last byte", append(chars(9), 12), true, 9},
		{"the last one-byte operator", append([]byte{21}, chars(9)...), true, 9},
		{"48 operands", slices.Concat(many, chars(9)), true, 9},
		{"a 49th operand is dropped", slices.Concat(many, cffShortOp(9), chars(7)), true, 9},
	} {
		c, ok := parseCFF(cffTop(tc.top...))
		if ok != tc.ok || ok && c.charStrings != tc.at {
			t.Errorf("%s: %v, %+v", tc.name, ok, c)
		}
	}
}

func TestCFFNameEnds(t *testing.T) {
	t.Parallel()
	c := &cff{strings: [][]byte{[]byte("one")}}
	if a, b := c.sid(len(cffStandardStrings)), c.sid(len(cffStandardStrings)+1); a != "one" || b != "" {
		t.Errorf("the font's strings: %q, then %q", a, b)
	}
	// The ISOAdobe charset ends at glyph 228.
	c = &cff{data: append([]byte{0}, cffIdx(slices.Repeat([][]byte{{14}}, 231)...)...), charStrings: 1}
	names := c.glyphNames()
	if len(names) != 231 || names[228] != cffStandardStrings[228] || names[229] != "" {
		t.Errorf("ISOAdobe: %d names, %q", len(names), names[max(0, len(names)-4):])
	}
	// A charset list (format 0) that ends with the file.
	sid := slices.Index(cffStandardStrings, "A")
	index := append([]byte{0}, cffIdx([]byte{14}, []byte{14})...)
	c = &cff{data: append(slices.Clone(index), 0, hb(sid), lb(sid)), charStrings: 1, charset: len(index)}
	if names := c.glyphNames(); !slices.Equal(names, []string{".notdef", "A"}) {
		t.Errorf("a charset at the end of the file: %q", names)
	}
}

// Each form of an encoding says how many entries it has: what follows
// the last one names no code.
func TestCFFEncodingEnds(t *testing.T) {
	t.Parallel()
	names := []string{".notdef", "A", "B", "C"}
	sid := slices.Index(cffStandardStrings, "D")
	for name, enc := range map[string][]byte{
		"list":       {0, 1, 0x30, 0x31},
		"ranges":     {1, 1, 0x30, 0, 0x31, 0},
		"supplement": {0x80, 1, 0x30, 1, 0x40, hb(sid), lb(sid), 0x31, hb(sid), lb(sid)},
	} {
		pn := cffNames(cffProg(names, 0, enc, nil))
		if pn == nil || pn.names[0x30] != "A" || pn.names[0x31] != "" {
			t.Errorf("%s: %+v", name, pn)
		}
	}
	// A range that goes on past code 255.
	if pn := cffNames(cffProg(names, 0, []byte{1, 1, 0xff, 1}, nil)); pn == nil || pn.names[0xff] != "A" {
		t.Errorf("a range over code 255: %+v", pn)
	}
}

func TestType1NamesPlaces(t *testing.T) {
	t.Parallel()
	const enc = "/Encoding 256 array\ndup 65 /alpha put\nreadonly def\n"
	if pn := type1Names([]byte(enc), 0); pn == nil || pn.names[65] != "alpha" {
		t.Errorf("the encoding opens the program: %+v", pn)
	}
	if pn := type1Names([]byte("eexec "+enc), 0); pn != nil {
		t.Errorf("an encoding in the encrypted part: %+v", pn)
	}
}

func TestSfntTableEnds(t *testing.T) {
	t.Parallel()
	dir := make([]byte, 28)
	dir[5] = 1
	copy(dir[12:], "post")
	binary.BigEndian.PutUint32(dir[20:], 28)
	if s, ok := parseSfnt(dir); !ok || s["post"] == nil || len(s["post"]) != 0 {
		t.Errorf("a directory that ends the file: %v, %v", s, ok)
	}
	// Three glyph codes from 10 on; the bytes after them are no glyphs.
	trimmed := []byte{0, 6, 0, 18, 0, 0, 0, 10, 0, 3, 0, 1, 0, 2, 0, 3, 0, 9}
	for c, want := range map[uint32]uint16{9: 0, 10: 1, 12: 3, 13: 0} {
		if got := cmapLookup(trimmed, c); got != want {
			t.Errorf("trimmed table, code %d: glyph %d, want %d", c, got, want)
		}
	}
	// A segment for U+FFFF alone, which maps by its delta.
	last := cmap4Sub(map[uint32]uint16{0xffff: 7}, nil)
	if got := cmap4(last, 0xffff); got != 7 {
		t.Errorf("U+FFFF: glyph %d", got)
	}
}

// The directory of a cmap: as many records as it says, a record at the
// very end of the table too, none that points past it.
func TestCmapDirectoryEnds(t *testing.T) {
	t.Parallel()
	record := func(platform, off byte) []byte { return []byte{0, platform, 0, 1, 0, 0, 0, off} }
	two := slices.Concat([]byte{0, 0, 0, 1}, record(3, 0), record(1, 0))
	if got := cmapTables(two); len(got) != 1 || got["3,1"] == nil {
		t.Errorf("one record announced, two there: %v", got)
	}
	one := slices.Concat([]byte{0, 0, 0, 1}, record(3, 0))
	if got := cmapTables(one); len(got) != 1 {
		t.Errorf("a record that ends the table: %v", got)
	}
	if got := cmapTables(slices.Concat([]byte{0, 0, 0, 1}, record(3, 12))); len(got) != 0 {
		t.Errorf("a subtable that starts at the end: %v", got)
	}
}

// Widths and character maps of PDF fonts.

func TestType3WidthsOfAFlatFont(t *testing.T) {
	t.Parallel()
	f := scanned("", DefaultLimits())
	d := pdict{"Subtype": pname("Type3"), "FontMatrix": []any{0.0, 0.0, 0.0, 0.001, 0.0, 0.0},
		"FirstChar": int64(65), "Widths": []any{500.0}}
	if ft := f.font(d, map[any]*pfont{}); ft.widths[65] != 0.5 {
		t.Errorf("a FontMatrix of no width: %v", ft.widths)
	}
}

func TestSymbolFontNamedByItsDescendant(t *testing.T) {
	t.Parallel()
	f := scanned("", DefaultLimits())
	desc := []any{pdict{"BaseFont": pname("Wingdings")}}
	if ft := f.font(pdict{"Subtype": pname("Type0"), "DescendantFonts": desc}, map[any]*pfont{}); ft.sym == nil {
		t.Error("a composite font without a name of its own is no symbol font")
	}
	if ft := f.font(pdict{"Subtype": pname("TrueType"), "DescendantFonts": desc}, map[any]*pfont{}); ft.sym != nil {
		t.Error("a simple font took the name of a descendant")
	}
}

func TestCIDWidthsRanges(t *testing.T) {
	t.Parallel()
	f := scanned("", DefaultLimits())
	widths := func(w string) map[uint32]float64 {
		v, _ := (&lexer{b: []byte(w)}).object(0)
		return f.cidWidths(f.array(v))
	}
	if w := widths("[60000 60002 500]"); len(w) != 3 || w[60002] != 0.5 {
		t.Errorf("widths of high glyphs: %v", w)
	}
	if w := widths("[0 140000 500 300000 300000 500]"); len(w) != maxCMapEntries {
		t.Errorf("a hostile range gives %d widths, want %d", len(w), maxCMapEntries)
	}
	pairs := make([]any, 0, 2*maxCMapEntries+2)
	for c := range int64(maxCMapEntries + 1) {
		pairs = append(pairs, c, []any{500.0})
	}
	if w := f.cidWidths(pairs); len(w) != maxCMapEntries {
		t.Errorf("a hostile list gives %d widths, want %d", len(w), maxCMapEntries)
	}
}

func TestCMapRangeEnds(t *testing.T) {
	t.Parallel()
	four := func(n uint32) pstring { return pstring(binary.BigEndian.AppendUint32(nil, n)) }
	for size, want := range map[uint32]int{maxCMapEntries: maxCMapEntries, maxCMapEntries + 1: 0} {
		out := map[uint32]string{}
		cmapRange(out, []any{four(0), four(size), pstring("\x00A")})
		if len(out) != want {
			t.Errorf("a range over %d codes gives %d, want %d", size, len(out), want)
		}
	}
	// Once the map is full nothing more is read.
	full := "1 beginbfrange <00000000> <0001116F> <0041> endbfrange 1 beginbfchar <00020000> <0042> endbfchar"
	if out, _ := parseCMap([]byte(full), 4); len(out) != maxCMapEntries || out[0x20000] != "" {
		t.Errorf("%d entries, the one after them %q", len(out), out[0x20000])
	}
}

// A symbol font's table is asked by the byte of the code: at the ends of
// the byte range and of the private use area too.
func TestSymbolFontByteEnds(t *testing.T) {
	t.Parallel()
	ft := &pfont{sym: map[byte]rune{0xff: '→'}, symOther: '•', toUni: map[uint32]string{1: "\uf0ff", 2: "ÿ", 3: "\uf100", 4: "Ā"}}
	for c, want := range map[uint32]rune{0xff: '→', 0x100: 0, 1: '→', 2: '→', 3: 0, 4: 0, ' ': 0, '!': '•'} {
		if got := ft.symbol(c); got != want {
			t.Errorf("code %#x: %q, want %q", c, got, want)
		}
	}
}

func TestGlyphNameOverATilde(t *testing.T) {
	t.Parallel()
	ft := &pfont{toUni: map[uint32]string{1: "~", 2: "é"}}
	ft.preferGlyphNames(simpleEnc{texMath: true, byName: map[uint32]rune{1: '≤', 2: '≤'}})
	if ft.toUni[1] != "≤" || ft.toUni[2] != "é" {
		t.Errorf("%v", ft.toUni)
	}
}

// A width that is a ligature's tells one also where ToUnicode names the
// last character of ASCII, not where it names a space.
func TestLigaturesByWidthAtTheEndsOfASCII(t *testing.T) {
	t.Parallel()
	ft := &pfont{toUni: map[uint32]string{1: "~", 2: "~", 3: " ", 4: " ", 'f': "f", 'i': "i"},
		widths: map[uint32]float64{1: 0.5, 2: 0.9, 3: 0.5, 4: 0.9, 'f': 0.25, 'i': 0.25}}
	ft.guessLigatures(nil)
	if ft.ligs[1].text != "fi" || ft.ligs[3].text != "" {
		t.Errorf("%+v", ft.ligs)
	}
}

func TestCheckUserWithAShortEntry(t *testing.T) {
	t.Parallel()
	key, id := []byte("12345"), []byte("id")
	// The first 16 bytes of /U are what is compared from revision 3 on
	// (computed with another RC4 and MD5, not with this reader).
	u := []byte("\x0f\x3a\xc0\xfd\xba\x1a\xf7\xa0\x24\x57\x7e\x6c\x87\x7e\x45\xfb")
	if !checkUser(3, key, u, id) || checkUser(3, key, u[:15], id) || checkUser(3, []byte("54321"), u, id) {
		t.Error("a /U of 16 bytes")
	}
}

func TestPNGPredictorRowEnds(t *testing.T) {
	t.Parallel()
	data := []byte{0, 1, 2}
	if got := pngUnpredict(data, 0, 1, 8); !bytes.Equal(got, data) {
		t.Errorf("rows of no width: %v", got)
	}
	const wide = 1 << 20
	for cols, want := range map[int]int{wide: wide, wide + 1: wide + 2} {
		if got := pngUnpredict([]byte(strings.Repeat("\x00", cols+1)), cols, 1, 8); len(got) != want {
			t.Errorf("a row of %d bytes: %d out, want %d", cols, len(got), want)
		}
	}
}
