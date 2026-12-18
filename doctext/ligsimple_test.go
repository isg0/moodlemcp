// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// calibriWidths are advances of Calibri per mille for the characters the
// tests below use.
var calibriWidths = map[rune]int{
	' ': 226, 'I': 252, 'n': 525, 'i': 229, 'a': 479, 'l': 229, 's': 391, 'e': 498, 'r': 349, 'u': 525,
	'g': 471, 'E': 488, 'h': 525, 'c': 423, 'M': 855, 'p': 525, 'x': 433, 'v': 452, 'S': 459, 'R': 543,
	'b': 525, 'o': 527, 'y': 453, 'N': 646, 'J': 319, 'T': 487, 'd': 525, 'k': 455, 'w': 715, 'm': 799,
	'z': 395, 'j': 239, 'q': 525, ':': 268, '>': 498, 't': 335, 'f': 305,
}

// arialWidths are advances of Arial (Helvetica) per mille.
var arialWidths = map[rune]int{
	' ': 278, 'a': 556, 'b': 556, 'x': 500, 'y': 500, 'N': 722, 'o': 556, 'e': 556, 't': 278, 'f': 278,
	'i': 222, 'l': 222, '>': 584, ':': 278, 'J': 500, 'h': 556, 'r': 333,
}

// simpleTT is a simple TrueType font in WinAnsiEncoding with the given
// widths per mille by code (0 for codes not in it) and, when tu is not
// nil, a ToUnicode with exactly the entries of tu.
func simpleTT(p *pdfB, base string, widths map[int]int, tu map[int]rune) string {
	var w strings.Builder
	for c := range 256 {
		fmt.Fprintf(&w, "%d ", widths[c])
	}
	toUni := ""
	if tu != nil {
		var bf strings.Builder
		for c, r := range tu {
			fmt.Fprintf(&bf, "<%02X> <%04X> ", c, r)
		}
		cmap := fmt.Sprintf("begincmap\n1 begincodespacerange <00> <FF> endcodespacerange\n%d beginbfchar %sendbfchar\nendcmap\n",
			len(tu), bf.String())
		toUni = fmt.Sprintf(" /ToUnicode %d 0 R", p.stream("", []byte(cmap), true))
	}
	return fmt.Sprintf("<< /Type /Font /Subtype /TrueType /BaseFont /ABCDEF+%s /Encoding /WinAnsiEncoding "+
		"/FirstChar 0 /LastChar 255 /Widths [%s]%s >>", base, w.String(), toUni)
}

// byChar turns widths by character into widths by code (the character's
// own code), leaving out the characters of drop.
func byChar(m map[rune]int, drop string) map[int]int {
	out := map[int]int{}
	for r, w := range m {
		if !strings.ContainsRune(drop, r) {
			out[int(r)] = w
		}
	}
	return out
}

// selfMap is a ToUnicode that names each code of widths as its own
// character, without the codes in skip.
func selfMap(widths map[int]int, skip ...int) map[int]rune {
	out := map[int]rune{}
	for c := range widths {
		out[c] = rune(c) //nolint:gosec // G115: codes are one byte.
	}
	for _, c := range skip {
		delete(out, c)
	}
	return out
}

// titleText extracts lines, each one string in font F1 at 24 points.
func titleText(t *testing.T, font string, p *pdfB, lines ...string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("BT /F1 24 Tf 30 TL 72 700 Td\n")
	for i, l := range lines {
		if i > 0 {
			b.WriteString("T* ")
		}
		fmt.Fprintf(&b, "(%s) Tj\n", l)
	}
	b.WriteString("ET\n")
	return readAll(t, extract(t, buildPDF(t, p, font, true, b.String())))
}

