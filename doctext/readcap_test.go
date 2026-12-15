// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Read never returns more than maxRunes characters (unless the first line
// alone is longer): the blank line between pages counts too.
func TestReadOfPagesStaysWithinMaxRunes(t *testing.T) {
	t.Parallel()
	d := extract(t, buildPDF(t, nil, helv, false, textOps("Page one text"), textOps("Page two text"), textOps("Page three text")))
	first := utf8.RuneCountInString("[page 1]\nPage one text\n")
	for limit := first; limit <= 90; limit++ {
		c, err := d.Read(Selection{}, limit)
		if err != nil {
			t.Fatal(err)
		}
		if n := utf8.RuneCountInString(c.Text); n > limit {
			t.Errorf("limit %d: %d runes %q", limit, n, c.Text)
		}
	}
	// A limit that fits two pages and not the third returns two.
	if c, _ := d.Read(Selection{}, 66); strings.Count(c.Text, "[page") != 2 {
		t.Errorf("66: %q", c.Text)
	}
}
