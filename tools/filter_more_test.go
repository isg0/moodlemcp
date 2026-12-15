// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A user in New York, west of a Berlin site: a course that starts at
// midnight of October 1 in Berlin (6 p.m. September 30 in New York) is in
// the winter semester, one that starts at midnight of April 1 in the
// summer semester, and one that starts on September 30 in the summer
// semester before.
func TestSemesterDatesUserWestOfSite(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	course := func(id int64, short string, start time.Time) map[string]any {
		return map[string]any{"id": id, "shortname": short, "fullname": short, "category": 5, "startdate": start.Unix(),
			"enddate": start.Unix() + 180*86400, "hidden": false}
	}
	e.f.Lock(func() {
		e.f.Zone.User = "America/New_York"
		e.f.Courses = []map[string]any{
			course(311, "OCT1", time.Date(2026, time.October, 1, 0, 0, 0, 0, berlin)),
			course(312, "SEP30", time.Date(2026, time.September, 30, 0, 0, 0, 0, berlin)),
			course(313, "APR1", time.Date(2027, time.April, 1, 0, 0, 0, 0, berlin)),
			course(314, "MAR31", time.Date(2027, time.March, 31, 0, 0, 0, 0, berlin)),
		}
	})
	for sem, want := range map[string][]string{
		"SS26": {"SEP30"}, "WS26": {"MAR31", "OCT1"}, "SS27": {"APR1"},
	} {
		v := e.ok(tools.ToolOverview, `{"semester":"`+sem+`"}`)
		if got := shortNames(v, "courses"); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", sem, got, want)
		}
		if n := str(obj(v["term"])["note"]); strings.Contains(n, "user's time zone") {
			t.Errorf("%s: note names the user's zone: %q", sem, n)
		}
	}
}

// The forum list takes no since: an answer that lists the forums says
// that since was not applied.
func TestForumListSinceNoted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolForums, `{"courseId":`+strconv.Itoa(testmoodle.CourseAlgo)+`,"since":"2026-12-01"}`)
	if len(list(v["forums"])) == 0 || !strings.Contains(str(v["note"]), "since filters a forum's discussions") {
		t.Errorf("forum list with since: note %q", v["note"])
	}
	if v := e.ok(tools.ToolForums, `{"courseId":`+strconv.Itoa(testmoodle.CourseAlgo)+`}`); v["note"] != nil {
		t.Errorf("forum list without since: note %q", v["note"])
	}
}

// A capped answer with a semester does not point at term or termFrom and
// termTo, which the semester excludes.
func TestCapNoteWithSemester(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		var cs []map[string]any
		for i := range 65 {
			cs = append(cs, map[string]any{"id": int64(500 + i), "shortname": "WS26-C" + strconv.Itoa(i), "fullname": "Course " + strconv.Itoa(i),
				"category": 5, "startdate": int64(testmoodle.Now - (i+1)*86400), "enddate": int64(0), "hidden": false})
		}
		e.f.Courses = cs
	})
	term := obj(e.ok(tools.ToolOverview, `{"semester":"WS26"}`)["term"])
	note := str(term["note"])
	if term["truncated"] != true || !strings.Contains(note, "started last") {
		t.Fatalf("not capped: %v", term)
	}
	if strings.Contains(note, "termFrom") || strings.Contains(note, "a term") || !strings.Contains(note, "teacher") {
		t.Errorf("cap note with a semester: %q", note)
	}
}
