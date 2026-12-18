// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// mathGlyph is one code of a TeX font, its glyph name in the font's
// published AFM file, and what it must read as ("" for nothing).
type mathGlyph struct {
	code       int
	name, want string
}

// mathFontText extracts each glyph of a Type 1 font in its built-in
// encoding (no /Encoding, no /Differences), one glyph a word; cmap, when
// set, is a ToUnicode that writes every code as its own ASCII character,
// as some producers do.
func mathFontText(t *testing.T, font string, glyphs []mathGlyph, cmap bool) []string {
	t.Helper()
	var uni func(mathGlyph) string
	if cmap {
		uni = func(g mathGlyph) string { return string(rune(g.code)) } //nolint:gosec // G115: codes are one byte.
	}
	return mathFontTextUni(t, font, glyphs, uni)
}

// mathFontTextUni is mathFontText with a ToUnicode that writes each code
// as uni says (nil: no ToUnicode).
func mathFontTextUni(t *testing.T, font string, glyphs []mathGlyph, uni func(mathGlyph) string) []string {
	t.Helper()
	enc := map[int]string{}
	var content strings.Builder
	content.WriteString("BT /F1 10 Tf 72 700 Td (start) Tj ")
	var cmapChars strings.Builder
	for _, g := range glyphs {
		enc[g.code] = g.name
		fmt.Fprintf(&content, "/F2 10 Tf (\\%03o) Tj /F1 10 Tf ( |) Tj ", g.code)
		if uni != nil {
			fmt.Fprintf(&cmapChars, "<%02X> <", g.code)
			for _, u := range utf16.Encode([]rune(uni(g))) {
				fmt.Fprintf(&cmapChars, "%04X", u)
			}
			cmapChars.WriteString("> ")
		}
	}
	content.WriteString("ET\n")
	p := &pdfB{}
	prog, l1 := type1Prog(font, enc)
	extra := ""
	if uni != nil {
		cm := fmt.Sprintf("begincmap\n1 begincodespacerange <00> <FF> endcodespacerange\n%d beginbfchar %sendbfchar\nendcmap\n",
			len(glyphs), cmapChars.String())
		extra = fmt.Sprintf("/ToUnicode %d 0 R", p.stream("", []byte(cm), false))
	}
	f := embedded(p, "Type1", font, "FontFile", prog, 4, extra, fmt.Sprintf("/Length1 %d", l1))
	got := readAll(t, extract(t, fontsPDF(t, p, content.String(), helv, f)))
	_, after, ok := strings.Cut(got, "start")
	if !ok {
		t.Fatalf("no text: %q", got)
	}
	words := strings.Split(after, "|")
	for i := range words {
		words[i] = strings.TrimSpace(words[i])
	}
	return words
}

// The glyph names of TeX's math fonts read by the published tables, in a
// font's built-in encoding, with or without an ASCII ToUnicode: the AMS
// names a hand-made list missed (msbm "subsetornoteql" is \varsubsetneqq
// ⫋), names whose reading depends on the font (AMS "triangle" is ▵,
// cmsy's △; msbm "followsorequal" is ⪸, msam's ≿), and the pieces of
// built-up symbols as nothing.
func TestTeXGlyphTableBuiltinEncoding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		font   string
		glyphs []mathGlyph
	}{
		{"ABCDEF+MSBM10", []mathGlyph{
			{0x26, "subsetornoteql", "⫋"}, {0x20, "notsubsetoreql", "⊊"}, {0x28, "subsetnoteql", "⊊"},
			{0x27, "supersetornoteql", "⫌"}, {0x00, "lessornotequal", "≨"}, {0x12, "lessornotsimilar", "⋦"},
			{0x76, "followsorequal", "⪸"}, {0x7b, "kappa", "ϰ"}, {0x3f, "emptyset", "∅"}, {0x4e, "N", "ℕ"},
		}},
		{"ABCDEF+MSAM10", []mathGlyph{
			{0x36, "lessorequalslant", "⩽"}, {0x4d, "triangle", "▵"}, {0x25, "followsorequal", "≿"},
			{0x7a, "maltesecross", "✠"}, {0x24, "circleequal", "≗"}, {0x05, "squaresmallsolid", "▪"},
		}},
		{"ABCDEF+CMSY10", []mathGlyph{
			{0x34, "triangle", "△"}, {0x7d, "diamond", "♢"}, {0x09, "circleminus", "⊖"}, {0x14, "lessequal", "≤"},
			{0x47, "G", "𝒢"}, {0x48, "H", "ℋ"},
		}},
		{"ABCDEF+CMMI10", []mathGlyph{
			{0x2f, "triangleleft", "◁"}, {0x3f, "star", "⋆"}, {0x60, "lscript", "ℓ"}, {0x22, "epsilon1", "ϵ"},
			{0x2c, "arrowhookleft", ""}, {0x47, "G", "G"},
		}},
		{"ABCDEF+CMEX10", []mathGlyph{
			{0x58, "summationdisplay", "∑"}, {0x49, "contintegraldisplay", "∮"}, {0x46, "unionsqtext", "⨆"},
			{0x30, "parenlefttp", ""},
		}},
	} {
		for _, cmap := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s cmap %v", tc.font, cmap), func(t *testing.T) {
				t.Parallel()
				words := mathFontText(t, tc.font, tc.glyphs, cmap)
				for i, g := range tc.glyphs {
					want := g.want
					if want == "" && cmap {
						continue // a piece with a ToUnicode reads as the PDF says
					}
					if i >= len(words) || words[i] != want {
						t.Errorf("%s (%#x) reads %q, want %q (all: %q)", g.name, g.code, words, want, words)
					}
				}
			})
		}
	}
}

