// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// pfont turns the codes of a PDF string into text.
type pfont struct {
	// codeLen is the bytes of a code: 1 for simple fonts, 2 (or what the
	// ToUnicode code space says) for composite (Type0) fonts.
	codeLen int
	toUni   map[uint32]string
	// enc is the encoding of a simple font; nil when unknown.
	enc *[256]rune
	// widths in text space units per 1 of font size.
	widths map[uint32]float64
	dw     float64
	// spaceCode is the code of a space (word spacing applies to it).
	spaceCode uint32
	// multi are the codes whose glyph name names several letters
	// (t_i, f_f_i: ligatures).
	multi map[uint32]string
	// sym is the table of a symbol font (Wingdings, Symbol,
	// ZapfDingbats) by code, symOther what its other codes show (0:
	// read them as usual).
	sym      map[byte]rune
	symOther rune
	// ligs are the codes that ToUnicode names as one letter while their
	// width is that of a ligature (ligGuess).
	ligs map[uint32]ligGuess
	// bold: the font's name says it is a bold face.
	bold bool
	// hang: a math extension font of TeX, whose glyphs hang below the
	// point they are shown at (a big operator's or delimiter's top);
	// texMath: a math font of TeX, whose radical sign hangs so too.
	hang, texMath bool
	// named are the codes whose glyph the embedded font program names
	// as one character: never a ligature.
	named map[uint32]bool
}

// ligGuess is a ligature read from a glyph's width: sure when another
// code of the font shows the same letter at its own, different width.
type ligGuess struct {
	text string
	sure bool
}

// maxCMapEntries bounds one ToUnicode map.
const maxCMapEntries = 70_000

// font loads the font of a resource dictionary entry (cached per object).
func (f *pdfFile) font(v any, cache map[any]*pfont) *pfont {
	key := any(nil)
	if r, ok := v.(pref); ok {
		key = r
		if ft, have := cache[key]; have {
			return ft
		}
	}
	d := f.dict(v)
	ft := &pfont{codeLen: 1, dw: 0.5, spaceCode: 32}
	sub := f.name(d["Subtype"])
	var se simpleEnc
	if sub == "Type0" {
		ft.codeLen, ft.dw, ft.spaceCode = 2, 1, 0xffffffff
		if desc := f.array(d["DescendantFonts"]); len(desc) > 0 {
			dd := f.dict(desc[0])
			if w, ok := asFloat(f.resolve(dd["DW"])); ok {
				ft.dw = w / 1000
			}
			ft.widths = f.cidWidths(f.array(dd["W"]))
		}
		if enc := f.name(d["Encoding"]); enc != "" && enc != "Identity-H" && enc != "Identity-V" {
			// A predefined CMap (UniJIS-UCS2-H, ...) other than Identity:
			// two-byte codes are the usual case for them too.
			ft.codeLen = 2
		}
	} else {
		se = f.simpleEncoding(d)
		ft.enc, ft.multi, ft.named = se.enc, se.multi, se.named
		scale := 0.001
		if sub == "Type3" {
			if m := f.array(d["FontMatrix"]); len(m) > 0 {
				if s, ok := asFloat(f.resolve(m[0])); ok && s > 0 && s < 1 {
					scale = s
				}
			}
		}
		first, _ := asInt(f.resolve(d["FirstChar"]))
		if ws := f.array(d["Widths"]); len(ws) > 0 && len(ws) <= 256 {
			ft.widths = make(map[uint32]float64, len(ws))
			for i, w := range ws {
				if x, ok := asFloat(f.resolve(w)); ok {
					ft.widths[uint32(first)+uint32(i)] = x * scale //nolint:gosec // G115: codes are 32-bit.
				}
			}
		}
	}
	if s, ok := f.resolve(d["ToUnicode"]).(*pstream); ok {
		if data, err := f.decode(s); err == nil {
			ft.toUni, ft.codeLen = parseCMap(data, ft.codeLen)
		}
	}
	ft.preferGlyphNames(se)
	bf := string(f.name(d["BaseFont"]))
	if sub == "Type0" {
		if desc := f.array(d["DescendantFonts"]); len(desc) > 0 && bf == "" {
			bf = string(f.name(f.dict(desc[0])["BaseFont"]))
		}
	}
	ft.sym, ft.symOther = symbolFont(bf)
	ft.bold = reBoldFont.MatchString(bf)
	ft.hang = reTeXExtension.MatchString(bf) || extensionGlyphs(se.glyphs)
	ft.texMath = se.texMath
	ft.guessLigatures(familyMetrics(bf))
	if key != nil {
		cache[key] = ft
	}
	return ft
}

// cidWidths reads a /W array: "c [w1 w2 ...]" and "cfirst clast w".
func (f *pdfFile) cidWidths(w []any) map[uint32]float64 {
	out := map[uint32]float64{}
	for i := 0; i < len(w) && len(out) < maxCMapEntries; {
		c, ok := asInt(f.resolve(w[i]))
		if !ok || i+1 >= len(w) {
			break
		}
		if arr, isArr := f.resolve(w[i+1]).([]any); isArr {
			for k, x := range arr {
				if v, ok := asFloat(f.resolve(x)); ok {
					out[uint32(c)+uint32(k)] = v / 1000 //nolint:gosec // G115: codes are 32-bit.
				}
			}
			i += 2
			continue
		}
		if i+2 >= len(w) {
			break
		}
		last, _ := asInt(f.resolve(w[i+1]))
		v, _ := asFloat(f.resolve(w[i+2]))
		for k := c; k <= last && k-c < maxCMapEntries; k++ {
			out[uint32(k)] = v / 1000 //nolint:gosec // G115: codes are 32-bit.
		}
		i += 3
	}
	return out
}

