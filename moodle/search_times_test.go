// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// AssignmentTimes reads each assignment's timemodified by course module;
// an entry without one, a failed answer and a broken one give no time.
func TestAssignmentTimes(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"courses":[{"id":12,"assignments":[{"id":61,"cmid":504,"course":12,"timemodified":1765000000},
		{"id":62,"cmid":506,"course":12}]}],"warnings":[]}`)
	got := moodle.AssignmentTimes(moodle.Res{Function: moodle.FnAssignments, Raw: raw})
	if len(got) != 1 || got[504] != 1765000000 {
		t.Errorf("times %v", got)
	}
	if got := moodle.AssignmentTimes(moodle.Res{Raw: raw, Err: errors.New("failed")}); len(got) != 0 {
		t.Errorf("failed answer: %v", got)
	}
	if got := moodle.AssignmentTimes(moodle.Res{Raw: json.RawMessage(`[1]`)}); len(got) != 0 {
		t.Errorf("broken answer: %v", got)
	}
}
