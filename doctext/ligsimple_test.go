// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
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
// "t" or "f" to compare with, so Calibri's metrics decide.
func TestPDFSimpleFontLigatureByEncoding(t *testing.T) {
	t.Parallel()
	widths := byChar(calibriWidths, "tf>J")
	widths[0x3e], widths[0x4a] = 557, 616
	lines := []string{"Ini>alisierung", "EigenschaJen", "Mul>plexing", "x > y"}
	wants := []string{"Initialisierung", "Eigenschaften", "Multiplexing", "x > y"}
	for _, tc := range []struct {
		name string
		tu   map[int]rune
	}{
		{"no ToUnicode", nil},
		{"ToUnicode without the codes", selfMap(widths, 0x3e, 0x4a)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			got := titleText(t, simpleTT(p, "Calibri", widths, tc.tu), p, lines...)
			for _, w := range wants {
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
