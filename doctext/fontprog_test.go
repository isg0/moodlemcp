// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

// fontsPDF makes a one-page PDF whose resources hold the fonts F1, F2,
// ... (font dictionaries, in order) and whose page shows content.
func fontsPDF(t *testing.T, p *pdfB, content string, fonts ...string) []byte {
	t.Helper()
	cat, pagesN := p.add(""), p.add("")
	var res strings.Builder
	for i, f := range fonts {
		fmt.Fprintf(&res, "/F%d %d 0 R ", i+1, p.add(f))
	}
	cs := p.stream("", []byte(content), true)
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, cs))
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 /MediaBox [0 0 612 792] /Resources << /Font << %s>> >> >>",
		pg, res.String()))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	return p.bytes(cat)
}

// embedded is a simple font dictionary of subtype sub and base font
// name whose descriptor embeds prog as key (FontFile, FontFile2 or
// FontFile3); extra goes into the font dictionary, streamDict into the
// program's stream dictionary.
func embedded(p *pdfB, sub, name, key string, prog []byte, flags int, extra, streamDict string) string {
	ff := p.stream(streamDict, prog, true)
	fd := p.add(fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags %d /%s %d 0 R >>", name, flags, key, ff))
	return fmt.Sprintf("<< /Type /Font /Subtype /%s /BaseFont /%s /FontDescriptor %d 0 R %s >>", sub, name, fd, extra)
}

// type1Prog is the clear-text part of a Type 1 font program with the
// given encoding vector, then a stand-in for the encrypted part.
func type1Prog(name string, enc map[int]string) (prog []byte, length1 int) {
	var b strings.Builder
	fmt.Fprintf(&b, "%%!PS-AdobeFont-1.0: %s 003.002\n/FontName /%s def\n/Encoding 256 array\n0 1 255 {1 index exch /.notdef put} for\n",
		name, name)
	codes := make([]int, 0, len(enc))
	for c := range enc {
		codes = append(codes, c)
	}
	sort.Ints(codes)
	for _, c := range codes {
		fmt.Fprintf(&b, "dup %d /%s put\n", c, enc[c])
	}
	b.WriteString("readonly def\ncurrentfile eexec\n")
	text := b.String()
	return append([]byte(text), "\x8a\x1f dup 99 /bogus put \x00\xff"...), len(text)
}

// cffIdx is a CFF INDEX of items.
func cffIdx(items ...[]byte) []byte {
	if len(items) == 0 {
		return []byte{0, 0}
	}
	total := 1
	for _, it := range items {
		total += len(it)
	}
	size := 1
	if total > 255 {
		size = 2
	}
	out := []byte{hb(len(items)), lb(len(items)), lb(size)}
	off := 1
	put := func(v int) {
		if size == 2 {
			out = append(out, hb(v))
		}
		out = append(out, lb(v))
	}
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

// lb and hb are the low and high byte of a small test value.
func lb(v int) byte { return byte(v) } //nolint:gosec // G115: the low byte, on purpose.

func hb(v int) byte { return lb(v >> 8) }

// cffInt is a DICT operand in its five-byte form.
func cffInt(v int) []byte { return []byte{29, lb(v >> 24), lb(v >> 16), hb(v), lb(v)} }

// cffProg is a CFF font with glyphs names[1:] (names[0] is .notdef), the
// charset in format charsetFormat (0, 1 or 2) and the encoding bytes enc
// (nil: the standard encoding); top is added to the Top DICT.
func cffProg(names []string, charsetFormat int, enc []byte, top []byte) []byte {
	var custom [][]byte
	sids := make([]int, len(names))
	for g, n := range names {
		if i := slices.Index(cffStandardStrings, n); i >= 0 {
			sids[g] = i
			continue
		}
		sids[g] = len(cffStandardStrings) + len(custom)
		custom = append(custom, []byte(n))
	}
	var charset []byte
	switch charsetFormat {
	case 0:
		charset = []byte{0}
		for _, s := range sids[1:] {
			charset = append(charset, hb(s), lb(s))
		}
	default:
		charset = []byte{lb(charsetFormat)}
		for g := 1; g < len(sids); {
			k := g
			for k+1 < len(sids) && sids[k+1] == sids[k]+1 {
				k++
			}
			charset = append(charset, hb(sids[g]), lb(sids[g]))
			if charsetFormat == 2 {
				charset = append(charset, hb(k-g))
			}
			charset = append(charset, lb(k-g))
			g = k + 1
		}
	}
	cs := make([][]byte, len(names))
	for i := range cs {
		cs[i] = []byte{14}
	}
	head := []byte{1, 0, 4, 1}
	nameIdx := cffIdx([]byte("F"))
	strIdx := cffIdx(custom...)
	gsubr := cffIdx()
	charStrings := cffIdx(cs...)
	topLen := 3*6 + len(top)
	if enc == nil {
		topLen -= 6
	}
	topIdxLen := len(cffIdx(make([]byte, topLen)))
	base := len(head) + len(nameIdx) + topIdxLen + len(strIdx) + len(gsubr)
	csOff, charsetOff := base, base+len(charStrings)
	encOff := charsetOff + len(charset)
	var dict []byte
	dict = append(dict, top...)
	dict = append(append(dict, cffInt(charsetOff)...), 15)
	if enc != nil {
		dict = append(append(dict, cffInt(encOff)...), 16)
	}
	dict = append(append(dict, cffInt(csOff)...), 17)
	out := slices.Concat(head, nameIdx, cffIdx(dict), strIdx, gsubr, charStrings, charset, enc)
	return out
}

// sfntProg is a TrueType font made of the given tables.
func sfntProg(tables map[string][]byte) []byte {
	tags := make([]string, 0, len(tables))
	for tag := range tables {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, []uint16{1, 0, uint16(len(tags)), 0, 0, 0}) //nolint:gosec // G115: a few tables.
	off := 12 + 16*len(tags)
	for _, tag := range tags {
		b.WriteString(tag)
		_ = binary.Write(&b, binary.BigEndian, []uint32{0, uint32(off), uint32(len(tables[tag]))}) //nolint:gosec // G115: small tables.
		off += len(tables[tag])
	}
	for _, tag := range tags {
		b.Write(tables[tag])
	}
	return b.Bytes()
}

// cmap4Sub is a format 4 cmap subtable mapping codes to glyph ids, one
// segment a code; the codes of array go into one segment that looks its
// glyphs up in the glyph id array instead.
func cmap4Sub(m map[uint32]uint16, array map[uint32]uint16) []byte {
	type seg struct {
		start, end, delta, ro uint16
		ids                   []uint16
	}
	var segs []seg
	codes := make([]int, 0, len(m))
	for c := range m {
		codes = append(codes, int(c))
	}
	sort.Ints(codes)
	for _, c := range codes {
		segs = append(segs, seg{start: uint16(c), end: uint16(c), delta: m[uint32(c)] - uint16(c)}) //nolint:gosec // G115: test codes.
	}
	if len(array) > 0 {
		lo, hi := uint32(0xffff), uint32(0)
		for c := range array {
			lo, hi = min(lo, c), max(hi, c)
		}
		s := seg{start: uint16(lo), end: uint16(hi)}
		for c := lo; c <= hi; c++ {
			s.ids = append(s.ids, array[c])
		}
		segs = append(segs, s)
		slices.SortFunc(segs, func(a, b seg) int { return int(a.end) - int(b.end) })
	}
	segs = append(segs, seg{start: 0xffff, end: 0xffff, delta: 1})
	n := len(segs)
	var ids []uint16
	for i := range segs {
		if segs[i].ids != nil {
			// The offset from this idRangeOffset entry to the ids.
			segs[i].ro = uint16(2*(n-i) + 2*len(ids)) //nolint:gosec // G115: small tables.
			ids = append(ids, segs[i].ids...)
		}
	}
	w := []uint16{4, 0, 0, uint16(2 * n), 0, 0, 0} //nolint:gosec // G115: small tables.
	for _, s := range segs {
		w = append(w, s.end)
	}
	w = append(w, 0)
	for _, s := range segs {
		w = append(w, s.start)
	}
	for _, s := range segs {
		w = append(w, s.delta)
	}
	for _, s := range segs {
		w = append(w, s.ro)
	}
	w = append(w, ids...)
	w[1] = uint16(2 * len(w)) //nolint:gosec // G115: small tables.
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, w)
	return b.Bytes()
}

// cmapTable is a cmap table of subtables by "platform,encoding".
func cmapTable(subs map[string][]byte) []byte {
	keys := make([]string, 0, len(subs))
	for k := range subs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var head, body bytes.Buffer
	_ = binary.Write(&head, binary.BigEndian, []uint16{0, uint16(len(keys))}) //nolint:gosec // G115: a few subtables.
	off := 4 + 8*len(keys)
	for _, k := range keys {
		var pl, en uint16
		_, _ = fmt.Sscanf(k, "%d,%d", &pl, &en)
		_ = binary.Write(&head, binary.BigEndian, []uint16{pl, en})
		_ = binary.Write(&head, binary.BigEndian, uint32(off+body.Len())) //nolint:gosec // G115: small tables.
		body.Write(subs[k])
	}
	return append(head.Bytes(), body.Bytes()...)
}

// postTable is a post table (format 2.0) naming the glyphs.
func postTable(names []string) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(0x00020000))
	b.Write(make([]byte, 28))
	_ = binary.Write(&b, binary.BigEndian, uint16(len(names))) //nolint:gosec // G115: a few glyphs.
	var custom []string
	for _, n := range names {
		if i := slices.Index(macGlyphNames, n); i >= 0 {
			_ = binary.Write(&b, binary.BigEndian, uint16(i)) //nolint:gosec // G115: 258 names.
			continue
		}
		_ = binary.Write(&b, binary.BigEndian, uint16(len(macGlyphNames)+len(custom))) //nolint:gosec // G115: a few glyphs.
		custom = append(custom, n)
	}
	for _, n := range custom {
		b.WriteByte(lb(len(n)))
		b.WriteString(n)
	}
	return b.Bytes()
}

