// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"testing"
)

// exponentFraction sets "so <base>^{<num>/<den>} holds" at size s the
// way pdfTeX does with Computer Modern: the fraction is in script style
// (its parts at scriptscript size, 0.5 s, its rule on the axis of the
// script font), raised by the superscript shift (σ13 = 0.413 in display
// style, σ14 = 0.363 in text style: The TeXbook, appendix G, rules 15
// and 18).
func exponentFraction(s, shift float64, base, num, den string) string {
	ss, sss := 0.7*s, 0.5*s
	p := &tex{}
	x := p.text(72, 600, s, "so "+base)
	y := 600 + shift*s
	axis, th := 0.25*ss, 0.04*ss
	u, v := 0.394*ss, 0.365*ss
	w := max(width(num, sss), width(den, sss))
	pad := 0.12 * ss
	p.text(x+pad+(w-width(num, sss))/2, y+u, sss, num)
	p.text(x+pad+(w-width(den, sss))/2, y-v, sss, den)
	p.rule(x+pad, y+axis-th/2, x+pad+w, y+axis+th/2)
	p.text(x+w+2*pad+0.2*s, 600, s, "holds")
	return p.b.String()
}

// A fraction in an exponent, e^{n/m} or x^{1/2}, is common in analysis
// scripts and exercise sheets. The line first reads both parts as
// scripts ("e^{n}^{m}"); the bar then must make them one fraction again.
// Read wrong, a student sees e^{n}^{m} (a power of a power) or a marker
// where the square root x^{1/2} was.
func TestPDFFractionInExponent(t *testing.T) {
	t.Parallel()
	for _, s := range []float64{8, 10, 12} {
		for _, tc := range []struct {
			name           string
			base, num, den string
			want           string
		}{
			{"e^{n/m}", "e", "n", "m", "so e^{n/m} holds"},
			{"x^{1/2}", "x", "1", "2", "so x^{1/2} holds"},
			{"2^{p/q}", "2", "p", "q", "so 2^{p/q} holds"},
		} {
			// \[ e^{\frac{n}{m}} \]: display style.
			t.Run(fmt.Sprintf("display %s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				if got := barPage(t, exponentFraction(s, texSup1, tc.base, tc.num, tc.den)); got != "[page 1]\n"+tc.want+"\n" {
					t.Errorf("got %q, want %q", got, tc.want)
				}
			})
			// $e^{\frac{n}{m}}$ in running text: text style, the
			// denominator's baseline about 1 pt above the line's.
			t.Run(fmt.Sprintf("text %s/%g", tc.name, s), func(t *testing.T) {
				t.Parallel()
				if got := barPage(t, exponentFraction(s, texSup2, tc.base, tc.num, tc.den)); got != "[page 1]\n"+tc.want+"\n" {
					t.Errorf("got %q, want %q", got, tc.want)
				}
			})
		}
	}
}
