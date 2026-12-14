// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// A hidden flag Moodle sends in an unknown form reads as hidden: an
// unknown value never turns a hidden grade or course into a visible one.
func TestUnknownHiddenReadsAsHidden(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]bool{
		`true`: true, `1`: true, `"1"`: true, `"true"`: true, `2`: true, `"yes"`: true, `{}`: true, `[1]`: true, `"x"`: true,
		`false`: false, `0`: false, `"0"`: false, `"false"`: false, `""`: false, `null`: false,
	} {
		var g moodle.GradeItem
		if err := json.Unmarshal([]byte(`{"itemname":"Sheet 1","gradeishidden":`+raw+`}`), &g); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		var c moodle.Course
		if err := json.Unmarshal([]byte(`{"id":5,"hidden":`+raw+`}`), &c); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if bool(g.GradeIsHidden) != want || bool(c.Hidden) != want {
			t.Errorf("%s: grade hidden %v, course hidden %v; want %v", raw, g.GradeIsHidden, c.Hidden, want)
		}
	}
}
