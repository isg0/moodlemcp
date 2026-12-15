// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"slices"
	"testing"
)

// Two semesters with one separator between them are both read
// ("WS25/SS26"); a year pair that is not one reads as the first year
// alone in a course's names, while a label the user gives stays strict.
func TestSemestersInSharedSeparatorAndBadPair(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][]string{
		"Databases WS25/SS26": {"WiSe 2025/26", "SoSe 2026"},
		"WS25-SS26":           {"WiSe 2025/26", "SoSe 2026"},
		"INF-WS25-01":         {"WiSe 2025/26"},
		"SS2026-10":           {"SoSe 2026"},
		"ALGOWS26":            nil,
		"WS26ss27":            {"WiSe 2026/27"},
	} {
		var got []string
		for _, s := range semestersIn(in) {
			got = append(got, s.String())
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
	if s, ok := parseSemester("SS 2026-10"); ok {
		t.Errorf("label with a bad year pair read as %v", s)
	}
}

// Teacher names match word by word from the start of a word, in any
// order, without titles: "Prof. Müller" and "Müller, Ada" find Ada
// Müller, "Ott" does not find Scott.
func TestTeacherMatchWordPrefixes(t *testing.T) {
	t.Parallel()
	names := []string{"Prof. Dr. Ada Müller", "Grace Scott"}
	for q, want := range map[string]bool{
		"Prof. Müller": true, "Müller, Ada": true, "Dr. Mueller": true, "Mül": true, "Ott": false, "Scott": true,
		"ada scott": false, "Prof.": false, "Phil": false, "Müller-Lüdenscheidt": false,
	} {
		if got := teacherMatches(names, q); got != want {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
	if !teacherMatches([]string{"Anna Müller-Lüdenscheidt"}, "Lüdenscheidt") {
		t.Error("a part of a double name does not match")
	}
}
