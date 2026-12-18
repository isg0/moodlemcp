// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// cidFont is a composite font whose ToUnicode names each code by the
// character at its place in chars (code 1 is chars[0]), with the given
// widths per mille (500 for a character without one); enc writes a
// string of chars as its codes in hex. A character may stand twice:
// enc takes the first, a later one is reached as #n (code n).
func cidFont(p *pdfB, base, chars string, widths map[int]int) (font string, enc func(string) string) {
	rs := []rune(chars)
	var bf, w strings.Builder
	code := map[rune]int{}
	for i, r := range rs {
		fmt.Fprintf(&bf, "<%04X> <%04X> ", i+1, r)
		if _, ok := code[r]; !ok {
			code[r] = i + 1
		}
		wd, ok := widths[i+1]
		if !ok {
			wd = 500
		}
		fmt.Fprintf(&w, "%d ", wd)
	}
	cmap := fmt.Sprintf("begincmap\n1 begincodespacerange <0000> <FFFF> endcodespacerange\n%d beginbfchar %sendbfchar\nendcmap\n",
		len(rs), bf.String())
	tu := p.stream("", []byte(cmap), true)
	font = fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /ABCDEF+%s /Encoding /Identity-H /ToUnicode %d 0 R "+
		"/DescendantFonts [<< /Type /Font /Subtype /CIDFontType2 /DW 500 /W [1 [%s]] >>] >>", base, tu, w.String())
	enc = func(s string) string {
		var b strings.Builder
		b.WriteByte('<')
		for i := 0; i < len(s); {
			if s[i] == '#' {
				n, err := strconv.Atoi(s[i+1 : i+3])
				if err != nil {
					panic(err)
				}
				fmt.Fprintf(&b, "%04X", n)
				i += 3
				continue
			}
			r := []rune(s[i:])[0]
			fmt.Fprintf(&b, "%04X", code[r])
			i += len(string(r))
		}
		b.WriteByte('>')
		return b.String()
	}
	return font, enc
}

// Title fonts of office exports name the "ti" and "ft" ligature glyphs
// as ">", ":" or "J". The width tells the ligature, also for a
// punctuation code, and a ligature glyph that ends one string of a
// kerned title (TJ) is read with the letter that starts the next one. A
// real ">" between spaces stays.
func TestPDFTitleLigatures(t *testing.T) {
	t.Parallel()
	// Codes 1-6: t i f > : J; 1 t 335, 2 i 229, 3 f 305; 4 ">" and 5 ":"
	// as wide as "ti", 6 "J" as wide as "ft"; code 7 is the real ">"
	// (as wide as "fi" is not: 400).
	chars := "tif>:J>" + "InalsergucvEhSbpRTCP "
	widths := map[int]int{1: 335, 2: 229, 3: 305, 4: 564, 5: 564, 6: 640, 7: 400}
	for _, tc := range []struct{ name, ops, want string }{
		{"one string", "[%s] TJ", "Ini>alisierung|Initialisierung"},
		{"kerned title", "[%s] TJ", "Ini|-12|>|8|alisierung|Initialisierung"},
		{"colon in a word", "[%s] TJ", "Selec|:|ve Repeat|Selective Repeat"},
		{"J in a word", "[%s] TJ", "Eigensch|-5|aJen|Eigenschaften"},
		{"real sign", "[%s] TJ", "a #07 b|a > b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			font, enc := cidFont(p, "Calibri-Bold", chars, widths)
			parts := strings.Split(tc.want, "|")
			want := parts[len(parts)-1]
			var arr strings.Builder
			for _, s := range parts[:len(parts)-1] {
				if s != "" && (s[0] == '-' || s[0] >= '0' && s[0] <= '9') {
					arr.WriteString(s + " ")
					continue
				}
				arr.WriteString(enc(s) + " ")
			}
			content := "BT /F1 24 Tf 72 700 Td " + fmt.Sprintf(tc.ops, arr.String()) + " ET\n"
			got := readAll(t, extract(t, buildPDF(t, p, font, true, content)))
			if !strings.Contains(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// A composite Wingdings font (a subset in a PowerPoint export) uses its
// own glyph numbers as codes; its ToUnicode names the arrow by its
// Wingdings byte ("à" for 0xE0) or in the private use area. The byte
// decides, not the glyph number; a real symbol in the ToUnicode stays.
func TestPDFCompositeWingdings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, base, chars, want string }{
		{"latin byte", "Wingdings-Regular", "\u00e0", "x → y"},
		{"private use", "Wingdings-Regular", "\uf0e0", "x → y"},
		{"real arrow", "Wingdings-Regular", "\u21d2", "x ⇒ y"},
		{"wingdings 3 arrow", "Wingdings3", "\u00e0", "x → y"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			sym, enc := cidFont(p, tc.base, tc.chars, nil)
			fonts := map[string]string{"F1": helv, "F2": sym}
			content := "BT /F1 12 Tf 72 700 Td (x ) Tj /F2 12 Tf " + enc(tc.chars) + " Tj /F1 12 Tf ( y) Tj ET\n"
			got := readAll(t, extract(t, pdfWithB(t, p, fonts, content)))
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