// Glyph names of TeX's math fonts, of Adobe's list and of its uniXXXX
// forms read as their characters; size variants as their symbol; pieces
// of built-up delimiters as nothing.
func TestGlyphNamesOfMathFonts(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]rune{
		"lessequal": '≤', "element": '∈', "Rfractur": 'ℜ', "arrowright": '→', "braceleft": '{', "summationdisplay": '∑',
		"integraltext": '∫', "parenleftBig": '(', "bracketrightbigg": ']', "epsilon1": 'ϵ', "owner": '∋',
		"sixoldstyle": '6', "uni2264": '≤', "u1D53D": '𝔽', "phi.alt": 'φ', "lscript": 'ℓ', "parenlefttp": 0,
		"nosuchglyph": 0,
	} {
		if got := glyphRune(name); got != want {
			t.Errorf("glyphRune(%q) = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]bool{"parenlefttp": true, "braceex": true, "arrowvertex": true, "vextendsingle": true,
		"bracehtipdownleft": true, "lessequal": false, "index": false, "nosuchglyph": false} {
		if got := isPiece(name); got != want {
			t.Errorf("isPiece(%q) = %v, want %v", name, got, want)
		}
	}
	for name, want := range map[string]string{"t_i": "ti", "f_f_i.alt": "ffi", "fi": "fi", "uniFB01": "fi", "uniFB00.sc": "ff",
		"uni00660074": "ft", "uni0066007": "", "uni0066zzzz": "", "f": "", "a_nosuch": "", "a_b_c_d_e": ""} {
		if got := ligatureName(name); got != want {
			t.Errorf("ligatureName(%q) = %q, want %q", name, got, want)
		}
	}
}

// A slash glyph before a relation negates it; before anything else it
// becomes the combining slash after it, and alone a plain slash.
func TestNegate(t *testing.T) {
	t.Parallel()
	n := string(negation)
	for in, want := range map[string]string{
		"x " + n + "∈ A": "x ∉ A", "a " + n + " = b": "a ≠ b", n + "q": "q" + n, "end " + n: "end /", n + n + "=": "/≠",
		"plain": "plain", "x /∈ A": "x ∉ A", "A /⊆ B": "A ⊈ B", "a /= b": "a /= b", "<br/>": "<br/>", "1/2": "1/2",
		"end /": "end /",
	} {
		if got := negate(in); got != want {
			t.Errorf("negate(%q) = %q, want %q", in, got, want)
		}
	}
}

// Blackboard and Fraktur fonts read their letter glyphs in their own
// alphabets; other fonts and other characters stay.
func TestFontAlphabet(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		font string
		in   string
		want string
	}{
		{"ABCDEF+MSBM10", "RNZCkAx1", "ℝℕℤℂ𝕜𝔸𝕩1"},
		{"bbm10", "Q", "ℚ"},
		{"EUFM10", "gRA", "𝔤ℜ𝔄"},
		{"CMR10", "R", "R"},
	} {
		a := fontAlphabet(tc.font)
		var b strings.Builder
		for _, r := range tc.in {
			b.WriteRune(a.letter(r))
		}
		if b.String() != tc.want {
			t.Errorf("%s: %q gives %q, want %q", tc.font, tc.in, b.String(), tc.want)
		}
	}
}

