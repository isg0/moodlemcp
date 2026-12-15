// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"
)

func TestParseQuery(t *testing.T) {
	t.Parallel()
	got := parseQuery(`Klausur, "erlaubte Hilfsmittel"; Prüfung klausur x ` + "\tBonus")
	var raw []string
	for _, term := range got {
		raw = append(raw, term.raw)
	}
	want := []string{"Klausur", "erlaubte Hilfsmittel", "Prüfung", "Bonus"}
	if len(raw) != len(want) {
		t.Fatalf("terms %q, want %q", raw, want)
	}
	for i := range want {
		if raw[i] != want[i] {
			t.Errorf("term %d: %q, want %q", i, raw[i], want[i])
		}
	}
	if got[2].plain != "prufung" || got[2].trans != "pruefung" {
		t.Errorf("folds %q %q", got[2].plain, got[2].trans)
	}
	var many []string
	for i := range 20 {
		many = append(many, "w"+string(rune('a'+i))+"x")
	}
	if n := len(parseQuery(strings.Join(many, " "))); n != maxSearchTerms {
		t.Errorf("%d terms, want %d", n, maxSearchTerms)
	}
}

func TestMatchSnippetAndScore(t *testing.T) {
	t.Parallel()
	terms := parseQuery("Straße Klausur")
	long := "Am Anfang steht viel Text, der nichts mit dem Thema zu tun hat, und noch mehr davon, damit der Ausschnitt geschnitten wird. " +
		"Die Klausur findet in der Hauptstrasse 5 statt. Danach folgt wieder sehr viel Text ohne jeden Bezug zum Thema der Suche hier."
	m := match(terms, "", long, 80)
	// Straße is inside Hauptstrasse: half the weight.
	if m.score != weightText+weightText/2+searchMoreWords || len(m.matched) != 2 {
		t.Errorf("score %d matched %v", m.score, m.matched)
	}
	if m.snippet == "" || m.snippet[:3] != "…" || m.snippet[len(m.snippet)-3:] != "…" {
		t.Errorf("snippet %q", m.snippet)
	}
	if n := match(terms, "Klausur", "", 80); n.score != weightName || n.snippet != "" {
		t.Errorf("name match %+v", n)
	}
	if n := match(parseQuery("ws"), "", "answers", 80); n.score != 0 {
		t.Errorf("short word inside a word: %+v", n)
	}
	if n := match(parseQuery("ws"), "", "WS 26", 80); n.score == 0 {
		t.Errorf("short word at a word start: %+v", n)
	}
}
