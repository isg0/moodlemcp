// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"testing"
	"time"
)

// Section names with dates in the forms teachers write, and names whose
// numbers are no dates.
func TestNameRange(t *testing.T) {
	t.Parallel()
	ref := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)
	for name, want := range map[string]string{
		"12 October - 18 October":       "2026-10-12 2026-10-18",
		"12. Oktober bis 18. Oktober":   "2026-10-12 2026-10-18",
		"Week 3 (Oct 26 - Oct 30)":      "2026-10-26 2026-10-30",
		"Termin: 03.11.26":              "2026-11-03 2026-11-03",
		"Sitzung 2026-11-12, Raum 1.02": "2026-11-12 2026-11-12",
		"Exam February 2nd, 2027":       "2027-02-02 2027-02-02",
		"Ferien 21.12. - 6.01.":         "2026-12-21 2027-01-06",
		"31.02.2027":                    "",
		"KW 45":                         "2026-11-02 2026-11-08",
		"Kapitel 1.2. und 3.4.":         "",
		"Markov chains 3":               "",
		"Version 2.10.3":                "",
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
