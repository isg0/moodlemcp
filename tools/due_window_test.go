// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// seedTimeline gives the fake n timeline events of another activity, one
// per hour after the seed's last event; it returns the time of the last.
func seedTimeline(f *testmoodle.Fake, n int) int64 {
	var last int64
	f.Lock(func() {
		for i := range n {
			last = testmoodle.DueLater + 3600 + int64(i)*3600 + 17 // seconds: the stamp has minutes
			f.ActionEvents = append(f.ActionEvents, map[string]any{
				"id": 9000 + i, "name": "Lab slot", "modulename": "scheduler", "instance": 1, "eventtype": "due",
				"timestart": last, "course": map[string]any{"id": testmoodle.CourseAlgo}})
		}
	})
	return last
}

// When the timeline holds more events than one read takes, the answer says
// up to when it is complete and how to ask for the rest.
func TestFullTimelineSaysUntilWhenItIsComplete(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	last := seedTimeline(e.f, 120)
	// Two pages of 50 events: the seed's two and 98 of the 120, so the
	// timeline is complete before the 98th, 22 hours before the last.
	want := time.Unix(last-22*3600, 0).UTC().Format("2006-01-02T15:04Z")
	for _, name := range []string{tools.ToolDue, tools.ToolOverview} {
		v := e.ok(name, `{"days":30}`)
		if v["truncated"] != true || v["completeUntil"] != want {
			t.Errorf("%s: truncated %v, completeUntil %v, want %s", name, v["truncated"], v["completeUntil"], want)
		}
		if note, _ := v["note"].(string); !strings.Contains(note, "shorter days window") {
			t.Errorf("%s: note %q", name, note)
		}
		e.conforms(name, `{"days":30}`)
	}
	// A timeline under the cap says nothing of the kind, also when one
	// page is full and the second is not.
	e = newEnv(t)
	seedTimeline(e.f, 60)
	for _, name := range []string{tools.ToolDue, tools.ToolOverview} {
		v := e.ok(name, `{"days":30}`)
		if v["completeUntil"] != nil || v["note"] != nil {
			t.Errorf("%s: %v %v", name, v["completeUntil"], v["note"])
		}
	}
}

// The overview names how many assignments and quizzes its cap left out.
func TestOverviewPassesOmitted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for i := range 70 {
			id := int64(7000 + i)
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{
				"id": id, "cmid": id, "course": testmoodle.CourseAlgo, "name": "Extra sheet",
				"duedate": testmoodle.Now + 86400 + int64(i)*60, "grade": 1})
		}
	})
	due := e.ok(tools.ToolDue, `{"days":30}`)
	v := e.ok(tools.ToolOverview, `{"days":30}`)
	if due["omitted"] == nil || v["omitted"] != due["omitted"] || v["truncated"] != true {
		t.Errorf("overview omitted %v, due omitted %v", v["omitted"], due["omitted"])
	}
}