// reBoldFont: the name of a bold face ("Helvetica-Bold", "ABCDEF+Arial,Bold",
// "Roboto-Black", "LMRomanDemi10", TeX's "CMBX12").
var reBoldFont = regexp.MustCompile(`(?i)bold|black|heavy|semibold|demi|^(?:[A-Z]{6}\+)?(?:CM|LM)(?:BX|SSBX|B)\d+$`)

// reTeXText: the text fonts of Computer Modern and Latin Modern in their
// built-in (OT1) encoding.
var reTeXText = regexp.MustCompile(`^(?:[A-Z]{6}\+)?(?:CM|LM)(?:R|BX|TI|SL|SS|SSBX|SSI|TT|CSC|B|BXTI|DUNH|FIB|FF|U|VTT|ITT|SLTT|TEX|SSDC|SSQ|SSQI)\d+$`)

// reTeXExtension: the math extension fonts of TeX (Computer Modern,
// Latin Modern, the txfonts and pxfonts, esint), a subset prefix aside.
// TeX sets their glyphs with the reference point at the top: a big
// operator hangs below the point it is shown at.
var reTeXExtension = regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:cmex|lmex|txex|pxex|esint|LMMathExtension)`)

// reExtensionGlyph: the size variants and pieces only a math extension
// font names ("summationtext", "integraldisplay", "parenleftBigg").
var reExtensionGlyph = regexp.MustCompile(`(?:big|Big|bigg|Bigg|display|text)$`)

// extensionGlyphs tells whether a font's glyph names are those of a
// math extension font: a size variant of a symbol, or a piece of one.
func extensionGlyphs(names map[uint32]string) bool {
	for _, n := range names {
		if rePiece.MatchString(n) || reExtensionGlyph.MatchString(n) && texGlyphRune(n) != 0 {
			return true
		}
	}
	return false
}

// simpleEnc is how a simple font's codes read by its encoding.
type simpleEnc struct {
	// enc is the code-to-character table.
	enc *[256]rune
	// multi are the codes whose glyph is a ligature by its name, from
	// /Differences or the font program; named the codes whose glyph the
	// font program names as one character (no ligature, whatever its
	// width).
	multi map[uint32]string
	named map[uint32]bool
	// byName are the characters of the codes whose glyph the PDF's
	// /Differences or the font program's own encoding names, glyphs
	// those names, and family the font's family of TeX's per-font
	// readings (texFamily).
	byName map[uint32]rune
	glyphs map[uint32]string
	family string
	// texMath: a math font of TeX (by its name or by a glyph name only
	// TeX's math fonts use).
	texMath bool
}

// simpleEncoding is the code-to-character table of a simple font: its
// /Encoding (a name, or a base with /Differences), else the encoding of
// its embedded font program (glyph names: TeX's math fonts keep "≤" and
// "∈" there), else a guess from its type and name.
func (f *pdfFile) simpleEncoding(d pdict) simpleEnc {
	enc := new([256]rune)
	var (
		multi  map[uint32]string
		named  map[uint32]bool
		byName = map[uint32]rune{}
		glyphs = map[uint32]string{}
	)
	base := "StandardEncoding"
	if f.name(d["Subtype"]) == "TrueType" {
		base = "WinAnsiEncoding"
	}
	bf := string(f.name(d["BaseFont"]))
	if d["Encoding"] == nil && reTeXText.MatchString(bf) {
		base = "OT1"
	}
	var diffs []any
	ownBase := true
	switch e := f.resolve(d["Encoding"]).(type) {
	case pname:
		base, ownBase = string(e), false
	case pdict:
		if b := f.name(e["BaseEncoding"]); b != "" {
			base, ownBase = string(b), false
		}
		diffs = f.array(e["Differences"])
	}
	switch base {
	case "WinAnsiEncoding":
		for i := range 256 {
			enc[i] = latin1(byte(i))
		}
	case "MacRomanEncoding":
		for i := range 128 {
			enc[i] = rune(i)
		}
		copy(enc[128:], macRoman)
	default:
		for i := 32; i < 127; i++ {
			enc[i] = rune(i)
		}
		enc['\''], enc['`'] = '’', '‘'
		for c, r := range standardHigh {
			enc[c] = r
		}
		if base == "OT1" {
			for c, r := range ot1 {
				enc[c] = r
			}
		}
	}
	alpha := fontAlphabet(bf)
	fam := texFamily(bf)
	// A font of a TeX family or alphabet is a TeX math font by its name,
	// also when its subset holds no glyph name only TeX uses (the
	// capitals of a symbol font and a bar: \mathcal{G}_n).
	texMath := reTeXMath.MatchString(bf) || fam != "" || alpha != alphaPlain
	noteName := func(c int, name string, r rune) {
		if isTeXGlyphName(name) {
			texMath = true
		}
		if r != 0 {
			byName[uint32(c)] = r    //nolint:gosec // G115: codes are one byte.
			glyphs[uint32(c)] = name //nolint:gosec // G115: codes are one byte.
		}
	}
	addMulti := func(c int, name string) {
		if t := ligatureName(name); t != "" {
			if multi == nil {
				multi = map[uint32]string{}
			}
			multi[uint32(c)] = t //nolint:gosec // G115: codes are one byte.
		}
	}
	diffed := map[int]bool{}
	code := 0
	for _, v := range diffs {
		switch x := f.resolve(v).(type) {
		case int64:
			code = int(x)
		case float64:
			code = int(x)
		case pname:
			if code >= 0 && code < 256 {
				diffed[code] = true
				enc[code] = alpha.letter(fontGlyphRune(fam, string(x)))
				if m := reCodeName.FindStringSubmatch(string(x)); m != nil && m[1] == strconv.Itoa(code) {
					enc[code] = t1Rune(code)
				}
				noteName(code, string(x), enc[code])
				addMulti(code, string(x))
			}
			code++
		}
	}
	done := func() simpleEnc {
		return simpleEnc{enc: enc, multi: multi, named: named, byName: byName, glyphs: glyphs, family: fam, texMath: texMath}
	}
	if f.name(d["Subtype"]) == "Type3" {
		return done()
	}
	pn := f.programNames(d, enc)
	if pn == nil {
		return done()
	}
	for c, name := range pn.names {
		if name == "" || diffed[c] {
			continue
		}
		addMulti(c, name)
		r := alpha.letter(fontGlyphRune(fam, name))
		if r != 0 && ligatureName(name) == "" {
			if named == nil {
				named = map[uint32]bool{}
			}
			named[uint32(c)] = true
		}
		if !pn.builtin || !ownBase {
			continue
		}
		noteName(c, name, r)
		switch {
		case r != 0:
			enc[c] = r
		case isPiece(name):
			enc[c] = 0
		}
	}
	return done()
}

