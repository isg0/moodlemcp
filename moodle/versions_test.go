// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

func TestSupport(t *testing.T) {
	t.Parallel()
	for release, want := range map[string]string{
		"4.5.17 (Build: 20261207)":   "supported (LTS 4.5)",
		"4.5.2+ (Build: 20250221)":   "supported (LTS 4.5)",
		"4.5":                        "supported (LTS 4.5)",
		"5.3.2 (Build: 20261207)":    "supported (newest 5.x)",
		"5.3.2+ (Build: 20261208)":   "supported (newest 5.x)",
		"5.4dev (Build: 20261210)":   moodle.SupportDevelopment,
		"5.4dev+ (Build: 20261211)":  moodle.SupportDevelopment,
		"5.3beta (Build: 20260920)":  moodle.SupportDevelopment,
		"5.3rc2 (Build: 20260930)":   moodle.SupportDevelopment,
		"4.5.0alpha":                 moodle.SupportDevelopment,
		"4.4.9 (Build: 20250609)":    moodle.SupportNotTested,
		"5.2.3 (Build: 20261012)":    moodle.SupportNotTested,
		"5.4.0 (Build: 20270413)":    moodle.SupportNotTested,
		"45.1":                       moodle.SupportNotTested,
		"":                           moodle.SupportNotTested,
		"Moodle 4.5":                 moodle.SupportNotTested,
		" 4.5.17 (Build: 20261207) ": "supported (LTS 4.5)",
	} {
		if got := moodle.Support(release); got != want {
			t.Errorf("Support(%q) = %q, want %q", release, got, want)
		}
	}
	if got := moodle.SupportText("4.5.17 (Build: 20261207)"); got != "Moodle 4.5.17: supported (LTS 4.5)" {
		t.Errorf("SupportText = %q", got)
	}
	if got := moodle.SupportText("5.4dev (Build: 20261210)"); got != "Moodle 5.4dev: not supported (development version)" {
		t.Errorf("SupportText dev = %q", got)
	}
	if got := moodle.SupportText(""); got != "Moodle (release unknown): not tested" {
		t.Errorf("SupportText empty = %q", got)
	}
	if got := moodle.SupportText(strings.Repeat("9", 100)); len(got) > 80 {
		t.Errorf("SupportText of a long release is %d bytes", len(got))
	}
}

// TestSupportedLinesMatchTheDocAndTheFake: docs/moodle-versions.md's
// table of tested lines, the code's supported lines and the fake Moodle's
// lines name the same lines and releases.
func TestSupportedLinesMatchTheDocAndTheFake(t *testing.T) {
	t.Parallel()
	doc, err := os.ReadFile("../docs/moodle-versions.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(doc), "\n## Tested lines\n")
	if !ok {
		t.Fatal(`docs/moodle-versions.md has no "## Tested lines" section`)
	}
	table, _, _ = strings.Cut(table, "\n## ")
	var rows []string
	for line := range strings.SplitSeq(table, "\n") {
		cells := strings.Split(strings.Trim(line, "| "), " | ")
		if len(cells) == 4 && cells[0] != "Line" && !strings.HasPrefix(cells[0], "---") {
			rows = append(rows, strings.Join(cells, " | "))
		}
	}
	var want []string
	for _, l := range moodle.SupportedLines() {
		want = append(want, l.Name+" | "+l.Kind+" | "+l.Tested+" | `v"+l.Tested+"`")
	}
	if !slices.Equal(rows, want) {
		t.Errorf("tested lines in docs/moodle-versions.md:\n%s\nin the code:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	fake := testmoodle.Lines()
	if len(fake) != len(moodle.SupportedLines()) {
		t.Fatalf("the fake models %d lines, the code supports %d", len(fake), len(moodle.SupportedLines()))
	}
	for i, l := range moodle.SupportedLines() {
		if fake[i].Name != l.Name || !strings.HasPrefix(fake[i].Release, l.Tested+" ") || moodle.Support(fake[i].Release) != "supported ("+l.Kind+")" {
			t.Errorf("fake line %v does not model %v", fake[i], l)
		}
	}
}