// The title font of an office export (a Calibri subset in WinAnsi) has
// the glyphs of "ti" at code 0x3E and "ft" at 0x4A, without a ToUnicode
// entry for them, so the encoding reads them as ">" and "J". Their width
// is that of the ligature, not that of the sign; the subset has no own
// "t" or "f" to compare with, so Calibri's published letter widths give
// the widths of the letters together.
func TestPDFSimpleFontLigatureByEncoding(t *testing.T) {
	t.Parallel()
	widths := byChar(calibriWidths, "tf>J")
	widths[0x3e], widths[0x4a] = 557, 616
	lines := []string{"Ini>alisierung", "EigenschaJen", "Mul>plexing", "x > y"}
	wants := []string{"Initialisierung", "Eigenschaften", "Multiplexing", "x > y"}
	// With the glyph names "t_i" and "f_t" in the embedded program the
	// names decide, even at the widths of the signs.
	named := byChar(calibriWidths, "tf")
	named[0x3e], named[0x4a] = 498, 319
	prog := namedProgram(map[rune]string{'>': "t_i", 'J': "f_t"})
	for _, tc := range []struct {
		name   string
		tu     map[int]rune
		widths map[int]int
		prog   []byte
	}{
		{"no ToUnicode", nil, widths, nil},
		{"ToUnicode without the codes", selfMap(widths, 0x3e, 0x4a), widths, nil},
		{"glyph names", nil, named, prog},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			font := simpleTT(p, "Calibri", tc.widths, tc.tu)
			if tc.prog != nil {
				font = withProgram(p, font, tc.prog)
			}
			got := titleText(t, font, p, lines...)
			for _, w := range wants {
				if tc.prog != nil && w == "x > y" {
					continue // the program names the code "t_i": no sign
				}
				if !strings.Contains(got, w) {
					t.Errorf("got %q, want %q", got, w)
				}
			}
		})
	}
}

// Other subsets of the same deck name the ligature codes in ToUnicode,
// wrongly, as ":" and "J"; the real ":" and "J" of the font keep their
// own codes and widths.
func TestPDFSimpleFontLigatureByToUnicode(t *testing.T) {
	t.Parallel()
	widths := byChar(calibriWidths, "")
	widths[5], widths[6], widths[7] = 557, 616, 1000
	tu := selfMap(widths)
	tu[5], tu[6], tu[7] = ':', 'J', '^'
	p := &pdfB{}
	got := titleText(t, simpleTT(p, "Calibri", widths, tu), p,
		`Selec\005ve Repeat`, `Eigenscha\006en`, `Note: Jahr`, `Note:x`, `\007e best`)
	for _, w := range []string{"Selective Repeat", "Eigenschaften", "Note: Jahr", "Note:x", "The best"} {
		if !strings.Contains(got, w) {
			t.Errorf("got %q, want %q", got, w)
		}
	}
}

// Real signs and capitals at their own width stay, in Calibri and in
// Arial (whose ">" is about as wide as its "f" and "t" together).
func TestPDFSimpleFontRealSigns(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, base string
		widths     map[rune]int
	}{
		{"calibri", "Calibri", calibriWidths},
		{"arial", "ArialMT", arialWidths},
		{"arial bold", "Arial-BoldMT", arialWidths},
	} {
		for _, mapped := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s ToUnicode %v", tc.name, mapped), func(t *testing.T) {
				t.Parallel()
				widths := byChar(tc.widths, "")
				var tu map[int]rune
				if mapped {
					tu = selfMap(widths)
				}
				lines := []string{"a > b", "a>b", "Jahr", "Note: x", "Note:x", "aJb"}
				if tc.name == "arial bold" {
					// Helvetica-Bold: ">" 584, "t" and "f" 333.
					widths['t'], widths['f'] = 333, 333
				}
				p := &pdfB{}
				got := titleText(t, simpleTT(p, tc.base, widths, tu), p, lines...)
				for _, w := range lines {
					if !strings.Contains(got, w) {
						t.Errorf("got %q, want %q", got, w)
					}
				}
			})
		}
	}
}