// reTeXMath: the math and symbol fonts of TeX (Computer Modern, Latin
// Modern, the AMS fonts and the usual symbol packages), a subset prefix
// aside.
var reTeXMath = regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:cm(?:sy|bsy|mi|mib|ex)|lm(?:sy|bsy|mi|mib|ex)|msam|msbm|eufm|eufb|` +
	`rsfs|stmary|wasy|esint|bbm|bbold|dsrom|txsy|pxsy|txex|pxex)`)

// preferGlyphNames reads the codes of a TeX math font by their glyph
// names over its ToUnicode in two cases. A glyph name the generated
// tables read (texTabled) always wins: pdfTeX writes its ToUnicode from
// one list for all fonts and reads msbm's "followsorequal" (\succapprox,
// ⪸) as msam's ≿, msbm's "kappa" (\varkappa, ϰ) as κ and msam's
// "triangle" (\vartriangle, ▵) as cmsy's △. Any other glyph name wins
// where the ToUnicode gives a plain ASCII letter, digit, sign, space or
// control character that it contradicts: producers that write the code
// itself as its character read AMS "⫋" (code 0x26) as "&", the
// blackboard "ℕ" as "N" and cmsy "≤" (code 0x14) as a control character.
// Outside TeX's math fonts the ToUnicode stands.
func (ft *pfont) preferGlyphNames(se simpleEnc) {
	if !se.texMath {
		return
	}
	for c, t := range ft.toUni {
		r, ok := se.byName[c]
		switch {
		case !ok || t == string(r):
		case texTabled(se.family, se.glyphs[c]), len(t) == 1 && t[0] <= '~':
			ft.toUni[c] = string(r)
		}
	}
}

// reCodeName: glyph names that are their code ("a228"), as the bitmap
// (Type3) fonts pdfTeX makes from METAFONT have them; the code is then
// one of TeX's T1 (Cork) encoding, the usual one for German text.
var reCodeName = regexp.MustCompile(`^a(\d{1,3})$`)

// t1Rune is the character of a code of TeX's T1 encoding.
func t1Rune(c int) rune {
	switch {
	case c >= 0x1b && c <= 0x1f:
		return []rune("ﬀﬁﬂﬃﬄ")[c-0x1b]
	case c == 0x15:
		return '–'
	case c == 0x16:
		return '—'
	case c == 0x10:
		return '“'
	case c == 0x11:
		return '”'
	case c == '\'':
		return '’'
	case c == '`':
		return '‘'
	case c == 0x7f:
		return '-'
	case c >= 0x20 && c < 0x7f:
		return rune(c)
	case c == 0xd7:
		return 'Œ'
	case c == 0xf7:
		return 'œ'
	case c == 0xff:
		return 'ß'
	case c >= 0xc0:
		return rune(c) //nolint:gosec // G115: one byte.
	}
	return 0
}

// parseCMap reads the bfchar and bfrange entries of a ToUnicode CMap and
// the code length of its code space.
func parseCMap(data []byte, codeLen int) (map[uint32]string, int) {
	out := map[uint32]string{}
	l := &lexer{b: data}
	var ops []any
	mode := ""
	for len(out) < maxCMapEntries {
		v, ok := l.object(0)
		if !ok {
			break
		}
		kw, isKw := v.(pkeyword)
		if !isKw {
			ops = append(ops, v)
			if len(ops) > 3 {
				ops = ops[len(ops)-3:]
			}
			if mode == "space" && len(ops) == 2 {
				if s, ok := ops[0].(pstring); ok && len(s) >= 1 && len(s) <= 4 {
					codeLen = len(s)
				}
				ops = ops[:0]
			}
			if mode == "char" && len(ops) == 2 {
				src, ok1 := ops[0].(pstring)
				dst, ok2 := ops[1].(pstring)
				if ok1 && ok2 {
					out[code(src)] = utf16BE(dst)
				}
				ops = ops[:0]
			}
			if mode == "range" && len(ops) == 3 {
				cmapRange(out, ops)
				ops = ops[:0]
			}
			continue
		}
		ops = ops[:0]
		switch kw {
		case "begincodespacerange":
			mode = "space"
		case "beginbfchar":
			mode = "char"
		case "beginbfrange":
			mode = "range"
		case "endcodespacerange", "endbfchar", "endbfrange":
			mode = ""
		}
	}
	return out, codeLen
}

