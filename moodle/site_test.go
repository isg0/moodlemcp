// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// The address of any common Moodle page gives the base address, also
// when one page path ends in another (/my/index.php ends in /index.php).
func TestParseSiteStripsNestedPages(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"https://m.example.org/my/index.php":                 "https://m.example.org",
		"https://m.example.org/lms/my/index.php":             "https://m.example.org/lms",
		"https://m.example.org/lms/my/":                      "https://m.example.org/lms",
		"https://m.example.org/lms/my/courses.php":           "https://m.example.org/lms",
		"https://m.example.org/lms/course/index.php":         "https://m.example.org/lms",
		"https://m.example.org/lms/course/view.php?id=5#s-2": "https://m.example.org/lms",
		"https://m.example.org/lms/user/profile.php?id=42":   "https://m.example.org/lms",
		"https://m.example.org/lms/calendar/view.php":        "https://m.example.org/lms",
		"https://m.example.org/lms/index.php/":               "https://m.example.org/lms",
		"https://m.example.org/lms/login/index.php?x=1":      "https://m.example.org/lms",
	} {
		u, err := moodle.ParseSite(raw, false)
		if err != nil || u.String() != want {
			t.Errorf("ParseSite(%q) = %v, %v; want %s", raw, u, err, want)
		}
	}
	// A base path that only looks like a page stays (no page of Moodle's).
	if u, err := moodle.ParseSite("https://m.example.org/mycampus", false); err != nil || u.Path != "/mycampus" {
		t.Errorf("mycampus: %v %v", u, err)
	}
}
