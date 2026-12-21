// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import "testing"

// Whether a code is read as a ligature is decided by relative widths. In
// the font below "ti" is 0.5 wide; each case gives a second code of the
// same character, the family's width of it, and what the first code is.
// A wrong decision changes letters: "Multimedia" reads "Mulhmedia", or a
// real N reads "ti".
func TestGuessLigaturesByWidth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		char              string
		width, other, own float64
		want              ligGuess
	}{
		{"capital, far from the other code", "N", 0.5, 0.75, 0, ligGuess{text: "ti", sure: true}},
		{"capital, a little off the other code", "N", 0.5, 0.45, 0, ligGuess{text: "ti"}},
		{"capital, nearer to the ligature", "N", 0.475, 0.53, 0, ligGuess{text: "ti"}},
		{"capital, as wide as the other code", "N", 0.5, 0.52, 0, ligGuess{}},
		{"lower case, off its own width", "h", 0.5, 0.95, 0.52, ligGuess{text: "ti"}},
		{"lower case, nearer to the ligature", "h", 0.49, 0.95, 0.52, ligGuess{text: "ti"}},
		{"lower case, its own width", "h", 0.5, 0.95, 0.505, ligGuess{}},
		{"lower case, nearer to its own width", "h", 0.475, 0.95, 0.46, ligGuess{}},
		{"lower case, nearer to the ligature than to the other code", "h", 0.49, 0.52, 0.95, ligGuess{text: "ti"}},
		{"lower case, nearer to the other code", "h", 0.475, 0.46, 0.95, ligGuess{}},
	} {
		fam := &metrics{}
		fam.ascii[tc.char[0]-' '] = tc.own
		ft := &pfont{
			toUni:  map[uint32]string{1: tc.char, 2: tc.char, 't': "t", 'i': "i"},
			widths: map[uint32]float64{1: tc.width, 2: tc.other, 't': 0.3, 'i': 0.2},
		}
		ft.guessLigatures(fam)
		if got := ft.ligs[1]; got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