func cmapRange(out map[uint32]string, ops []any) {
	lo, ok1 := ops[0].(pstring)
	hi, ok2 := ops[1].(pstring)
	if !ok1 || !ok2 {
		return
	}
	a, b := code(lo), code(hi)
	if b < a || b-a > maxCMapEntries {
		return
	}
	switch dst := ops[2].(type) {
	case pstring:
		base := []rune(utf16BE(dst))
		if len(base) == 0 {
			return
		}
		for c := a; c <= b && len(out) < maxCMapEntries; c++ {
			rs := append([]rune{}, base...)
			rs[len(rs)-1] += rune(c - a) //nolint:gosec // G115: ranges are capped at maxCMapEntries.
			out[c] = string(rs)
		}
	case []any:
		for i, d := range dst {
			if s, ok := d.(pstring); ok && a+uint32(i) <= b {
				out[a+uint32(i)] = utf16BE(s)
			}
		}
	}
}

func code(b []byte) uint32 {
	var c uint32
	for _, x := range b[:min(len(b), 4)] {
		c = c<<8 | uint32(x)
	}
	return c
}

func utf16BE(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	if len(b) == 1 {
		return string(rune(b[0]))
	}
	return string(utf16.Decode(u))
}

// glyph is one decoded code.
type glyph struct {
	code  uint32
	text  string
	known bool
}

// decode splits a string into codes and their text.
func (ft *pfont) decode(s []byte, out []glyph) []glyph {
	n := max(ft.codeLen, 1)
	for i := 0; i < len(s); i += n {
		c := code(s[i:min(i+n, len(s))])
		if t, ok := ft.multi[c]; ok {
			out = append(out, glyph{code: c, text: t, known: true})
			continue
		}
		if r := ft.symbol(c); r != 0 {
			out = append(out, glyph{code: c, text: string(r), known: true})
			continue
		}
		if t, ok := ft.toUni[c]; ok {
			out = append(out, glyph{code: c, text: t, known: true})
			continue
		}
		if ft.enc != nil && c < 256 {
			if r := ft.enc[c]; r != 0 {
				out = append(out, glyph{code: c, text: string(r), known: true})
				continue
			}
		}
		out = append(out, glyph{code: c})
	}
	return out
}

// symbol is the character of a code of a symbol font, 0 for a font
// that is none or a code it shows as usual. A symbol font's ToUnicode
// often names the code in the private use area (U+F0xx) or as the Latin
// letter of its byte ("à" for the arrow at 0xE0): the table wins, by
// that byte (a composite font's codes are glyph numbers). A ToUnicode
// that names another character is taken as it is.
func (ft *pfont) symbol(c uint32) rune {
	if ft.sym == nil {
		return 0
	}
	b := c
	if t, ok := ft.toUni[c]; ok {
		switch r := []rune(t); {
		case len(r) != 1:
		case r[0] >= 0xf000 && r[0] <= 0xf0ff:
			b = uint32(r[0]) - 0xf000
		case r[0] <= 0xff:
			// The byte as a Latin letter; in a composite font the code
			// is a glyph number, so this is the only byte there is.
			b = uint32(r[0])
		default:
			return 0 // a real symbol: the ToUnicode is right
		}
	}
	if b > 0xff {
		return 0
	}
	if r, ok := ft.sym[byte(b)]; ok {
		return r
	}
	if b > ' ' && ft.symOther != 0 {
		return ft.symOther
	}
	return 0
}

// ligatures reads the codes of ligs as their ligature: a sure one
// always, else only between lower-case letters (prev is the letter
// before the string, 0 for none), and "Th" at the start of a word before
// a lower-case letter. An unsure one that ends the string after a
// lower-case letter waits for the next string (a kerned title splits a
// word at its ligature): pending is its ligature, and the caller reads
// it so when the next string goes on with a lower-case letter.
func (ft *pfont) ligatures(gs []glyph, prev rune) (pending string) {
	if len(ft.ligs) == 0 {
		return ""
	}
	for i := range gs {
		g, ok := ft.ligs[gs[i].code]
		if !ok {
			continue
		}
		before := prev
		if i > 0 {
			before, _ = utf8.DecodeLastRuneInString(gs[i-1].text)
		}
		after := rune(0)
		if i+1 < len(gs) {
			after, _ = utf8.DecodeRuneInString(gs[i+1].text)
		}
		first, _ := utf8.DecodeRuneInString(g.text)
		inWord := unicode.IsLower(before)
		if unicode.IsUpper(first) {
			inWord = !unicode.IsLetter(before)
		}
		switch {
		case g.sure || inWord && unicode.IsLower(after):
			gs[i].text = g.text
		case i == len(gs)-1 && inWord && unicode.IsLower(first):
			pending = g.text
		}
	}
	return pending
}

// ligatureTexts are the ligatures a glyph may stand for, most likely
// first.
var ligatureTexts = []string{"ti", "tt", "fi", "fl", "ff", "ffi", "ffl", "ft", "fj", "tf", "Th"}

const (
	// ligSumTol: how far a glyph's width may be from the sum of its
	// letters' widths to be taken for their ligature.
	ligSumTol = 0.06
	// ligWider: how much wider than its letters a glyph may be, by the
	// rounding of widths to a thousandth, and still count as joining
	// them.
	ligWider = 0.005
	// ligOffTol: how far a glyph's width must be from the width its
	// character has elsewhere (in the font or the family's table).
	ligOffTol = 0.08
)

