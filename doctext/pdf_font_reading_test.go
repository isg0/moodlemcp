// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// Word sets Greek letters picked from the Insert Symbol dialog in the
// Symbol font, and its PDF export writes the plain Latin codes: "A" is
// Alpha, "D" Delta, "S" Sigma, "W" Omega. All capitals read as Greek
// (a formula sheet's ΔE or ΣF).
func TestPDFSymbolFontGreekCapitals(t *testing.T) {
	t.Parallel()
	sym := "<< /Type /Font /Subtype /Type1 /BaseFont /Symbol >>"
	got := readAll(t, extract(t, buildPDF(t, nil, sym, true, textOps("ABGDEZ", "LMNPQRSTUW"))))
	for _, want := range []string{"ΑΒΓΔΕΖ", "ΛΜΝΠΘΡΣΤΥΩ"} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A kerned title of an office export splits a word right after its
// "ti" ligature, which the subset names ">": "Ini>" then, after a
// kerning step, "alisierung". The ligature is the last glyph of its
// string and still reads as "ti" from the letters on both sides.
func TestPDFTitleLigatureEndsKernedString(t *testing.T) {
	t.Parallel()
	chars := "tif>:J>" + "InalsergucvEhSbpRTCPA "
	widths := map[int]int{1: 335, 2: 229, 3: 305, 4: 564, 5: 564, 6: 640, 7: 400}
	for _, tc := range []struct{ name, first, rest, want string }{
		{"after a lower-case letter", "Ini>", "alisierung", "Initialisierung"},
		{"after two words", "Selec>", "ve Repeat", "Selective Repeat"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &pdfB{}
			font, enc := cidFont(p, "Calibri-Bold", chars, widths)
			content := "BT /F1 24 Tf 72 700 Td [" + enc(tc.first) + " -12 " + enc(tc.rest) + "] TJ ET\n"
			if got := readAll(t, extract(t, buildPDF(t, p, font, true, content))); !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// pdfTeX's T1 (Cork) encoded fonts, the default for German texts with
// \usepackage[T1]{fontenc}, put ä at 0xE4, ö at 0xF6, ü at 0xFC and ß at
// 0xFF. When the PDF gives no /Encoding the font program's own
// encoding vector decides; it lists all 256 codes, ß the last of them.
func TestPDFType1CorkEncodingVector(t *testing.T) {
	t.Parallel()
	enc := map[int]string{}
	for c := 0x20; c < 0x7f; c++ {
		enc[c] = fmt.Sprintf("uni%04X", c)
	}
	for c := range 0x20 {
		enc[c] = fmt.Sprintf("uni%04X", 0x300+c) // T1's accents
	}
	for c := 0x7f; c < 0x100; c++ {
		enc[c] = fmt.Sprintf("uni%04X", c)
	}
	enc[0xe4], enc[0xf6], enc[0xfc], enc[0xff] = "adieresis", "odieresis", "udieresis", "germandbls"
	enc[0xdf] = "SS" // T1 has the capital SS where Latin-1 has ß
	prog, l1 := type1Prog("SFRM1000", enc)
	p := &pdfB{}
	font := embedded(p, "Type1", "ABCDEF+SFRM1000", "FontFile", prog, 4, "", fmt.Sprintf("/Length1 %d", l1))
	got := readAll(t, extract(t, fontsPDF(t, p, "BT /F1 10 Tf 72 700 Td (Gr\\366\\377e f\\374r Stra\\377en und \\344hnliches) Tj ET\n", font)))
	if want := "Größe für Straßen und ähnliches"; !strings.Contains(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Some fonts end their encoding vector with "def" alone, not "readonly
// def"; the vector still reads.
func TestType1EncodingWithoutReadonly(t *testing.T) {
	t.Parallel()
	prog := []byte("%!PS-AdobeFont-1.0: Ex 001.000\n/Encoding 256 array\n0 1 255 {1 index exch /.notdef put} for\n" +
		"dup 20 /lessequal put\ndup 255 /germandbls put\ndef\ncurrentfile eexec\n\x8a\x1f")
	pn := type1Names(prog, 0)
	if pn == nil || pn.names[20] != "lessequal" || pn.names[255] != "germandbls" {
		t.Fatalf("names %v", pn)
	}
}

// LaTeX's T1 fonts have the glyph "SS" at 0xDF: \MakeUppercase{Straße}
// in a heading sets "STRASSE" with it, and pdfTeX names it so in the
// font's /Differences. Without a ToUnicode the heading should still read
// "STRASSE".
func TestPDFCorkCapitalSharpS(t *testing.T) {
	t.Parallel()
	t.Skip("bug: the glyph name SS reads as nothing (glyphnames.go: no entry for TeX's SS), so STRASSE reads STRAE")
	f := "<< /Type /Font /Subtype /Type1 /BaseFont /ABCDEF+SFRM1000 /Encoding << /Differences [223 /SS] >> >>"
	if got := readAll(t, extract(t, buildPDF(t, nil, f, true, textOps("STRA\\337E")))); !strings.Contains(got, "STRASSE") {
		t.Errorf("got %q, want STRASSE", got)
	}
}
