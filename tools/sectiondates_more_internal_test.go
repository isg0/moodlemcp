// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"testing"
	"time"
)

// A dotted range shares its dash ("12.11.-18.11."), a chapter number is
// no date ("Kapitel 2.10. Bäume"), and a calendar week is Monday to
// Sunday ("KW 45").
func TestNameRangeRangesChaptersWeeks(t *testing.T) {
	t.Parallel()
	ref := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)
	for name, want := range map[string]string{
		"Woche 6: 12.11.-18.11.": "2026-11-12 2026-11-18",
		"12.11.2026-18.11.2026":  "2026-11-12 2026-11-18",
		"Kapitel 2.10. Bäume":    "",
		"Chapter 3.11 Graphs":    "",
		"Vorlesung 2.10. Bäume":  "2026-10-02 2026-10-02",
		"KW 45":                  "2026-11-02 2026-11-08",
		"Kalenderwoche 2/2027":   "2027-01-11 2027-01-17",
		"KW45 - 12.11.":          "2026-11-02 2026-11-12",
		"Kw 60":                  "",
		"Network KW":             "",
	} {
		d, ok := nameRange(name, ref, time.UTC)
		got := ""
		if ok {
			got = d.from.Format(time.DateOnly) + " " + d.to.Format(time.DateOnly)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}
