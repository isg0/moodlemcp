// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// scriptLetterPDF is a page whose font F2 is font (embedded Type 1)
// with /Differences that name only capital letters and "bar", and a
// ToUnicode that writes each code as its own ASCII character, as pdfTeX
// does for the symbol fonts; F1 is Helvetica. A subset that holds no
// glyph name only TeX uses must still read as a TeX math font.
func scriptLetterPDF(t *testing.T, font, content string) string {
	t.Helper()
	letters := "ABGHLPZ"
	enc := map[int]string{'|': "bar"}
	var diffs, cmap strings.Builder
	for _, r := range letters {
		enc[int(r)] = string(r)
		fmt.Fprintf(&diffs, "%d /%c ", r, r)
		fmt.Fprintf(&cmap, "<%02X> <%04X> ", r, r)
	}
	fmt.Fprintf(&diffs, "%d /bar", '|')
	fmt.Fprintf(&cmap, "<%02X> <%04X> ", '|', '|')
	p := &pdfB{}
	cm := fmt.Sprintf("begincmap\n1 begincodespacerange <00> <FF> endcodespacerange\n%d beginbfchar %sendbfchar\nendcmap\n",
		len(letters)+1, cmap.String())
	prog, l1 := type1Prog(font, enc)
	extra := fmt.Sprintf("/Encoding << /Type /Encoding /Differences [%s] >> /ToUnicode %d 0 R", diffs.String(),
		p.stream("", []byte(cm), false))
	f := embedded(p, "Type1", font, "FontFile", prog, 4, extra, fmt.Sprintf("/Length1 %d", l1))
	return readAll(t, extract(t, fontsPDF(t, p, content, helv, f)))
}

// scriptLayouts sets the letter c of F2 alone, with a subscript, with a
// superscript, between bars and as the numerator of an inline fraction
// (Helvetica without widths: every glyph is half the font size wide).
func scriptLayouts(c byte) []struct{ name, content, want string } {
	return []struct{ name, content, want string }{
		{"alone", fmt.Sprintf("BT /F1 10 Tf 72 700 Td (so ) Tj /F2 10 Tf (%c) Tj /F1 10 Tf ( holds) Tj ET\n", c), "so %s holds"},
		{"subscript", fmt.Sprintf("BT /F1 10 Tf 72 700 Td (so ) Tj /F2 10 Tf (%c) Tj /F1 7 Tf 1 0 0 1 92 697 Tm (n) Tj "+
			"/F1 10 Tf 1 0 0 1 96 700 Tm ( holds) Tj ET\n", c), "so %s_{n} holds"},
		{"superscript", fmt.Sprintf("BT /F1 10 Tf 72 700 Td (so ) Tj /F2 10 Tf (%c) Tj /F1 7 Tf 1 0 0 1 92 704 Tm (2) Tj "+
			"/F1 10 Tf 1 0 0 1 96 700 Tm ( holds) Tj ET\n", c), "so %s^{2} holds"},
		{"bars and subscript", fmt.Sprintf("BT /F1 10 Tf 72 700 Td (so ) Tj /F2 10 Tf (|%c) Tj /F1 7 Tf 1 0 0 1 97 697 Tm (n) Tj "+
			"/F2 10 Tf 1 0 0 1 101 700 Tm (|) Tj /F1 10 Tf ( holds) Tj ET\n", c), "so |%s_{n}| holds"},
		{"fraction", fmt.Sprintf("BT /F1 10 Tf 72 700 Td (larger than ) Tj ET\nBT /F2 7 Tf 133 704 Td (%c) Tj ET\n"+
			"132.5 701.5 4.5 0.4 re f\nBT /F1 7 Tf 133 696.5 Td (m) Tj ET\nBT /F1 10 Tf 139 700 Td (is) Tj ET\n", c), "larger than %s/m is"},
	}
}

// The capitals of TeX's symbol fonts read as the script capitals
// \mathcal sets wherever they stand: alone, with a subscript or a
// superscript, between bars, in a fraction, also when the font is named
// by its PostScript name (Latin Modern's LMMathSymbols) and its subset
// holds no glyph name only TeX uses. The Letterlike capitals (ℋ, ℒ, ℬ)
// keep their own code points. The same letters of a math italic font
// stay plain.
func TestScriptCapitalsInEveryPlace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		font  string
		reads map[byte]string
	}{
		{"ABCDEF+LMMathSymbols10-Regular", map[byte]string{'G': "𝒢", 'H': "ℋ", 'L': "ℒ", 'B': "ℬ", 'A': "𝒜", 'Z': "𝒵"}},
		{"LMMathSymbols8-Regular", map[byte]string{'P': "𝒫", 'H': "ℋ"}},
		{"ABCDEF+CMSY10", map[byte]string{'G': "𝒢", 'L': "ℒ"}},
		{"ABCDEF+LMSY7", map[byte]string{'Z': "𝒵"}},
		{"ABCDEF+RSFS10", map[byte]string{'A': "𝒜", 'H': "ℋ"}},
		// Negative cases: math italic and text fonts keep the letter.
		{"ABCDEF+CMMI10", map[byte]string{'G': "G", 'H': "H"}},
		{"ABCDEF+LMMathItalic12-Regular", map[byte]string{'G': "G", 'L': "L"}},
		{"ABCDEF+LMRoman12-Regular", map[byte]string{'G': "G"}},
	} {
		for c, want := range tc.reads {
			for _, l := range scriptLayouts(c) {
				t.Run(fmt.Sprintf("%s %c %s", tc.font, c, l.name), func(t *testing.T) {
					t.Parallel()
					got := strings.Join(strings.Fields(scriptLetterPDF(t, tc.font, l.content)), " ")
					if w := fmt.Sprintf(l.want, want); !strings.Contains(got, w) {
						t.Errorf("got %q, want %q", got, w)
					}
				})
			}
		}
	}
}
