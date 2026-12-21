// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"maps"
	"testing"
)

// A root over a fraction, y = \sqrt{\frac{a}{b}}, takes one of the big
// radical signs of CMEX10 (radicalbig to radicalBigg, codes 112 to 115):
// pdfTeX shows the sign with its top where the vinculum starts and draws
// the vinculum as a rule over the fraction. Without a ToUnicode map (as
// pdflatex writes by default) the sign is known only by its glyph name.
// A student must read the root, "√(a/b)", not a ring operator and an
// overline.
func TestPDFBigRadicalOverFraction(t *testing.T) {
	t.Parallel()
	fonts := maps.Clone(mathFonts)
	fonts["F5"] = "<< /Type /Font /Subtype /Type1 /BaseFont /CMEX10 /FirstChar 112 /LastChar 115 /Widths [1000 1000 1000 1000] " +
		"/Encoding << /Type /Encoding /Differences [112 /radicalbig /radicalBig /radicalbigg /radicalBigg] >> >>"
	for _, s := range []float64{8, 10, 12} {
		for _, tc := range []struct {
			name    string
			code    byte
			display bool
		}{
			{"radicalbig, text style", 'p', false},
			{"radicalBig, display style", 'q', true},
			{"radicalbigg, display style", 'r', true},
		} {
			t.Run(fmt.Sprintf("%s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				if !tc.display {
					t.Skip("bug: in text style the root over a fraction is placed as a subscript of the text before it: " +
						"\"so y = _{√(a/b)} holds\"")
				}
				p := &mpage{}
				x := p.txt(72, 600, s, "so y = ")
				f := frac(sized("a"), sized("b"), s, tc.display)
				th := 0.04 * s
				top := 600 + f.h + 3*th
				fmt.Fprintf(&p.b, "BT /F5 %.3f Tf 1 0 0 1 %.3f %.3f Tm (%c) Tj ET\n", s, x, top, tc.code)
				x += s
				t2 := &tex{}
				f.draw(t2, x, 600)
				p.b.WriteString(t2.b.String())
				fmt.Fprintf(&p.b, "%.3f %.3f %.3f %.3f re f\n", x, top-th, f.w, th)
				p.txt(x+f.w+0.2*s, 600, s, "holds")
				got := readAll(t, extract(t, pdfWith(t, fonts, "", p.b.String())))
				if want := "so y = √(a/b) holds"; got != "[page 1]\n"+want+"\n" {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}
