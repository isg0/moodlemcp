// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"
)

// Where a word matches: a long word after exactly three letters of a
// compound, a short word with a four-letter tail (not ending in s, e or
// n) as a compound's start; decomposed umlauts match written out.
func TestMatchEdges(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		query, text string
		want        int
	}{
		{"Klausur", "Die Proklausur", weightText / 2},
		{"Klausur", "Die Exklausur", 0},
		{"Bonus", "Die Bonuszahl", weightText / 2},
		{"Test", "Testxyz", 0},
		{"Test", "Testhose", 0},
		{"Baer", "Der Bär", weightText},
		{"Koeln", "In Köln", weightText},
		{"Kuehe", "Die Kühe", weightText},
		{"Bier", "Das Bïr", 0},
	} {
		if got := match(parseQuery(c.query), "", c.text, 80).score; got != c.want {
			t.Errorf("%q in %q: score %d, want %d", c.query, c.text, got, c.want)
		}
	}
	// Three words found add the bonus twice.
	if got := match(parseQuery("Klausur Termin Raum"), "", "Klausur Termin Raum", 80).score; got != 3*weightText+2*searchMoreWords {
		t.Errorf("three words: score %d", got)
	}
}

// The snippet: a name-only hit has none; a word at the start of the text
// gives one from there, also when a later word is found too; a short text
// is whole without ellipses; a long one is cut at whole words.
func TestSnippetEdges(t *testing.T) {
	t.Parallel()
	if m := match(parseQuery("Klausur"), "Klausur", "Alles zum Termin", 80); m.snippet != "" {
		t.Errorf("name-only hit snippet %q", m.snippet)
	}
	if m := match(parseQuery("Klausur"), "", "Klausur am Montag", 80); m.snippet != "Klausur am Montag" {
		t.Errorf("word at the start: %q", m.snippet)
	}
	far := "Klausur " + strings.Repeat("filler ", 40) + "Bonus am Ende"
	if m := match(parseQuery("Bonus Klausur"), "", far, 80); !strings.HasPrefix(m.snippet, "Klausur filler") {
		t.Errorf("two words far apart: %q", m.snippet)
	}
	if s := snippetAt("ab cd Klausur ef", 6, 80); s != "ab cd Klausur ef" {
		t.Errorf("short text %q", s)
	}
	var words []string
	for i := range 60 {
		words = append(words, "w"+strings.Repeat(string(rune('a'+i%26)), 4))
	}
	text := strings.Join(words, " ")
	at := len([]rune(strings.Join(words[:30], " "))) + 1
	s := snippetAt(text, at, 40)
	if !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "…") {
		t.Fatalf("long text snippet %q", s)
	}
	for _, w := range strings.Fields(strings.Trim(s, "…")) {
		if len(w) != 5 || w[0] != 'w' {
			t.Errorf("a cut word %q in %q", w, s)
		}
	}
}
