// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// Moodle names a label after its text with the tags stripped, so the
// paragraphs run together ("Hinweise zur KlausurBeachten Sie"). The
// decoder puts the space back where the label's HTML has a block break,
// keeping Moodle's characters and its "..." for a shortened name.
func TestLabelNameKeepsParagraphsApart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, mod, html, moodleName, want string }{
		{"paragraphs", "label", "<p>Hinweise zur Klausur</p><p>Beachten Sie die Regeln.</p>",
			"Hinweise zur KlausurBeachten Sie die Regeln.", "Hinweise zur Klausur Beachten Sie die Regeln."},
		{"shortened", "label", "<h4>Exam</h4><ul><li>bring your ID</li><li>no notes</li></ul>",
			"Exambring your IDno no...", "Exam bring your ID no no..."},
		{"line break and entity", "label", "Q&amp;A<br>Friday", "Q&amp;AFriday", "Q&A Friday"},
		{"already spaced", "label", "<p>One</p> <p>Two</p>", "One Two", "One Two"},
		{"name from other text kept", "label", "<p>Something else</p>", "Custom name", "Custom name"},
		{"not a label", "page", "<p>A</p><p>B</p>", "AB", "AB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := json.Marshal(map[string]any{"id": 1, "name": tc.moodleName, "modname": tc.mod, "description": tc.html})
			if err != nil {
				t.Fatal(err)
			}
			var m moodle.Module
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			if m.Name != tc.want {
				t.Errorf("name %q, want %q", m.Name, tc.want)
			}
		})
	}
}