// pdfTeX writes a TeX math font's ToUnicode from one list for every font,
// so where a glyph reads differently by font it is wrong: msbm's
// "followsorequal" (\\succapprox) as msam's ≿, msbm's "kappa"
// (\\varkappa) as κ, msam's "triangle" (\\vartriangle) as cmsy's △. In a
// TeX math font a glyph name the generated tables read wins over any
// ToUnicode; a name they lack leaves the ToUnicode as it is.
func TestTeXGlyphNameOverToUnicode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		font   string
		glyphs []mathGlyph
		// uni is what the ToUnicode says of each glyph.
		uni []string
	}{
		{"ABCDEF+MSBM10", []mathGlyph{{0x76, "followsorequal", "⪸"}, {0x7b, "kappa", "ϰ"}, {0x26, "subsetornoteql", "⫋"}, {0x41, "nosuchglyph", "§"}},
			[]string{"≿", "κ", "⊊", "§"}},
		{"ABCDEF+MSAM10", []mathGlyph{{0x4d, "triangle", "▵"}, {0x25, "followsorequal", "≿"}, {0x36, "lessorequalslant", "⩽"}},
			[]string{"△", "⪸", "≤"}},
		{"ABCDEF+CMSY10", []mathGlyph{{0x34, "triangle", "△"}, {0x14, "lessequal", "≤"}, {0x7d, "diamond", "♢"}},
			[]string{"▵", "<", "◇"}},
		{"ABCDEF+CMEX10", []mathGlyph{{0x58, "summationdisplay", "∑"}, {0x30, "parenlefttp", "⎛"}},
			[]string{"Σ", "⎛"}},
		// A name the tables lack keeps the ToUnicode, a letter too.
		{"ABCDEF+CMMI10", []mathGlyph{{0x47, "G", "Γ"}, {0x60, "myell", "ℓ"}}, []string{"Γ", "ℓ"}},
	} {
		t.Run(tc.font, func(t *testing.T) {
			t.Parallel()
			byCode := map[int]string{}
			for i, g := range tc.glyphs {
				byCode[g.code] = tc.uni[i]
			}
			words := mathFontTextUni(t, tc.font, tc.glyphs, func(g mathGlyph) string { return byCode[g.code] })
			for i, g := range tc.glyphs {
				if i >= len(words) || words[i] != g.want {
					t.Errorf("%s (%#x, ToUnicode %q) reads %q, want %q", g.name, g.code, tc.uni[i], words, g.want)
				}
			}
		})
	}
}

// Outside TeX's math fonts the ToUnicode wins over glyph names, even
// names the TeX tables read.
func TestToUnicodeWinsOutsideTeXMathFonts(t *testing.T) {
	t.Parallel()
	glyphs := []mathGlyph{{0x41, "kappa", "Ж"}, {0x42, "triangle", "ж"}, {0x43, "followsorequal", "≥"}}
	uni := map[int]string{0x41: "Ж", 0x42: "ж", 0x43: "≥"}
	for _, font := range []string{"ABCDEF+Foo", "ABCDEF+Helvetica", "ABCDEF+CMR10"} {
		words := mathFontTextUni(t, font, glyphs, func(g mathGlyph) string { return uni[g.code] })
		for i, g := range glyphs {
			if i >= len(words) || words[i] != g.want {
				t.Errorf("%s: %s reads %q, want %q", font, g.name, words, g.want)
			}
		}
	}
}

