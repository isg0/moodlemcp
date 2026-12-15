// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A delegated section (a subsection) of a weekly course is no week: its
// number counts after the weeks, so it gets dates from its name only.
func TestDelegatedSectionGetsNoWeekDates(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	start := time.Date(2026, time.November, 30, 0, 0, 0, 0, berlin)
	e.f.Lock(func() {
		e.f.Courses[0]["format"], e.f.Courses[0]["startdate"] = "weeks", start.Unix()
		e.f.Zone.User = "Europe/Berlin"
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo],
			map[string]any{"id": 90, "name": "Extra material", "section": 30, "summary": "", "modules": []map[string]any{},
				"component": "mod_subsection", "itemid": 5},
			map[string]any{"id": 91, "name": "Lab on 14.12.2026", "section": 31, "summary": "", "modules": []map[string]any{},
				"component": "mod_subsection", "itemid": 6})
	})
	v := e.ok(tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`)
	if s := section(t, v, 30); s["starts"] != nil || s["datesFrom"] != nil {
		t.Errorf("subsection without a date has week dates: %v", s)
	}
	if s := section(t, v, 31); s["starts"] != "2026-12-14T00:00+01:00" || s["datesFrom"] != "name" {
		t.Errorf("subsection with a date: %v", s)
	}
}
