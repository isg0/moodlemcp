// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import "testing"

// A long word (6 or more letters) at the start of a word matches fully
// only as itself or with a known ending (Termine, Klausuren, solutions);
// a longer word that only starts with its letters is another word
// (Terminal, terminate), the start of a compound counts half
// (Prüfungsamt).
func TestMatchLongWordsTakeKnownEndingsOnly(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		query, text string
		want        int
	}{
		{"Termin", "Der Terminal-Server", 0},
		{"Termin", "terminate the process", 0},
		{"Termin", "Terminal", 0},
		{"Termin", "Termin am Montag", weightText},
		{"Termin", "Termine im Februar", weightText},
		{"Termin", "an allen Terminen", weightText},
		{"Termin", "des Termins wegen", weightText},
		{"Klausur", "Die Klausuren", weightText},
		{"solution", "Solutions of sheet 3", weightText},
		{"lecture", "Lectures start Monday", weightText},
		{"lecture", "Recorded lectured", weightText},
		{"Prüfung", "Prüfungen im Juli", weightText},
		{"Prüfung", "Das Prüfungsamt", weightText / 2},
		{"Vorlesung", "Vorlesungsverzeichnis", weightText / 2},
		{"exercise", "Exercises for week 2", weightText},
	} {
		if got := match(parseQuery(c.query), "", c.text, 80).score; got != c.want {
			t.Errorf("%q in %q: score %d, want %d", c.query, c.text, got, c.want)
		}
	}
}
