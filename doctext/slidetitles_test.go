// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"slices"
	"testing"
)

// The title of a slide is its line in the largest font, when that font
// stands out from the body text (by titleScale at least).
func TestSlideTitleByFontSize(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		lines   []string
		heights []float64
		want    string
	}{
		// A title slide's two lines: the title on top, one line below.
		{"title and one line", []string{"Graph Theory", "Winter term, week 1"}, []float64{28, 14}, "Graph Theory"},
		// A title that wraps onto a second line in the same size: its
		// first line names the slide.
		{"title on two lines", []string{"Shortest paths in", "weighted graphs", "Dijkstra keeps a queue of vertices."}, []float64{24, 24, 16}, "Shortest paths in"},
		// A PowerPoint slide with a 20-point title over 16-point bullets:
		// exactly titleScale larger is a title.
		{"title exactly 1.25 times the body", []string{"Heaps", "A heap keeps its minimum on top.", "Insert and delete take log n."}, []float64{20, 16, 16}, "Heaps"},
		// A page of a script whose run-in heading is set barely larger
		// (13 over 12 points): no slide title.
		{"heading barely larger", []string{"Remarks", "The proof uses induction on n.", "Each step adds one vertex."}, []float64{13, 12, 12}, ""},
	} {
		if got := largestLine(c.lines, c.heights); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A cover page set all in bold (the title page of an exam or a thesis):
// bold does not stand out when everything is bold, so no line counts as
// a heading for being bold. A heading in bold over plain body text does.
func TestAllBoldPageHasNoBoldHeading(t *testing.T) {
	t.Parallel()
	lines := []string{"Final Exam", "Discrete Structures", "Duration: 90 minutes"}
	heights := []float64{12, 12, 12}
	if got := emphasized(lines, heights, []bool{true, true, true}); slices.Contains(got, true) {
		t.Errorf("all bold: %v", got)
	}
	if got := emphasized(lines, heights, []bool{true, false, false}); !slices.Equal(got, []bool{true, false, false}) {
		t.Errorf("bold heading: %v", got)
	}
}
