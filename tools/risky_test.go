// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Requests Moodle will likely refuse go last in their batch (a refusal
// ends a batch there): the role of a hidden course, the grades of a
// course that does not show them. The batch then reads everything else
// before the first refusal and the rest needs no single calls.
func TestLikelyRefusedRequestsGoLast(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, tool, args string
		change           func(f *testmoodle.Fake)
		requests         int
	}{
		{"hidden course role", tools.ToolMyCourses, `{"includeHidden":true}`, func(f *testmoodle.Fake) {
			// A hidden course that started recently sits between the others.
			f.Courses = append(f.Courses, map[string]any{"id": 98, "shortname": "HID", "fullname": "Hidden new course",
				"startdate": testmoodle.Now - 5*86400, "hidden": true})
			f.Roles[98] = []string{"student"}
		}, 4},
		{"hidden grades", tools.ToolGradeSum, `{"term":"all"}`, func(f *testmoodle.Fake) {
			for _, co := range f.Courses {
				if co["id"] == testmoodle.CourseAlgo {
					co["showgrades"] = false
				}
			}
			f.NoGrades = map[int64]bool{testmoodle.CourseAlgo: true}
		}, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.f.SeedTeacher()
			e.f.Lock(func() { c.change(e.f) })
			e.ok(c.tool, c.args)
			// The site info, the course list, one batch and (for the
			// second hidden course) one single call.
			e.f.Lock(func() {
				if e.f.Requests != c.requests {
					t.Errorf("%d requests, want %d: batches %v", e.f.Requests, c.requests, e.f.BatchOrders)
				}
			})
		})
	}
}
