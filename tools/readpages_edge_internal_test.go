// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/doctext"
)

// The hint names at most maxSentPages pages and counts the rest; with
// exactly that many pages nothing is left to count.
func TestVisualPagesCountsTheRest(t *testing.T) {
	t.Parallel()
	pages := func(n int) []int {
		p := make([]int, n)
		for i := range p {
			p[i] = 2 * (i + 1)
		}
		return p
	}
	exact := visualPages(readFileOut{Kind: doctext.KindPDF, LittleText: pages(maxSentPages)})
	if !strings.HasPrefix(exact, "pages 2, 4, 6, 8, 10, 12, 14, 16, 18, 20 are mostly images") {
		t.Errorf("exact %q", exact)
	}
	over := visualPages(readFileOut{Kind: doctext.KindPDF, ImageHeavy: pages(maxSentPages + 3)})
	if !strings.HasPrefix(over, "pages 2, 4, 6, 8, 10, 12, 14, 16, 18, 20 and 3 more are mostly images") {
		t.Errorf("over %q", over)
	}
}
