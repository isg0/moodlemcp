// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"slices"
	"testing"
)

// A root sign that the content stream shows after the text under it is
// taken from where it stands once that text has grown by "√".
func TestApplyBarsRootSignAfterItsText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		line string
		root int
		want string
	}{
		{"ab√", 2, "√ab"}, {"a b√ c", 3, "√(a b) c"},
	} {
		text := tc.line[:tc.root]
		p := barsOn([]string{tc.line}, []float64{700}, run(0, 0, text, 110, 700), run(0, tc.root, "√", 105, 708))
		p.bars = []bar{{110, 708.5, 110 + 5*float64(len(text)), 708.9}}
		p.applyBars()
		if !slices.Equal(p.lines, []string{tc.want}) {
			t.Errorf("%s: %q, want %q", tc.line, p.lines, tc.want)
		}
	}
}

// A script brace opened between the parts of a fraction goes with them.
func TestApplyBarsTakesTheBraceOfAPart(t *testing.T) {
	t.Parallel()
	p := barsOn([]string{"x = a_{b} + 1"}, []float64{700}, run(0, 4, "a", 102, 707), run(0, 7, "b", 102, 693))
	p.bars = []bar{{100, 702.3, 109, 702.8}}
	p.applyBars()
	if !slices.Equal(p.lines, []string{"x = a/b + 1"}) {
		t.Errorf("lines %q", p.lines)
	}
}