// guessLigatures finds the codes that read as one capital letter, digit
// or ASCII sign (by ToUnicode, else by the encoding) while their width
// is that of a ligature, not that of the character: fonts exported by
// office programs read the glyphs of "ti", "tt" or "ft" so (">", ":",
// "J" in title fonts), with or without a ToUnicode entry. The width the
// character should have is that of another code of it in the font, else
// that of the family's table (fam); without either, only ">", ":" and
// "J" named so by ToUnicode are taken. A code whose glyph the embedded
// font program names (named) is what its name says and is never
// guessed. The ligature is the one whose letters together are closest
// (within 6 %; on a tie the more likely) and not narrower than the glyph
// (closestLigature), by the font's own letters or the table's.
func (ft *pfont) guessLigatures(fam *metrics) {
	if len(ft.widths) == 0 || ft.sym != nil {
		return
	}
	text := map[uint32]string{}
	for c, t := range ft.toUni {
		text[c] = t
	}
	if ft.enc != nil {
		for c := range uint32(256) {
			if _, ok := text[c]; !ok && ft.enc[c] != 0 {
				text[c] = string(ft.enc[c])
			}
		}
	}
	byText := map[string][]uint32{}
	for c, t := range text {
		if _, isMulti := ft.multi[c]; !isMulti && utf8.RuneCountInString(t) == 1 && ft.widths[c] > 0 {
			byText[t] = append(byText[t], c)
		}
	}
	for _, cs := range byText {
		slices.Sort(cs)
	}
	letter := func(r rune) (float64, bool) {
		if cs := byText[string(r)]; len(cs) > 0 {
			return ft.widths[cs[0]], true
		}
		return fam.width(r)
	}
	for t, cs := range byText {
		r, _ := utf8.DecodeRuneInString(t)
		if r <= ' ' || r > '~' {
			continue
		}
		if unicode.IsLower(r) {
			ft.lowerStandIns(r, cs, fam, letter)
			continue
		}
		for _, c := range cs {
			if ft.named[c] {
				continue
			}
			wc := ft.widths[c]
			want, known := fam.width(r)
			for _, o := range cs {
				if o != c {
					want, known = ft.widths[o], true
					break
				}
			}
			_, named := ft.toUni[c]
			if !known && (!named || !strings.ContainsRune(":J>", r)) {
				continue
			}
			lig, diff := closestLigature(wc, letter)
			if lig == "" || known && (math.Abs(wc-want)/want <= ligOffTol || diff >= math.Abs(wc-want)/want) {
				continue
			}
			sure := false
			for _, o := range cs {
				if w := ft.widths[o]; o != c && math.Abs(w-wc) > 0.2*wc {
					sure = true
				}
			}
			if ft.ligs == nil {
				ft.ligs = map[uint32]ligGuess{}
			}
			ft.ligs[c] = ligGuess{text: lig, sure: sure}
		}
	}
}

// lowerOffTol: how far apart two codes of one lower-case letter must be
// to be two glyphs (copies of one glyph have the same width).
const lowerOffTol = 0.03

// lowerStandIns finds the codes cs of the lower-case letter r that stand
// for a ligature ("Mulhmedia": the "ti" glyph read as "h"), only where
// the font proves it: another code of r has a clearly different width,
// the code's width is a ligature's and further from r's own width than
// from the ligature's. r's own width is the family table's (fam); without
// one, only when no other code of r fits a ligature. They are never sure:
// read so only inside a word.
func (ft *pfont) lowerStandIns(r rune, cs []uint32, fam *metrics, letter func(rune) (float64, bool)) {
	own, known := fam.width(r)
	for _, c := range cs {
		wc := ft.widths[c]
		lig, diff := closestLigature(wc, letter)
		if lig == "" || ft.named[c] {
			continue
		}
		var others []float64
		for _, o := range cs {
			if w := ft.widths[o]; math.Abs(w-wc)/wc > lowerOffTol {
				others = append(others, w)
			}
		}
		ok := len(others) > 0
		if known {
			ok = ok && math.Abs(wc-own)/own > lowerOffTol && diff < math.Abs(wc-own)/own
		}
		for _, w := range others {
			if l, _ := closestLigature(w, letter); !known && l != "" || diff >= math.Abs(wc-w)/w {
				ok = false
			}
		}
		if ok {
			if ft.ligs == nil {
				ft.ligs = map[uint32]ligGuess{}
			}
			ft.ligs[c] = ligGuess{text: lig}
		}
	}
}

// closestLigature is the ligature a glyph of width w stands for and how
// far (relative) its width is from its letters' together; "" for none.
// A ligature glyph joins its letters and is no wider than they are side
// by side, so the ligatures whose letters are at least as wide (but for
// rounding, ligWider) come first; one whose letters are narrower counts
// only when no other fits.
func closestLigature(w float64, letter func(rune) (float64, bool)) (string, float64) {
	best := func(narrowerOK bool) (string, float64) {
		lig, diff := "", ligSumTol
		for _, l := range ligatureTexts {
			sum, all := 0.0, true
			for _, lr := range l {
				lw, ok := letter(lr)
				sum, all = sum+lw, all && ok && lw > 0
			}
			if !all || !narrowerOK && w > sum*(1+ligWider) {
				continue
			}
			if d := math.Abs(w-sum) / sum; d < diff || lig == "" && d == diff {
				lig, diff = l, d
			}
		}
		return lig, diff
	}
	if lig, diff := best(false); lig != "" {
		return lig, diff
	}
	return best(true)
}