// cmsy is the part of TeX's math symbol font (cmsy10) a formula uses.
var cmsy = map[int]string{
	0x00: "minus", 0x14: "lessequal", 0x15: "greaterequal", 0x21: "arrowright", 0x32: "element", 0x36: "negationslash",
	0x66: "braceleft", 0x67: "braceright", 0x6e: "backslash", 0x5b: "union", 0x5c: "intersection", 0x30: "prime",
}

// cmmi is the part of TeX's math italic font (cmmi10) a formula uses.
var cmmi = map[int]string{
	0x0b: "alpha", 0x1e: "phi", 0x27: "phi1", 0x3b: "comma", 0x3a: "period", 0x50: "P", 0x51: "Q", 0x6e: "n", 0x78: "x",
	0x3c: "less", 0x3d: "slash",
}

// A LaTeX formula set in Type 1 math fonts without ToUnicode or an
// /Encoding keeps its symbols (a slash over a relation negates it, as
// LaTeX sets "∉"): the codes read through the encoding
// vector of each embedded font program (Type 1, CFF and TrueType), as
// the PDF viewer draws them.
func TestPDFMathFontBuiltinEncoding(t *testing.T) {
	t.Parallel()
	sy, sy1 := type1Prog("CMSY10", cmsy)
	bb, bb1 := type1Prog("MSBM10", map[int]string{0x52: "R", 0x43: "C", 0x4e: "N"})
	ex, ex1 := type1Prog("CMEX10", map[int]string{0x58: "summationdisplay", 0x30: "parenlefttp", 0x00: "parenleftbig"})
	mi := func(p *pdfB, variant string) string {
		names := []string{".notdef"}
		var codes []int
		for c := range cmmi {
			codes = append(codes, c)
		}
		sort.Ints(codes)
		for _, c := range codes {
			names = append(names, cmmi[c])
		}
		switch variant {
		case "cff format 0":
			enc := []byte{0, lb(len(codes))}
			for _, c := range codes {
				enc = append(enc, lb(c))
			}
			return embedded(p, "Type1", "ABCDEF+CMMI10", "FontFile3", cffProg(names, 0, enc, nil), 4, "", "/Subtype /Type1C")
		case "cff format 1 with supplement":
			// Ranges for all codes but the last, which a supplement names.
			enc := []byte{0x81, lb(len(codes) - 1)}
			for _, c := range codes[:len(codes)-1] {
				enc = append(enc, lb(c), 0)
			}
			last := slices.Index(cffStandardStrings, cmmi[codes[len(codes)-1]])
			if last < 0 {
				last = len(cffStandardStrings) // the first custom string
			}
			enc = append(enc, 1, lb(codes[len(codes)-1]), hb(last), lb(last))
			return embedded(p, "Type1", "ABCDEF+CMMI10", "FontFile3", cffProg(names, 2, enc, []byte{139, 139, 12, 7}), 4, "",
				"/Subtype /Type1C")
		default: // a symbolic TrueType font with a (3,0) cmap and glyph names
			m := map[uint32]uint16{}
			for i, c := range codes {
				m[0xf000+uint32(c)] = uint16(i + 1) //nolint:gosec // G115: a few glyphs.
			}
			prog := sfntProg(map[string][]byte{"cmap": cmapTable(map[string][]byte{"3,0": cmap4Sub(m, nil)}), "post": postTable(names)})
			return embedded(p, "TrueType", "ABCDEF+CMMI10", "FontFile2", prog, 4, "", "")
		}
	}
	for _, variant := range []string{"cff format 0", "cff format 1 with supplement", "truetype"} {
		t.Run(variant, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			fonts := []string{
				helv,
				embedded(p, "Type1", "ABCDEF+CMSY10", "FontFile", sy, 4, "", fmt.Sprintf("/Length1 %d", sy1)),
				mi(p, variant),
				embedded(p, "Type1", "ABCDEF+MSBM10", "FontFile", bb, 4, "", fmt.Sprintf("/Length1 %d", bb1)),
				embedded(p, "Type1", "ABCDEF+CMEX10", "FontFile", ex, 4, "", fmt.Sprintf("/Length1 %d", ex1)),
			}
			content := "BT /F1 10 Tf 72 700 Td (for all 0 ) Tj /F2 10 Tf (\\024) Tj /F3 10 Tf ( n ) Tj /F2 10 Tf (\\024) Tj " +
				"/F1 10 Tf ( 6 and ) Tj /F3 10 Tf (P\\073Q ) Tj /F2 10 Tf (\\062) Tj /F4 10 Tf ( R) Tj ET\n" +
				"BT /F3 10 Tf 72 680 Td (x ) Tj /F2 10 Tf (\\066\\062) Tj /F4 10 Tf ( N) Tj /F3 10 Tf ( \\036 ) Tj " +
				"/F2 10 Tf (\\041) Tj /F4 10 Tf ( C ) Tj /F2 10 Tf (\\156 \\146) Tj /F1 10 Tf (0) Tj /F2 10 Tf (\\147) Tj ET\n" +
				"BT /F5 10 Tf 72 660 Td (\\130\\060\\000) Tj /F3 10 Tf ( x) Tj ET\n" +
				"BT /F3 10 Tf 72 640 Td (x \\075) Tj /F2 10 Tf (\\062) Tj /F3 10 Tf ( P) Tj ET\n"
			got := readAll(t, extract(t, fontsPDF(t, p, content, fonts...)))
			for _, want := range []string{"for all 0 ≤ n ≤ 6 and P,Q ∈ ℝ", "x ∉ ℕ ϕ → ℂ \\ {0}", "∑( x", "x ∉ P"} {
				if !strings.Contains(got, want) {
					t.Errorf("got %q, want %q", got, want)
				}
			}
		})
	}
}

