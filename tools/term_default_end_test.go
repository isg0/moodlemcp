// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Moodle gives a course the end date start + the site's course duration
// unless the teacher sets one (moodlecourse/courseduration, default
// YEARSECS: 365 days). Such a default end date says nothing about the
// term: a summer course with it is past in winter. A real end date keeps
// a course current until it ends (a year-long course); a course with a
// default or no end date is current for 210 days after its start.
func TestCurrentTermIgnoresTheDefaultEndDate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const day = 86400
	now := int64(testmoodle.Now) // 2026-12-11
	course := func(id int64, name string, start, end int64) map[string]any {
		return map[string]any{"id": id, "shortname": name, "fullname": name, "startdate": start, "enddate": end, "hidden": false}
	}
	summer := now - 254*day // 2026-04-01
	e.f.Lock(func() {
		e.f.Courses = []map[string]any{
			course(301, "SUMMER", summer, summer+365*day),         // the default end date: past
			course(302, "SUMMERDST", summer, summer+365*day+3600), // the default, an hour off (summer time): past
			course(303, "LONG", summer, summer+280*day),           // a real end date: current
			course(304, "NOEND", summer, 0),                       // no end date, started 254 days ago: past
			course(305, "WINTER", now-60*day, now-60*day+365*day), // the default end date, started lately: current
		}
	})
	var got []string
	for _, c := range items(e.ok(tools.ToolOverview, `{}`), "courses") {
		got = append(got, c["shortName"].(string))
	}
	slices.Sort(got)
	if want := []string{"LONG", "WINTER"}; !slices.Equal(got, want) {
		t.Errorf("current: %v, want %v", got, want)
	}
	var past []string
	for _, c := range items(e.ok(tools.ToolMyCourses, `{"term":"all"}`), "courses") {
		past = append(past, c["shortName"].(string))
	}
	if len(past) != 5 {
		t.Errorf("my courses: %v", past)
	}
}