// A glyph name no table knows falls back as before: the font's base
// encoding reads the code. A name whose reading depends on the font reads
// as nothing special in a font of no known family.
func TestTeXGlyphTableUnknownNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		font   string
		glyphs []mathGlyph
	}{
		{"ABCDEF+MSBM10", []mathGlyph{{0x26, "nosuchglyph", "&"}, {0x2b, "subsetornoteqlx", "+"}}},
		{"ABCDEF+Foo", []mathGlyph{{0x26, "followsorequal", "&"}, {0x2b, "subsetornoteql", "⫋"}}},
	} {
		t.Run(tc.font, func(t *testing.T) {
			t.Parallel()
			words := mathFontText(t, tc.font, tc.glyphs, false)
			for i, g := range tc.glyphs {
				if i >= len(words) || words[i] != g.want {
					t.Errorf("%s reads %q, want %q", g.name, words, g.want)
				}
			}
		})
	}
	if fontGlyphRune("", "followsorequal") != 0 || fontGlyphRune("msam", "followsorequal") != '≿' {
		t.Error("followsorequal must read by its font only")
	}
	if fontGlyphRune("cmmi", "phi") != 'ϕ' || fontGlyphRune("cmmi", "phi1") != 'φ' || fontGlyphRune("", "phi") != 'φ' {
		t.Error("cmmi \\phi is ϕ and \\varphi φ; other fonts read phi by Adobe's list")
	}
	if fontGlyphRune("cmmi", "slash") != '/' || fontGlyphRune("cmsy", "backslash") != '\\' {
		t.Error("Adobe's ASCII names stay ASCII")
	}
}

// Capital letters of TeX's symbol fonts are the script capitals \mathcal
// sets, the Letterlike ones included; the same letters of a text, math
// italic or blackboard font are not.
func TestScriptCapitals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ font, in, want string }{
		{"ABCDEF+CMSY10", "ABEFGHILMRZ", "𝒜ℬℰℱ𝒢ℋℐℒℳℛ𝒵"},
		{"LMSY10", "G", "𝒢"},
		{"CMBSY7", "P", "𝒫"},
		{"RSFS10", "L", "ℒ"},
		{"ABCDEF+CMSY10", "x1", "x1"},
		{"ABCDEF+CMMI10", "G", "G"},
		{"ABCDEF+CMR10", "G", "G"},
		{"ABCDEF+MSBM10", "G", "𝔾"},
		{"ABCDEF+Symbol", "G", "G"},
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

// The font families of the per-font readings, by font name.
func TestTeXFamily(t *testing.T) {
	t.Parallel()
	for font, want := range map[string]string{
		"ABCDEF+CMSY10": "cmsy", "CMBSY10": "cmsy", "LMMathSymbols10-Regular": "cmsy", "ABCDEF+CMMI7": "cmmi",
		"CMMIB10": "cmmi", "CMEX10": "cmex", "ABCDEF+MSAM10": "msam", "MSBM7": "msbm", "CMR10": "", "Symbol": "",
		"ABCDEF+Foo": "",
	} {
		if got := texFamily(font); got != want {
			t.Errorf("texFamily(%q) = %q, want %q", font, got, want)
		}
	}
}

// The generated tables hold no piece of a built-up symbol, no letter
// name and only real characters; the generator skips pieces by the same
// pattern the reader uses.
func TestGlyphTableShape(t *testing.T) {
	t.Parallel()
	check := func(where string, m map[string]rune) {
		for name, r := range m {
			if rePiece.MatchString(name) || len([]rune(name)) == 1 || r == 0 || r == '\ufffd' {
				t.Errorf("%s: %q -> %q", where, name, r)
			}
		}
	}
	check("texGlyphs", texGlyphs)
	check("texAdobeGlyphs", texAdobeGlyphs)
	for f, m := range texFamilyGlyphs {
		check(f, m)
		if !slices.ContainsFunc(texFamilies, func(x texFamilyPattern) bool { return x.family == f }) {
			t.Errorf("family %q has no font pattern", f)
		}
	}
	gen, err := os.ReadFile("gen_glyphs.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gen), "regexp.MustCompile(`"+rePiece.String()+"`)") {
		t.Error("gen_glyphs.go skips pieces by another pattern than rePiece")
	}
	if isTeXGlyphName("phi") || isTeXGlyphName("lessequal") || !isTeXGlyphName("subsetornoteql") || !isTeXGlyphName("dblarrowup") {
		t.Error("isTeXGlyphName")
	}
}