// What the PDF says wins over the font program: a named encoding, a
// /Differences entry and, outside TeX's math fonts, a ToUnicode entry (in
// a TeX math font a glyph name the TeX tables read wins over it,
// TestTeXGlyphNameOverToUnicode); a program in StandardEncoding or with
// an unknown glyph name leaves the code as the PDF's encoding reads it.
func TestPDFFontProgramYields(t *testing.T) {
	t.Parallel()
	sy, sy1 := type1Prog("CMSY10", map[int]string{0x32: "element", 0x41: "nosuchglyph", 0x42: "lessequal"})
	std := []byte("%!PS-AdobeFont-1.0: Foo\n/Encoding StandardEncoding def\ncurrentfile eexec\n\x00")
	none := []byte("%!PS-AdobeFont-1.0: Foo\n/FontName /Foo def\ncurrentfile eexec\n\x00")
	notdef := []byte("%!PS-AdobeFont-1.0: Foo\n/Encoding 256 array\ndup 50 /.notdef put\nreadonly def\ncurrentfile eexec\n")
	length := fmt.Sprintf("/Length1 %d", sy1)
	cmap := "begincmap\n1 begincodespacerange <00> <FF> endcodespacerange\n1 beginbfchar <42> <2265> endbfchar\nendcmap\n"
	for _, tc := range []struct {
		name  string
		font  func(p *pdfB) string
		wants string
	}{
		{"builtin", func(p *pdfB) string { return embedded(p, "Type1", "CMSY10", "FontFile", sy, 4, "", length) }, "∈A≤"},
		{"named encoding", func(p *pdfB) string {
			return embedded(p, "Type1", "CMSY10", "FontFile", sy, 4, "/Encoding /WinAnsiEncoding", length)
		}, "2AB"},
		{"differences", func(p *pdfB) string {
			return embedded(p, "Type1", "CMSY10", "FontFile", sy, 4, "/Encoding << /Differences [50 /two] >>", length)
		}, "2A≤"},
		{"tounicode", func(p *pdfB) string {
			return embedded(p, "Type1", "Foo", "FontFile", sy, 4, fmt.Sprintf("/ToUnicode %d 0 R", p.stream("", []byte(cmap), false)),
				length)
		}, "∈A≥"},
		{"tounicode in a TeX math font", func(p *pdfB) string {
			return embedded(p, "Type1", "CMSY10", "FontFile", sy, 4, fmt.Sprintf("/ToUnicode %d 0 R", p.stream("", []byte(cmap), false)),
				length)
		}, "∈A≤"},
		{"standard program", func(p *pdfB) string { return embedded(p, "Type1", "Foo", "FontFile", std, 4, "", "") }, "2AB"},
		{"no encoding in program", func(p *pdfB) string { return embedded(p, "Type1", "Foo", "FontFile", none, 4, "", "") }, "2AB"},
		{"only notdef", func(p *pdfB) string { return embedded(p, "Type1", "Foo", "FontFile", notdef, 4, "", "/Length1 9999") }, "2AB"},
		{"no descriptor", func(*pdfB) string { return "<< /Type /Font /Subtype /Type1 /BaseFont /Foo >>" }, "2AB"},
		{"broken program stream", func(p *pdfB) string {
			fd := p.add(fmt.Sprintf("<< /Type /FontDescriptor /FontFile %d 0 R >>",
				p.add("<< /Filter /FlateDecode /Length 3 >>\nstream\nxyz\nendstream")))
			return fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /Foo /FontDescriptor %d 0 R >>", fd)
		}, "2AB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			got := readAll(t, extract(t, fontsPDF(t, p, "BT /F1 10 Tf 72 700 Td (2AB) Tj ET\n", tc.font(p))))
			if !strings.Contains(got, tc.wants) {
				t.Errorf("got %q, want %q", got, tc.wants)
			}
		})
	}
}

