// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// An action event names its activity only in its url (Moodle's event
// exporter links /mod/<module>/view.php?id=<cmid>): CMID reads the course
// module id from there, and 0 from any other link.
func TestActionEventCMID(t *testing.T) {
	t.Parallel()
	cases := []struct {
		url  string
		want int64
	}{
		{"https://moodle.invalid/mod/assign/view.php?id=504", 504},
		{"https://moodle.invalid/lms/mod/quiz/view.php?id=7&forceview=1", 7},
		{"/mod/workshop/view.php?id=9", 9},
		{"https://moodle.invalid/calendar/view.php?view=day&time=1700000000", 0},
		{"https://moodle.invalid/mod/assign/index.php?id=12", 0},
		{"https://moodle.invalid/mod/assign/view.php?id=abc", 0},
		{"https://moodle.invalid/mod/assign/view.php?id=-3", 0},
		{"https://moodle.invalid/mod/assign/view.php", 0},
		{"https://moodle.invalid/course/view.php?id=12", 0},
		{"%zz", 0},
		{"", 0},
	}
	for _, c := range cases {
		if got := (moodle.ActionEvent{URL: c.url}).CMID(); got != c.want {
			t.Errorf("%q: cmid %d, want %d", c.url, got, c.want)
		}
	}
}
