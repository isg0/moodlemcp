// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// section returns the section of a contents answer by its number.
func section(t *testing.T, v map[string]any, n int) map[string]any {
	t.Helper()
	for _, s := range items(v, "sections") {
		if s["number"] == float64(n) {
			return s
		}
	}
	t.Fatalf("no section %d in %v", n, v["sections"])
	return nil
}

// In a course of the weekly format, section n is the n-th week from the
// course start (format_weeks get_section_dates); the section of today is
// current, the one the teacher highlighted is highlighted.
func TestSectionDatesWeeklyFormat(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	start := time.Date(2026, time.November, 30, 0, 0, 0, 0, berlin) // Now (2026-12-11) is in week 2
	e.f.Lock(func() {
		e.f.Courses[0]["format"], e.f.Courses[0]["startdate"], e.f.Courses[0]["marker"] = "weeks", start.Unix(), 1
		e.f.Zone.User = "Europe/Berlin"
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo],
			map[string]any{"id": 9, "name": "7 December - 13 December", "section": 2, "summary": "", "modules": []map[string]any{}})
	})
	v := e.ok(tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`)
	if s := section(t, v, 0); s["starts"] != nil || s["current"] != nil {
		t.Errorf("section 0 has dates: %v", s)
	}
	s1 := section(t, v, 1)
	if s1["starts"] != "2026-11-30T00:00+01:00" || s1["ends"] != "2026-12-06T23:59+01:00" || s1["datesFrom"] != "weeks format" ||
		s1["highlighted"] != true || s1["current"] != nil {
		t.Errorf("week 1: %v", s1)
	}
	s2 := section(t, v, 2)
	if s2["starts"] != "2026-12-07T00:00+01:00" || s2["current"] != true || s2["highlighted"] != nil {
		t.Errorf("week 2: %v", s2)
	}
	// Concise: no dates, no course details read.
	e.f.Lock(func() { e.f.Calls = map[string]int{} })
	v = e.ok(tools.ToolCourseContents, `{"courseId":12}`)
	if section(t, v, 1)["starts"] != nil || e.f.Count(moodle.FnCoursesByField) != 0 {
		t.Error("concise has dates")
	}
}

// In other formats a date in the section's name gives its day or range;
// a name without a date gives none.
func TestSectionDatesFromNames(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Zone.User = "Europe/Berlin"
		e.f.Contents[testmoodle.CourseAlgo] = []map[string]any{
			{"id": 1, "name": "General", "section": 0, "summary": "", "modules": []map[string]any{}},
			{"id": 2, "name": "Vorlesung 5 (11.12.2026)", "section": 1, "summary": "", "modules": []map[string]any{}},
			{"id": 3, "name": "Woche 6: 14.12. - 18.12.", "section": 2, "summary": "", "modules": []map[string]any{}},
			{"id": 4, "name": "Lecture on January 8", "section": 3, "summary": "", "modules": []map[string]any{}},
			{"id": 5, "name": "1.2. Sortieren", "section": 4, "summary": "", "modules": []map[string]any{}},
			{"id": 6, "name": "Exam 2027-02-03", "section": 5, "summary": "", "modules": []map[string]any{}},
			{"id": 7, "name": "28. Dezember bis 2. Januar", "section": 6, "summary": "", "modules": []map[string]any{}},
		}
	})
	v := e.ok(tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`)
	for n, want := range map[int][2]string{
		1: {"2026-12-11T00:00+01:00", "2026-12-11T23:59+01:00"},
		2: {"2026-12-14T00:00+01:00", "2026-12-18T23:59+01:00"},
		3: {"2027-01-08T00:00+01:00", "2027-01-08T23:59+01:00"},
		5: {"2027-02-03T00:00+01:00", "2027-02-03T23:59+01:00"},
		6: {"2026-12-28T00:00+01:00", "2027-01-02T23:59+01:00"},
	} {
		s := section(t, v, n)
		if s["starts"] != want[0] || s["ends"] != want[1] || s["datesFrom"] != "name" {
			t.Errorf("section %d: %v %v %v, want %v", n, s["starts"], s["ends"], s["datesFrom"], want)
		}
	}
	if s := section(t, v, 1); s["current"] != true {
		t.Errorf("today's lecture is not current: %v", s)
	}
	for _, n := range []int{0, 4} {
		if s := section(t, v, n); s["starts"] != nil {
			t.Errorf("section %d has dates: %v", n, s)
		}
	}
}