// Broken or hostile font programs give no names and never panic.
func TestFontProgramsBroken(t *testing.T) {
	t.Parallel()
	good := cffProg([]string{".notdef", "alpha", "beta"}, 0, []byte{0, 2, 0x61, 0x62}, nil)
	if pn := cffNames(good); pn == nil || pn.names[0x61] != "alpha" || pn.names[0x62] != "beta" {
		t.Fatalf("good CFF: %v", pn)
	}
	for i := range good {
		_ = cffNames(good[:i])
		bad := slices.Clone(good)
		bad[i] ^= 0xff
		_ = cffNames(bad)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"standard encoding", cffProg([]string{".notdef", "a"}, 0, nil, nil)},
		{"cid font", cffProg([]string{".notdef", "a"}, 0, []byte{0, 1, 0x61}, []byte{139, 139, 139, 12, 30})},
		{"unknown encoding format", cffProg([]string{".notdef", "a"}, 0, []byte{5, 1, 0x61}, nil)},
		{"unknown charset format", cffProg([]string{".notdef", "a"}, 7, []byte{0, 1, 0x61}, nil)},
		{"not cff", []byte("%!PS")},
	} {
		if pn := cffNames(tc.data); pn != nil && pn.names[0x61] != "" {
			t.Errorf("%s: names %v", tc.name, pn.names[0x61])
		}
	}
	// The ISOAdobe charset (offset 0) names glyphs by the standard
	// strings in order; the expert charsets name none.
	c, ok := parseCFF(cffProg([]string{".notdef", "space", "exclam"}, 0, nil, nil))
	if !ok {
		t.Fatal("parseCFF")
	}
	c.charset = 0
	if names := c.glyphNames(); len(names) != 3 || names[2] != "exclam" {
		t.Errorf("ISOAdobe charset: %v", names)
	}
	c.charset = 1
	if c.glyphNames() != nil {
		t.Error("expert charset has names")
	}
	for _, b := range [][]byte{{247, 0}, {251, 0}, {28, 1, 0}, {29, 0, 0, 1, 0}, {30, 0x12, 0xff}, {30, 0x12}, {255}} {
		_, _ = cffOperand(b)
	}
	if v, n := cffOperand([]byte{28, 0xff, 0xfe}); v != -2 || n != 3 {
		t.Errorf("int16 operand %v %d", v, n)
	}
	if v, n := cffOperand([]byte{251, 0}); v != -108 || n != 2 {
		t.Errorf("negative operand %v %d", v, n)
	}
	if _, n := cffOperand([]byte{30, 0x1a, 0x2f}); n != 3 {
		t.Errorf("real operand length %d", n)
	}
	tt := sfntProg(map[string][]byte{
		"cmap": cmapTable(map[string][]byte{"3,0": cmap4Sub(map[uint32]uint16{0xf041: 1}, nil)}),
		"post": postTable([]string{".notdef", "lessequal"}),
	})
	if pn := sfntNames(tt, nil, true); pn == nil || pn.names[0x41] != "lessequal" {
		t.Fatalf("good TrueType: %v", pn)
	}
	for i := range tt {
		_ = sfntNames(tt[:i], nil, true)
		bad := slices.Clone(tt)
		bad[i] ^= 0xff
		_ = sfntNames(bad, nil, true)
	}
	post3 := []byte{0, 3, 0, 0}
	if sfntNames(sfntProg(map[string][]byte{"post": append(post3, make([]byte, 28)...)}), nil, true) != nil {
		t.Error("post format 3 has names")
	}
	if postNames(slices.Concat(postTable([]string{"a"})[:32], []byte{0xff, 0xff})) != nil {
		t.Error("a post table with too many glyphs")
	}
	if type1Names([]byte("/Encoding 256 array\ndup 300 /a put\nreadonly def"), 0) != nil {
		t.Error("a code past 255")
	}
}