// symbolFont is the table of a symbol font by its name (a subset prefix
// aside), and what its codes without an entry show.
func symbolFont(name string) (map[byte]rune, rune) {
	if _, rest, ok := strings.Cut(name, "+"); ok && len(name)-len(rest) == 7 {
		name = rest
	}
	n := strings.ToLower(strings.ReplaceAll(name, " ", ""))
	switch {
	case strings.HasPrefix(n, "wingdings2"), strings.HasPrefix(n, "wingdings3"):
		return wingdingsOther, '•'
	case strings.HasPrefix(n, "wingdings"):
		return wingdings, '•'
	case strings.HasPrefix(n, "symbol"):
		return symbolTable, 0
	case strings.Contains(n, "dingbats"):
		return zapfDingbats, '•'
	}
	return nil, 0
}

// wingdings: the arrows, bullets and marks of Wingdings that slides use.
var wingdings = map[byte]rune{
	0x6c: '●', 0x6d: '❍', 0x6e: '■', 0x6f: '□', 0x70: '◻', 0x71: '❑', 0x72: '❒', 0x73: '⬧', 0x74: '⧫', 0x75: '◆',
	0x76: '❖', 0x77: '⬥', 0x9f: '•', 0xa0: '▪', 0xa1: '○', 0xa7: '▪', 0xa8: '◻', 0xd8: '➢', 0xdf: '←', 0xe0: '→',
	0xe1: '↑', 0xe2: '↓', 0xe3: '↖', 0xe4: '↗', 0xe5: '↙', 0xe6: '↘', 0xe7: '←', 0xe8: '➔', 0xe9: '↑', 0xea: '↓',
	0xef: '⇦', 0xf0: '⇨', 0xf1: '⇧', 0xf2: '⇩', 0xf3: '⬄', 0xf4: '⇳', 0xfb: '✗', 0xfc: '✓', 0xfd: '☒', 0xfe: '☑',
	0x4a: '☺', 0x4b: '😐', 0x4c: '☹', 0x46: '☞', 0x45: '☜',
}

// wingdingsOther: the check marks of Wingdings 2, and the arrows a
// slide types as "à" and "è" in any Wingdings face (an office program
// may name the face wrongly); their other codes are shapes and arrows,
// shown as a bullet.
var wingdingsOther = map[byte]rune{0x50: '✓', 0x4f: '✗', 0x51: '✗', 0x52: '☑', 0x53: '☒', 0x54: '☒', 0xe0: '→', 0xe8: '➔'}

// zapfDingbats: the marks, bullets and arrows of ZapfDingbats.
var zapfDingbats = map[byte]rune{
	0x33: '✓', 0x34: '✔', 0x35: '✕', 0x36: '✖', 0x37: '✗', 0x38: '✘', 0x6c: '●', 0x6d: '❍', 0x6e: '■', 0x6f: '❏',
	0x70: '❐', 0x71: '❑', 0x72: '❒', 0x73: '▲', 0x74: '▼', 0x75: '◆', 0x76: '❖', 0xd5: '➔', 0xd8: '➘', 0xd9: '➙',
	0xda: '➚', 0xdb: '➛', 0xdc: '➜', 0xe0: '➠', 0xe8: '➨',
}

// symbolTable is Adobe's Symbol encoding where it differs from ASCII.
var symbolTable = func() map[byte]rune {
	m := map[byte]rune{
		0x22: '∀', 0x24: '∃', 0x27: '∋', 0x2a: '∗', 0x2d: '−', 0x40: '≅', 0x5c: '∴', 0x5e: '⊥', 0x60: '‾', 0x7e: '∼',
		0xa1: 'ϒ', 0xa2: '′', 0xa3: '≤', 0xa4: '⁄', 0xa5: '∞', 0xa6: 'ƒ', 0xa7: '♣', 0xa8: '♦', 0xa9: '♥', 0xaa: '♠',
		0xab: '↔', 0xac: '←', 0xad: '↑', 0xae: '→', 0xaf: '↓', 0xb0: '°', 0xb1: '±', 0xb2: '″', 0xb3: '≥', 0xb4: '×',
		0xb5: '∝', 0xb6: '∂', 0xb7: '•', 0xb8: '÷', 0xb9: '≠', 0xba: '≡', 0xbb: '≈', 0xbc: '…', 0xc0: 'ℵ', 0xc1: 'ℑ',
		0xc2: 'ℜ', 0xc3: '℘', 0xc4: '⊗', 0xc5: '⊕', 0xc6: '∅', 0xc7: '∩', 0xc8: '∪', 0xc9: '⊃', 0xca: '⊇', 0xcb: '⊄',
		0xcc: '⊂', 0xcd: '⊆', 0xce: '∈', 0xcf: '∉', 0xd0: '∠', 0xd1: '∇', 0xd5: '∏', 0xd6: '√', 0xd7: '⋅', 0xd8: '¬',
		0xd9: '∧', 0xda: '∨', 0xdb: '⇔', 0xdc: '⇐', 0xdd: '⇑', 0xde: '⇒', 0xdf: '⇓', 0xe0: '◊', 0xe1: '〈', 0xe5: '∑',
		0xf1: '〉', 0xf2: '∫',
	}
	for i, r := range []rune("ΑΒΧΔΕΦΓΗΙϑΚΛΜΝΟΠΘΡΣΤΥςΩΞΨΖ") {
		m[byte(0x41+i)] = r
	}
	for i, r := range []rune("αβχδεφγηιϕκλμνοπθρστυϖωξψζ") {
		m[byte(0x61+i)] = r
	}
	return m
}()

// width is the advance of a code per 1 of font size.
func (ft *pfont) width(c uint32) float64 {
	if w, ok := ft.widths[c]; ok && w > 0 {
		return w
	}
	return ft.dw
}

