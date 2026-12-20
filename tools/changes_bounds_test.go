// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// changedSheets gives the ALGO course n assignments (instances 1000 on)
// whose submission area changed at at, each with an empty record that
// Moodle created itself.
func changedSheets(e *env, n int, at int64) {
	e.f.Lock(func() {
		var ups, mods []map[string]any
		for i := range n {
			cm, inst := int64(4000+i), int64(1000+i)
			ups = append(ups, map[string]any{"contextlevel": "module", "id": cm,
				"updates": []map[string]any{{"name": "submissions", "timeupdated": at, "itemids": []int64{inst}}}})
			mods = append(mods, map[string]any{"id": cm, "name": "Sheet " + strconv.Itoa(i), "instance": inst, "modname": "assign"})
			e.f.Status[inst] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new", "timemodified": at},
				"gradingstatus": "graded"}, "warnings": []any{}}
		}
		e.f.Updates[testmoodle.CourseAlgo] = ups
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo],
			map[string]any{"id": 9, "name": "Sheets", "section": 9, "modules": mods})
	})
}

// A submission the user changed exactly at since is news: the window
// holds its first second.
func TestWhatsNewSubmissionChangedAtSince(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	since := int64(testmoodle.Now - 7200)
	changedSheets(e, 1, since+60)
	e.f.Lock(func() {
		e.f.Status[1000] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "submitted", "timemodified": since},
			"gradingstatus": "notgraded"}, "warnings": []any{}}
	})
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12,"since":"`+time.Unix(since, 0).UTC().Format(time.RFC3339)+`"}`)
	for _, a := range items(v, "activities") {
		if a["name"] == "Sheet 0" {
			if ch := list(a["changes"]); !slices.Equal(ch, []any{"your submission"}) {
				t.Errorf("changes %v", ch)
			}
			return
		}
	}
	t.Errorf("sheet missing: %v", v["activities"])
}

// At most sixty submission statuses are read in one call: of sixty-one
// changed sheets the sixty read are dropped as Moodle's own records, and
// the one left over stays a submission record.
func TestWhatsNewReadsAtMostSixtyStatuses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	changedSheets(e, 61, testmoodle.Now-3600)
	before := e.f.Count(moodle.FnSubmissionStatus)
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12}`)
	if n := e.f.Count(moodle.FnSubmissionStatus) - before; n != 60 {
		t.Errorf("%d statuses read, want 60", n)
	}
	var left [][]any
	for _, a := range items(v, "activities") {
		left = append(left, list(a["changes"]))
	}
	if len(left) != 1 || !slices.Equal(left[0], []any{"submission record"}) {
		t.Errorf("left over: %v", left)
	}
}
