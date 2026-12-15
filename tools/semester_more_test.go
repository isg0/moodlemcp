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

// A course that starts at midnight of October 1 in the user's zone
// (Berlin: September 30, 22:00 UTC) belongs to the winter semester only,
// and one that starts a minute before to the summer semester only: the
// semester windows share no instant.
func TestSemesterWindowsShareNoInstant(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	course := func(id int64, short string, start time.Time) map[string]any {
		return map[string]any{"id": id, "shortname": short, "fullname": short, "category": 5, "startdate": start.Unix(),
			"enddate": start.Unix() + 180*86400, "hidden": false}
	}
	e.f.Lock(func() {
		e.f.Zone.User = "Europe/Berlin"
		e.f.Courses = []map[string]any{
			course(301, "OCT1", time.Date(2026, time.October, 1, 0, 0, 0, 0, berlin)),
			course(302, "SEP30", time.Date(2026, time.September, 30, 23, 59, 0, 0, berlin)),
			course(303, "APR1", time.Date(2027, time.April, 1, 0, 0, 0, 0, berlin)),
			course(304, "MAR31", time.Date(2027, time.March, 31, 23, 59, 0, 0, berlin)),
		}
	})
	for sem, want := range map[string][]string{
		"SS26": {"SEP30"}, "WS26": {"MAR31", "OCT1"}, "SS27": {"APR1"},
	} {
		v := e.ok(tools.ToolOverview, `{"semester":"`+sem+`"}`)
		if got := shortNames(v, "courses"); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", sem, got, want)
		}
	}
}

// A whitespace-only semester names none: it is refused, not read as
// every term.
func TestBlankSemesterRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.fails(tools.ToolOverview, `{"semester":"   "}`, "semester: a label such as")
}

// The semester argument says that a winter semester is named by the year
// it starts in ("Winter 2027" is WiSe 2027/28).
func TestSemesterDescriptionNamesStartYear(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, tl := range e.reg.Tools() {
		props := obj(tl.InputSchema["properties"])
		if p := obj(props["semester"]); p != nil {
			if d, _ := p["description"].(string); !strings.Contains(d, "year is the one it starts in") {
				t.Errorf("%s: semester description %q", tl.Name, d)
			}
		}
	}
}

// With the teacher filter and more courses than one call reads, the
// teachers name only the courses the answer kept.
func TestTeachersOnlyOfKeptCourses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		var cs []map[string]any
		for i := range 65 {
			id := int64(400 + i)
			cs = append(cs, map[string]any{"id": id, "shortname": "C" + strconv.Itoa(i), "fullname": "Course " + strconv.Itoa(i),
				"category": 5, "startdate": int64(testmoodle.Now - (i+1)*86400), "enddate": int64(0), "hidden": false})
			e.f.Filter.Contacts[id] = []string{"Grace Hopper"}
		}
		e.f.Courses = cs
	})
	v := e.ok(tools.ToolOverview, `{"teacher":"Hopper"}`)
	term := obj(v["term"])
	kept := map[string]bool{}
	for _, c := range items(v, "courses") {
		kept[c["shortName"].(string)] = true
	}
	teachers := items(term, "teachers")
	if term["truncated"] != true || len(teachers) != len(kept) {
		t.Fatalf("truncated %v, %d teachers for %d courses", term["truncated"], len(teachers), len(kept))
	}
	for _, ct := range teachers {
		if !kept[ct["course"].(string)] {
			t.Errorf("teachers name a course the answer left out: %v", ct)
		}
	}
}