// glyphRune is the character of a glyph name (Adobe's glyph list for the
// names text fonts use, uniXXXX and uXXXX[XX]); 0 when unknown.
func glyphRune(name string) rune {
	if r, ok := glyphs[name]; ok {
		return r
	}
	if r := texGlyphRune(name); r != 0 {
		return r
	}
	if len(name) == 1 {
		return rune(name[0])
	}
	if base, _, ok := strings.Cut(name, "."); ok && base != "" {
		return glyphRune(base)
	}
	if h, ok := strings.CutPrefix(name, "uni"); ok && len(h) >= 4 {
		if v, err := strconv.ParseUint(h[:4], 16, 32); err == nil {
			return rune(v) //nolint:gosec // G115: four hex digits.
		}
	}
	if h, ok := strings.CutPrefix(name, "u"); ok && len(h) >= 4 && len(h) <= 6 {
		if v, err := strconv.ParseUint(h, 16, 32); err == nil {
			return rune(v) //nolint:gosec // G115: at most six hex digits.
		}
	}
	return 0
}

var glyphs = func() map[string]rune {
	m := map[string]rune{
		"space": ' ', "exclam": '!', "quotedbl": '"', "numbersign": '#', "dollar": '$', "percent": '%', "ampersand": '&',
		"quotesingle": '\'', "parenleft": '(', "parenright": ')', "asterisk": '*', "plus": '+', "comma": ',', "hyphen": '-',
		"period": '.', "slash": '/', "colon": ':', "semicolon": ';', "less": '<', "equal": '=', "greater": '>',
		"question": '?', "at": '@', "bracketleft": '[', "backslash": '\\', "bracketright": ']', "asciicircum": '^',
		"underscore": '_', "grave": '`', "braceleft": '{', "bar": '|', "braceright": '}', "asciitilde": '~',
		"quoteright": '’', "quoteleft": '‘', "quotedblleft": '“', "quotedblright": '”', "quotedblbase": '„',
		"quotesinglbase": '‚', "endash": '–', "emdash": '—', "bullet": '•', "ellipsis": '…', "dagger": '†',
		"daggerdbl": '‡', "periodcentered": '·', "minus": '−', "multiply": '×', "divide": '÷', "degree": '°',
		"plusminus": '±', "section": '§', "paragraph": '¶', "copyright": '©', "registered": '®', "trademark": '™',
		"Euro": '€', "euro": '€', "sterling": '£', "yen": '¥', "cent": '¢', "guillemotleft": '«', "guillemotright": '»',
		"guilsinglleft": '‹', "guilsinglright": '›', "exclamdown": '¡', "questiondown": '¿', "dieresis": '¨',
		"acute": '´', "circumflex": 'ˆ', "tilde": '˜', "macron": '¯', "breve": '˘', "dotaccent": '˙', "ring": '˚',
		"cedilla": '¸', "hungarumlaut": '˝', "ogonek": '˛', "caron": 'ˇ', "dotlessi": 'ı', "dotlessj": 'ȷ',
		"fi": 'ﬁ', "fl": 'ﬂ', "ff": 'ﬀ', "ffi": 'ﬃ', "ffl": 'ﬄ', "germandbls": 'ß', "AE": 'Æ', "ae": 'æ', "OE": 'Œ',
		"oe": 'œ', "Oslash": 'Ø', "oslash": 'ø', "Lslash": 'Ł', "lslash": 'ł', "visiblespace": '␣', "nbspace": ' ', "sfthyphen": '-',
		"zero": '0', "one": '1', "two": '2', "three": '3', "four": '4', "five": '5', "six": '6', "seven": '7',
		"eight": '8', "nine": '9', "onehalf": '½', "onequarter": '¼', "threequarters": '¾', "mu": 'μ', "logicalnot": '¬',
		"arrowright": '→', "arrowleft": '←', "arrowup": '↑', "arrowdown": '↓', "arrowboth": '↔', "arrowdblright": '⇒',
		"arrowdblleft": '⇐', "arrowdblboth": '⇔', "infinity": '∞', "summation": '∑', "product": '∏', "integral": '∫',
		"radical": '√', "partialdiff": '∂', "element": '∈', "notelement": '∉', "lessequal": '≤', "greaterequal": '≥',
		"notequal": '≠', "approxequal": '≈', "similar": '∼', "logicaland": '∧', "logicalor": '∨', "universal": '∀',
		"existential": '∃', "emptyset": '∅', "intersection": '∩', "union": '∪', "propersubset": '⊂',
		"propersuperset": '⊃', "reflexsubset": '⊆', "reflexsuperset": '⊇', "proportional": '∝', "gradient": '∇',
		"nabla": '∇', "perpendicular": '⊥', "angle": '∠', "equivalence": '≡', "circleplus": '⊕', "circlemultiply": '⊗',
		"dotmath": '⋅', "prime": '′', "Delta": 'Δ', "Omega": 'Ω', "Gamma": 'Γ', "Theta": 'Θ', "Lambda": 'Λ', "Xi": 'Ξ',
		"Pi": 'Π', "Sigma": 'Σ', "Upsilon": 'Υ', "Phi": 'Φ', "Psi": 'Ψ', "alpha": 'α', "beta": 'β', "gamma": 'γ',
		"delta": 'δ', "epsilon": 'ε', "zeta": 'ζ', "eta": 'η', "theta": 'θ', "iota": 'ι', "kappa": 'κ', "lambda": 'λ',
		"nu": 'ν', "xi": 'ξ', "omicron": 'ο', "pi": 'π', "rho": 'ρ', "sigma": 'σ', "tau": 'τ', "upsilon": 'υ', "phi": 'φ',
		"chi": 'χ', "psi": 'ψ', "omega": 'ω', "sigma1": 'ς', "theta1": 'ϑ', "phi1": 'ϕ', "omega1": 'ϖ', "Eth": 'Ð',
		"eth": 'ð', "Thorn": 'Þ', "thorn": 'þ', "brokenbar": '¦', "currency": '¤', "ordfeminine": 'ª', "ordmasculine": 'º',
		"onesuperior": '¹', "twosuperior": '²', "threesuperior": '³', "florin": 'ƒ', "perthousand": '‰', "fraction": '⁄',
	}
	accent := map[string]string{"acute": "áéíóúýÁÉÍÓÚÝ", "grave": "àèìòùỳÀÈÌÒÙỲ", "circumflex": "âêîôûŷÂÊÎÔÛŶ",
		"dieresis": "äëïöüÿÄËÏÖÜŸ", "tilde": "ãẽĩõũỹÃẼĨÕŨỸ"}
	for name, rs := range accent {
		for i, r := range []rune(rs) {
			m[string("aeiouyAEIOUY"[i])+name] = r
		}
	}
	for name, r := range map[string]rune{"aring": 'å', "Aring": 'Å', "ccedilla": 'ç', "Ccedilla": 'Ç', "ntilde": 'ñ',
		"Ntilde": 'Ñ', "scaron": 'š', "Scaron": 'Š', "zcaron": 'ž', "Zcaron": 'Ž', "ccaron": 'č', "Ccaron": 'Č',
		"ecaron": 'ě', "rcaron": 'ř', "eogonek": 'ę', "aogonek": 'ą', "sacute": 'ś', "cacute": 'ć', "nacute": 'ń',
		"zacute": 'ź', "zdotaccent": 'ż', "odblacute": 'ő', "udblacute": 'ű'} {
		m[name] = r
	}
	return m
}()

