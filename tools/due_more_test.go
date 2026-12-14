// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A timeline whose two pages end before now says so and points to
// overdueDays and courseId; the second page rides in the second batch.
func TestTimelineCutBeforeNow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for i := range 110 {
			e.f.ActionEvents = append(e.f.ActionEvents, map[string]any{"id": 9500 + i, "name": "Old lab", "modulename": "scheduler",
				"instance": 1, "eventtype": "due", "timestart": testmoodle.Now - 13*86400 + int64(i)*600,
				"course": map[string]any{"id": testmoodle.CourseAlgo}})
		}
	})
	v := e.use(tools.ToolDue, `{}`, 4) // no request more than with one page
	note, _ := v["note"].(string)
	if v["truncated"] != true || v["completeUntil"] == nil || !strings.Contains(note, "overdueDays") || !strings.Contains(note, "courseId") {
		t.Errorf("truncated %v, completeUntil %v, note %q", v["truncated"], v["completeUntil"], note)
	}
	// The 100th event read (two pages) ends the complete part.
	if want := time.Unix(testmoodle.Now-13*86400+99*600, 0).UTC().Format("2006-01-02T15:04Z"); v["completeUntil"] != want {
		t.Errorf("completeUntil %v, want %s", v["completeUntil"], want)
	}
}

// An assignment due before the window whose cut-off has not passed is
// read too: an extension into the window lists it; without one it stays
// out.
func TestLateAssignmentWithExtension(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for _, id := range []int64{66, 67} {
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{
				"id": id, "cmid": 500 + id, "course": testmoodle.CourseAlgo, "name": "Old sheet " + strconv.FormatInt(id-60, 10),
				"duedate": testmoodle.Now - 30*86400, "grade": 10})
		}
		e.f.Status[66] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"},
			"cansubmit": true, "canedit": true, "extensionduedate": testmoodle.Now + 2*86400}, "warnings": []any{}}
		e.f.Status[67] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"},
			"cansubmit": true, "canedit": true}, "warnings": []any{}}
	})
	v := e.ok(tools.ToolDue, `{"detail":"full"}`)
	var got []string
	for _, it := range items(v, "items") {
		if strings.HasPrefix(it["name"].(string), "Old sheet") {
			got = append(got, it["name"].(string))
			if it["extension"] == nil || it["needsAction"] != true || it["overdue"] != nil {
				t.Errorf("extended sheet: %v", it)
			}
		}
	}
	if strings.Join(got, ",") != "Old sheet 6" {
		t.Errorf("late sheets listed: %v", got)
	}
}