// Every table has all 95 printable ASCII advances, at their places.
func TestFamilyMetrics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		colon, j float64
		tilde    float64
	}{
		{"ABCDEF+Calibri", 0.268, 0.319, 0.498},
		{"Calibri-Light", 0.268, 0.319, 0.498},
		{"Calibri-Bold", 0.276, 0.331, 0.498},
		{"ArialMT", 0.278, 0.5, 0.584},
		{"Helvetica-Bold", 0.333, 0.556, 0.584},
	} {
		m := familyMetrics(tc.name)
		for _, c := range []struct {
			r    rune
			want float64
		}{{':', tc.colon}, {'J', tc.j}, {'~', tc.tilde}} {
			if got, ok := m.width(c.r); !ok || got != c.want {
				t.Errorf("%s %q = %v, want %v", tc.name, c.r, got, c.want)
			}
		}
	}
	for _, n := range []string{"TimesNewRoman", "ArialNarrow", "Wingdings"} {
		if familyMetrics(n) != nil {
			t.Errorf("%s has a table", n)
		}
	}
}

// A lower-case letter stands in for a ligature only when the font proves
// it: the same letter has another code at its own, different width, and
// the stand-in's width is that of the ligature. A normal "h" never
// changes.
func TestPDFLowerCaseLigatureStandIn(t *testing.T) {
	t.Parallel()
	lines := []string{`Mul\005media`, `Mehrheit`, `\005e end`}
	for _, tc := range []struct {
		name, base string
		width, h   int
		drop       string
		wants      []string
	}{
		{"ti width beside a real h", "Calibri", 557, 525, "", []string{"Multimedia", "Mehrheit", "he end"}},
		{"same width as the real h", "Calibri", 525, 525, "", []string{"Mulhmedia", "Mehrheit"}},
		{"no other h to compare", "Calibri", 557, 525, "h", []string{"Mulhmedia"}},
		{"width of no ligature", "Calibri", 900, 525, "", []string{"Mulhmedia", "Mehrheit"}},
		// Without a family table the real "h" must fit no ligature.
		{"unknown font, real h fits fi", "Verdana", 557, 525, "", []string{"Mulhmedia", "Mehrheit"}},
		{"unknown font, real h fits none", "Verdana", 557, 720, "", []string{"Multimedia", "Mehrheit"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			widths := byChar(calibriWidths, tc.drop)
			widths[5] = tc.width
			if tc.drop == "" {
				widths['h'] = tc.h
			}
			tu := selfMap(widths)
			tu[5] = 'h'
			p := &pdfB{}
			got := titleText(t, simpleTT(p, tc.base, widths, tu), p, lines...)
			for _, w := range tc.wants {
				if !strings.Contains(got, w) {
					t.Errorf("got %q, want %q", got, w)
				}
			}
		})
	}
}

// withProgram adds a font descriptor embedding the TrueType program
// prog to the simple font dictionary font.
func withProgram(p *pdfB, font string, prog []byte) string {
	ff := p.stream("", prog, true)
	fd := p.add(fmt.Sprintf("<< /Type /FontDescriptor /Flags 32 /FontFile2 %d 0 R >>", ff))
	return strings.TrimSuffix(font, ">>") + fmt.Sprintf("/FontDescriptor %d 0 R >>", fd)
}

// namedProgram is a TrueType program whose Unicode cmap maps each
// character of names to a glyph of that name.
func namedProgram(names map[rune]string) []byte {
	m := map[uint32]uint16{}
	glyphNames := []string{".notdef"}
	rs := make([]rune, 0, len(names))
	for r := range names {
		rs = append(rs, r)
	}
	slices.Sort(rs)
	for _, r := range rs {
		m[uint32(r)] = uint16(len(glyphNames)) //nolint:gosec // G115: a few glyphs.
		glyphNames = append(glyphNames, names[r])
	}
	return sfntProg(map[string][]byte{"cmap": cmapTable(map[string][]byte{"3,1": cmap4Sub(m, nil)}), "post": postTable(glyphNames)})
}

