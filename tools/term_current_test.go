// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A course with an end date is current from its start to its end, however
// long that is (a year-long course); the 210-day rule is only for courses
// without an end date.
func TestCurrentTermUsesTheEndDate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const day = 86400
	now := int64(testmoodle.Now)
	course := func(id int64, name string, start, end int64) map[string]any {
		return map[string]any{"id": id, "shortname": name, "fullname": name, "startdate": start, "enddate": end, "hidden": false}
	}
	e.f.Lock(func() {
		e.f.Courses = []map[string]any{
			course(201, "YEAR", now-300*day, now+30*day), // year-long, still running
			course(202, "OPEN", now-300*day, 0),          // no end, started long ago
			course(203, "FRESH", now-10*day, 0),          // no end, started lately
			course(204, "ENDED", now-100*day, now-day),   // ended yesterday
			course(205, "SOON", now+10*day, now+100*day), // not started
			course(206, "TODAY", now-200*day, now+3600),  // ends later today
		}
	})
	v := e.ok(tools.ToolOverview, `{}`)
	var got []string
	for _, c := range items(v, "courses") {
		got = append(got, c["shortName"].(string))
	}
	slices.Sort(got)
	if want := []string{"FRESH", "TODAY", "YEAR"}; !slices.Equal(got, want) {
		t.Errorf("current: %v, want %v", got, want)
	}
}