// standardHigh is the upper half of StandardEncoding.
var standardHigh = map[int]rune{
	0xa1: '¡', 0xa2: '¢', 0xa3: '£', 0xa4: '⁄', 0xa5: '¥', 0xa6: 'ƒ', 0xa7: '§', 0xa8: '¤', 0xa9: '\'', 0xaa: '“',
	0xab: '«', 0xac: '‹', 0xad: '›', 0xae: 'ﬁ', 0xaf: 'ﬂ', 0xb1: '–', 0xb2: '†', 0xb3: '‡', 0xb4: '·', 0xb6: '¶',
	0xb7: '•', 0xb8: '‚', 0xb9: '„', 0xba: '”', 0xbb: '»', 0xbc: '…', 0xbd: '‰', 0xbf: '¿', 0xc1: '`', 0xc2: '´',
	0xc3: 'ˆ', 0xc4: '˜', 0xc5: '¯', 0xc6: '˘', 0xc7: '˙', 0xc8: '¨', 0xca: '˚', 0xcb: '¸', 0xcd: '˝', 0xce: '˛',
	0xcf: 'ˇ', 0xd0: '—', 0xe1: 'Æ', 0xe3: 'ª', 0xe8: 'Ł', 0xe9: 'Ø', 0xea: 'Œ', 0xeb: 'º', 0xf1: 'æ', 0xf5: 'ı',
	0xf8: 'ł', 0xf9: 'ø', 0xfa: 'œ', 0xfb: 'ß',
}

// ot1 are the places where TeX's OT1 text encoding differs from ASCII.
var ot1 = map[int]rune{
	0x0b: 'ﬀ', 0x0c: 'ﬁ', 0x0d: 'ﬂ', 0x0e: 'ﬃ', 0x0f: 'ﬄ', 0x10: 'ı', 0x11: 'ȷ', 0x12: '`', 0x13: '´', 0x14: 'ˇ',
	0x15: '˘', 0x16: '¯', 0x17: '˚', 0x18: '¸', 0x19: 'ß', 0x1a: 'æ', 0x1b: 'œ', 0x1c: 'ø', 0x1d: 'Æ', 0x1e: 'Œ',
	0x1f: 'Ø', 0x22: '”', 0x3c: '¡', 0x3e: '¿', 0x5c: '“', 0x5e: 'ˆ', 0x5f: '˙', 0x7b: '–', 0x7c: '—', 0x7d: '˝',
	0x7e: '˜', 0x7f: '¨', '\'': '’', '`': '‘',
}

// macRoman is the upper half of MacRomanEncoding.
var macRoman = []rune("ÄÅÇÉÑÖÜáàâäãåçéèêëíìîïñóòôöõúùûü†°¢£§•¶ß®©™´¨≠ÆØ∞±≤≥¥µ∂∑∏π∫ªºΩæø¿¡¬√ƒ≈∆«»… ÀÃÕŒœ–—“”‘’÷◊ÿŸ⁄€‹›ﬁﬂ‡·‚„‰ÂÊÁËÈÍÎÏÌÓÔÒÚÛÙıˆ˜¯˘˙˚¸˝˛ˇ")

// winAnsi are the characters of Windows-1252 at 0x80-0x9f.
var winAnsi = map[byte]rune{
	0x80: '€', 0x82: '‚', 0x83: 'ƒ', 0x84: '„', 0x85: '…', 0x86: '†', 0x87: '‡', 0x88: 'ˆ', 0x89: '‰', 0x8a: 'Š',
	0x8b: '‹', 0x8c: 'Œ', 0x8e: 'Ž', 0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—',
	0x98: '˜', 0x99: '™', 0x9a: 'š', 0x9b: '›', 0x9c: 'œ', 0x9e: 'ž', 0x9f: 'Ÿ',
}