// A ligature glyph that the embedded font program names ("t_i", "f_t",
// "uniFB01") reads as its letters whatever the encoding, the ToUnicode
// map and its width say, in any font; a glyph the program names as the
// character it reads as stays that character even when its width is a
// ligature's.
func TestPDFLigatureByGlyphName(t *testing.T) {
	t.Parallel()
	// Advances per mille of three fonts that are not Calibri.
	aptos := map[rune]int{' ': 270, 'S': 560, 'e': 540, 'l': 240, 'c': 480, 'v': 500, 'Q': 700, ':': 250, 'E': 560,
		'i': 240, 'g': 540, 'n': 560, 's': 440, 'h': 560, 'a': 520, 'N': 700, 'o': 560, 't': 350, 'x': 500, 'J': 380,
		'f': 330, 'r': 360, 'u': 560, 'M': 860, 'p': 560, 'm': 860}
	dejavuBold := map[rune]int{' ': 348, 'S': 720, 'e': 678, 'l': 343, 'c': 593, 'v': 652, 'Q': 850, ':': 400, 'E': 683,
		'i': 343, 'g': 716, 'n': 712, 's': 595, 'h': 712, 'a': 675, 'N': 837, 'o': 687, 't': 478, 'x': 663, 'J': 372,
		'f': 435, 'r': 493, 'u': 712, 'M': 995, 'p': 716, 'm': 1042}
	for _, tc := range []struct {
		name, base string
		widths     map[rune]int
	}{
		{"aptos", "Aptos", aptos},
		{"aptos bold", "Aptos-Bold", aptos},
		{"dejavu bold", "DejaVuSans-Bold", dejavuBold},
		{"calibri", "Calibri", calibriWidths},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			widths := byChar(tc.widths, "")
			// The ligature glyphs sit at codes that read as "Q", "J" and
			// "p", at the width of those characters, so only their names
			// tell; ":" has the width of "ti", but the program names it
			// "colon".
			widths[':'] = tc.widths['t'] + tc.widths['i'] - 10
			widths['p'] = tc.widths['p']
			tu := selfMap(widths)
			prog := namedProgram(map[rune]string{'Q': "t_i", ':': "colon", 'J': "f_t", 'p': "uniFB01"})
			p := &pdfB{}
			font := withProgram(p, simpleTT(p, tc.base, widths, tu), prog)
			got := titleText(t, font, p, "SelecQve", "EigenschaJen", "pnal", "Note: x", "Note:x")
			for _, w := range []string{"Selective", "Eigenschaften", "final", "Note: x", "Note:x"} {
				if !strings.Contains(got, w) {
					t.Errorf("got %q, want %q", got, w)
				}
			}
		})
	}
}

// Without glyph names the width decides, by the font's own letters and
// for any font: a glyph is taken for the ligature whose letters together
// are about as wide and never narrower than it (a ligature glyph joins
// its letters, it does not spread them), so a glyph a little wider than
// "ff" but narrower than "ft" is "ft".
func TestPDFLigatureWidthNeverWiderThanLetters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, base string
		f, tw, i   int
	}{
		{"aptos", "Aptos", 330, 350, 240},
		{"dejavu bold", "DejaVuSans-Bold", 435, 478, 343},
		{"calibri", "Calibri", 305, 335, 229},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			widths := map[int]int{' ': 250, 'E': 560, 'i': tc.i, 'g': 520, 'e': 520, 'n': 540, 's': 430, 'c': 460, 'h': 540,
				'a': 500, 'f': tc.f, 't': tc.tw, ':': 260, 'S': 540, 'l': tc.i, 'v': 480}
			// Code 5: a little wider than "ff" and narrower than "ft".
			widths[5] = 2*tc.f + (tc.tw-tc.f)/3
			// Code 6: a little narrower than "ti".
			widths[6] = tc.tw + tc.i - 8
			tu := selfMap(widths)
			tu[5], tu[6] = ':', ':'
			p := &pdfB{}
			got := titleText(t, simpleTT(p, tc.base, widths, tu), p, `Eigenscha\005en`, `Selec\006ve`, "Note: Jahr")
			for _, w := range []string{"Eigenschaften", "Selective", "Note: Jahr"} {
				if !strings.Contains(got, w) {
					t.Errorf("got %q, want %q", got, w)
				}
			}
		})
	}
}
