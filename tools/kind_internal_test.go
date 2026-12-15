// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import "testing"

// The kind rules go from the most specific to the weakest: code by its
// extension, solutions, exam practice, exam information, organization
// slides, exercises, slides, papers and books, scripts, weak hints.
func TestFileKindOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ file, activity, section, want string }{
		{"Übungsklausur.pdf", "", "", kindOther},
		{"Probeklausur WS24.pdf", "", "", kindOther},
		{"Lösung zur Probeklausur.pdf", "", "", kindSolution},
		{"aufgabe3.py", "Blatt 1 Aufgabe 3 (Python Template)", "", kindOther},
		{"blatt2_data.zip", "", "Übungen", kindOther},
		{"AlgoDat25 Übung Orga.pdf", "", "", kindSlides},
		{"Klausurinfo (DE).pdf", "", "", kindScript},
		{"Übungsblatt 4.pdf", "", "", kindSheet},
		{"UE3 Folien.pdf", "", "", kindSlides},
		{"Tutorial Git.pdf", "", "", kindScript},
		{"Vorlesung 3.pdf", "", "", kindSlides},
		{"Paper [2019].pdf", "", "Übungen", kindOther},
		{"Recording.mp4", "Blatt 3", "", kindOther},
		// "slide" only as a word.
		{"Landslide data.pdf", "", "", kindOther},
		{"lecture_slides_05.pdf", "", "", kindSlides},
	} {
		if got := fileKind(tc.file, tc.activity, tc.section); got != tc.want {
			t.Errorf("fileKind(%q, %q, %q) = %q, want %q", tc.file, tc.activity, tc.section, got, tc.want)
		}
	}
}