// The cmap subtables of formats 0, 4 (with deltas and with a glyph id
// array) and 6 map codes to glyphs; codes outside them map to none.
func TestCmapLookup(t *testing.T) {
	t.Parallel()
	f0 := append([]byte{0, 0, 1, 6, 0, 0}, make([]byte, 256)...)
	f0[6+0x41] = 7
	f6 := []byte{0, 6, 0, 14, 0, 0, 0, 0x40, 0, 2, 0, 3, 0, 9}
	f4 := cmap4Sub(map[uint32]uint16{0x20: 5, 0x2264: 6}, map[uint32]uint16{0x61: 10, 0x62: 0, 0x63: 12})
	for _, tc := range []struct {
		name string
		t    []byte
		c    uint32
		want uint16
	}{
		{"f0", f0, 0x41, 7}, {"f0 out", f0, 0x141, 0},
		{"f6", f6, 0x41, 9}, {"f6 first", f6, 0x40, 3}, {"f6 out", f6, 0x42, 0},
		{"f4 delta", f4, 0x20, 5}, {"f4 wide", f4, 0x2264, 6}, {"f4 array", f4, 0x63, 12}, {"f4 array zero", f4, 0x62, 0},
		{"f4 gap", f4, 0x30, 0}, {"f4 past", f4, 0x10000, 0}, {"short", []byte{0, 4}, 1, 0}, {"f6 short", f6[:8], 0x41, 0},
		{"unknown format", []byte{0, 12, 0, 0, 0, 0}, 1, 0},
	} {
		if got := cmapLookup(tc.t, tc.c); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

// cffTag is the tag of an OpenType font's CFF table.
const cffTag = "CFF\x20"

// brokenStream is a font file stream whose data does not inflate.
func brokenStream(p *pdfB, dict string) int {
	return p.add("<< " + dict + " /Filter /FlateDecode /Length 3 >>\nstream\nxyz\nendstream")
}

// A TrueType or OpenType program names the glyph each code shows: in a
// symbolic font without an encoding those names are its text (through
// the symbol or the Mac cmap, or a CFF charset in an OpenType font); in
// any font a glyph named as a ligature ("f_t", reached by the Unicode
// cmap) reads as its letters. Programs that do not inflate, and
// descriptors without one, leave the PDF's encoding.
func TestPDFTrueTypeGlyphNames(t *testing.T) {
	t.Parallel()
	mac := append([]byte{0, 0, 1, 6, 0, 0}, make([]byte, 256)...)
	mac[6+0x41], mac[6+0x42] = 1, 2
	names := []string{".notdef", "element", "lessequal"}
	symbolic := sfntProg(map[string][]byte{"cmap": cmapTable(map[string][]byte{"1,0": mac}), "post": postTable(names)})
	otf := sfntProg(map[string][]byte{
		"cmap": cmapTable(map[string][]byte{"3,0": cmap4Sub(map[uint32]uint16{0x41: 1, 0xf042: 2}, nil)}),
		cffTag: cffProg(names, 1, nil, nil),
	})
	lig := sfntProg(map[string][]byte{
		"cmap": cmapTable(map[string][]byte{"3,1": cmap4Sub(map[uint32]uint16{0x41: 1, 0x42: 2}, nil)}),
		"post": postTable([]string{".notdef", "f_t", "B"}),
	})
	for _, tc := range []struct {
		name string
		font func(p *pdfB) string
		want string
	}{
		{"mac cmap", func(p *pdfB) string { return embedded(p, "TrueType", "MathSym", "FontFile2", symbolic, 4, "", "") }, "∈≤C"},
		{"opentype cff", func(p *pdfB) string {
			return embedded(p, "TrueType", "MathSym", "FontFile3", otf, 4, "", "/Subtype /OpenType")
		}, "∈≤C"},
		{"bare cff without own encoding", func(p *pdfB) string {
			return embedded(p, "Type1", "MathSym", "FontFile3", cffProg(names, 0, nil, nil), 4, "", "/Subtype /Type1C")
		}, "ABC"},
		{"ligature by unicode cmap", func(p *pdfB) string {
			return embedded(p, "TrueType", "Office", "FontFile2", lig, 32, "/Encoding /WinAnsiEncoding", "")
		}, "ftBC"},
		{"truetype does not inflate", func(p *pdfB) string {
			fd := p.add(fmt.Sprintf("<< /Type /FontDescriptor /Flags 4 /FontFile2 %d 0 R >>", brokenStream(p, "")))
			return fmt.Sprintf("<< /Type /Font /Subtype /TrueType /BaseFont /X /FontDescriptor %d 0 R >>", fd)
		}, "ABC"},
		{"cff does not inflate", func(p *pdfB) string {
			fd := p.add(fmt.Sprintf("<< /Type /FontDescriptor /Flags 4 /FontFile3 %d 0 R >>", brokenStream(p, "/Subtype /Type1C")))
			return fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /X /FontDescriptor %d 0 R >>", fd)
		}, "ABC"},
		{"descriptor without program", func(p *pdfB) string {
			fd := p.add("<< /Type /FontDescriptor /Flags 4 >>")
			return fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /X /FontDescriptor %d 0 R >>", fd)
		}, "ABC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			got := readAll(t, extract(t, fontsPDF(t, p, "BT /F1 10 Tf 72 700 Td (ABC) Tj ET\n", tc.font(p))))
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	for name, want := range map[string]rune{"coproductdisplay": '∐', "unionsqtext": '⨆', "nosuchbig": 0} {
		if got := glyphRune(name); got != want {
			t.Errorf("glyphRune(%q) = %q, want %q", name, got, want)
		}
	}
}

// Truncated parts of CFF and TrueType programs end the names there.
func TestFontProgramsTruncated(t *testing.T) {
	t.Parallel()
	if _, ok := parseCFF(cffProg([]string{".notdef", "a"}, 0, nil, []byte{255})); ok {
		t.Error("a broken operand parses")
	}
	c, ok := parseCFF(cffProg([]string{".notdef", "a", "b"}, 1, nil, nil))
	if !ok {
		t.Fatal("parseCFF")
	}
	c.data = c.data[:c.charset+3] // the format and part of the first range
	if names := c.glyphNames(); names == nil || names[1] != "" {
		t.Errorf("truncated charset: %v", names)
	}
	short := cffProg([]string{".notdef", "a"}, 0, []byte{1}, nil)
	if cffNames(short) != nil {
		t.Error("encoding format 1 without ranges")
	}
	post := postTable([]string{".notdef", "custom1", "custom2"})
	if names := postNames(post[:len(post)-3]); len(names) != 3 || names[1] != "custom1" || names[2] != "" {
		t.Errorf("truncated post names: %q", names)
	}
}

// A TeX math font whose ToUnicode writes each code as its own ASCII
// character reads by its glyph names instead ("&" is AMS "⊊", "N" the
// blackboard "ℕ"), whether the font is known by its name or by a glyph
// name only TeX's math fonts use; a ToUnicode entry that names a real
// symbol, the same letter, or any font that is no TeX math font keeps
// what ToUnicode says.
func TestPDFTeXMathFontIdentityToUnicode(t *testing.T) {
	t.Parallel()
	identity := "begincmap\n1 begincodespacerange <00> <FF> endcodespacerange\n4 beginbfchar <26> <0026> <4E> <004E> " +
		"<5A> <005A> <78> <0078> endbfchar\nendcmap\n"
	ams := map[int]string{0x26: "subsetnoteql", 0x4e: "N", 0x5a: "Z", 0x78: "x"}
	for _, tc := range []struct {
		name, font, cmap string
		enc              map[int]string
		extra, want      string
	}{
		{"msbm by name", "ABCDEF+MSBM10", identity, ams, "", " ⊊ ℕ ℤ"},
		{"by a tex glyph name", "ABCDEF+Foo", identity, ams, "", "x ⊊ N Z"},
		{"differences", "ABCDEF+MSBM7", identity, nil, "/Encoding << /Differences [38 /subsetnoteql 78 /N 90 /Z 120 /x] >>",
			" ⊊ ℕ ℤ"},
		{"real symbol kept", "ABCDEF+MSBM10", strings.Replace(identity, "<26> <0026>", "<26> <228A>", 1), ams, "", " ⊊ ℕ ℤ"},
		{"no tex font", "ABCDEF+Foo", identity, map[int]string{0x26: "ampersand", 0x4e: "N", 0x5a: "Z", 0x78: "endash"}, "",
			"x & N Z"},
		{"text font", "ABCDEF+CMR10", identity, map[int]string{0x26: "ampersand", 0x4e: "Eta", 0x5a: "Z", 0x78: "x"}, "",
			"x & N Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			enc := tc.enc
			if enc == nil {
				enc = map[int]string{0x41: "A"}
			}
			prog, l1 := type1Prog(tc.font, enc)
			extra := fmt.Sprintf("/ToUnicode %d 0 R %s", p.stream("", []byte(tc.cmap), false), tc.extra)
			font := embedded(p, "Type1", tc.font, "FontFile", prog, 4, extra, fmt.Sprintf("/Length1 %d", l1))
			got := readAll(t, extract(t, fontsPDF(t, p, "BT /F1 10 Tf 72 700 Td (x & N Z) Tj ET\n", font)))
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// A glyph name table without glyphs does not hide the names of the CFF
// table beside it.
func TestEmptyPostTableLeavesTheCFFNames(t *testing.T) {
	t.Parallel()
	tables := map[string][]byte{"post": postTable(nil), "cmap": cmapTable(map[string][]byte{"1,0": cmap4Sub(map[uint32]uint16{0x41: 1}, nil)})}
	tables["CFF "] = cffProg([]string{".notdef", "lessequal"}, 0, nil, nil)
	if pn := sfntNames(sfntProg(tables), nil, true); pn == nil || pn.names[0x41] != "lessequal" {
		t.Errorf("%+v", pn)
	}
}
