// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// A Beamer deck whose first slide is built up with \pause: page 1 shows
// the title, page 2 the title and the first point. The step on page 1
// folds into page 2 like any later overlay, so the title is read once
// and page 2 stands for pages 1-2. The shared text is 20 runes, the
// least that counts as an overlay (a title alone), and 26 runes.
func TestOverlayOnTheFirstPage(t *testing.T) {
	t.Parallel()
	for _, title := range []string{"Graphs and Matchings", "Graphs and Perfect Matches"} {
		d := extract(t, buildPDF(t, nil, helv, false,
			textOps(title),
			textOps(title, "A matching pairs vertices."),
			textOps("Summary", "Every tree is bipartite.")))
		text := readAll(t, d)
		if strings.Count(text, title) != 1 || !strings.Contains(text, "[pages 1-2]\n"+title+"\nA matching pairs vertices.") {
			t.Errorf("%q:\n%s", title, text)
		}
	}
}

// A quiz slide with the same answer line under two questions, then the
// next slide that keeps one question: page 1 is not a step of page 2
// (one of its two answer lines is not on page 2), so both pages stay and
// no line of page 1 is lost.
func TestRepeatedLineIsNotAnOverlay(t *testing.T) {
	t.Parallel()
	opts := "( ) true    ( ) false"
	d := extract(t, buildPDF(t, nil, helv, false,
		textOps("Quiz: true or false?", "Every tree is a graph.", opts, "Every graph is a tree.", opts),
		textOps("Quiz: true or false?", "Every tree is a graph.", opts, "Every graph is a tree.", "Answer: the second is false."),
		textOps("Summary", "Trees are graphs.")))
	text := readAll(t, d)
	if strings.Count(text, opts) != 3 || strings.Contains(text, "[pages 1-2]") {
		t.Errorf("quiz pages folded:\n%s", text)
	}
}
