// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import "testing"

// A word matches where a reader sees it: at the start of a word with at
// most an ending (exams, Tests, Termine) or the start of a compound
// (Bonuspunkte); a word of 6 or more letters also inside a compound
// (Abschlussklausur), weighted lower. Words that only contain the letters
// (Example, determine, contest) do not match.
func TestMatchWordsWhereAReaderSeesThem(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		query, text string
		want        int
	}{
		{"exam", "An Example of a proof", 0},
		{"exam", "More examples follow", 0},
		{"exam", "The exam is on Monday", weightText},
		{"exam", "Both exams are written", weightText},
		{"exam", "Exam-Termin: 3. Februar", weightText},
		{"exam", "Das Examen", weightText},
		{"Termin", "determine the result", 0},
		{"Termin", "Termine im Februar", weightText},
		{"Termin", "Der Klausurtermin steht fest", weightText / 2},
		{"Test", "a programming contest", 0},
		{"Test", "Tests and more", weightText},
		{"Test", "Das Testat zählt", weightText},
		{"Klausur", "Die Abschlussklausur", weightText / 2},
		{"Klausur", "Die Klausur", weightText},
		{"Bonus", "Bonuspunkte für Blatt 3", weightText / 2},
		{"Bonus", "Der Bonus", weightText},
		{"ws", "answers", 0},
		{"ws", "WS 26", weightText},
	} {
		if got := match(parseQuery(c.query), "", c.text, 80).score; got != c.want {
			t.Errorf("%q in %q: score %d, want %d", c.query, c.text, got, c.want)
		}
	}
	// A name that holds the word inside a compound weighs less than one
	// that holds it as a word.
	if inner, word := match(parseQuery("Klausur"), "Abschlussklausur", "", 80).score, match(parseQuery("Klausur"), "Klausur", "", 80).score; inner == 0 || inner >= word {
		t.Errorf("name scores: inner %d, word %d", inner, word)
	}
}

// Decomposed letters (a base letter and a combining mark, as macOS writes
// file names) match like the composed ones, both ways and written out.
func TestMatchDecomposedLetters(t *testing.T) {
	t.Parallel()
	decomposed := "Prüfung"
	for _, c := range []struct{ query, text string }{
		{"Prüfung", "Die " + decomposed + " am Montag"},
		{"Pruefung", "Die " + decomposed + " am Montag"},
		{"Prufung", "Die " + decomposed + " am Montag"},
		{decomposed, "Die Prüfung am Montag"},
		{decomposed, "Die Pruefung am Montag"},
	} {
		if m := match(parseQuery(c.query), "", c.text, 80); m.score != weightText {
			t.Errorf("%q in %q: %+v", c.query, c.text, m)
		}
	}
}
