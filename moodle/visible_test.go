// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// The course list (FnUsersCourses) declares visible (PARAM_INT, "1 means
// visible, 0 means not yet visible course", 4.5 and 5.3) beside hidden
// (the user hid the course from the dashboard). Invisible reads visible
// only; an unknown value reads invisible, the careful choice.
func TestCourseVisibleIsNotTheDashboardFlag(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]bool{
		`{"id":1,"visible":0,"hidden":false}`:   true,
		`{"id":1,"visible":"0"}`:                true,
		`{"id":1,"visible":1,"hidden":true}`:    false,
		`{"id":1,"hidden":true}`:                false, // an old answer without the field
		`{"id":1,"visible":"x","hidden":false}`: true,
	} {
		var c moodle.Course
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatal(err)
		}
		if c.Invisible() != want {
			t.Errorf("%s: Invisible = %v", raw, c.Invisible())
		}
	}
}

// The fake hides a course from students as Moodle does: its course list
// says visible 0, and the role read is refused unless the user holds a
// role that may see hidden courses (moodle/course:viewhiddencourses: the
// teacher roles). A course hidden only from the user's dashboard is read.
func TestFakeHidesInvisibleCourses(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Lock(func() {
		f.Courses = append(f.Courses,
			map[string]any{"id": 97, "shortname": "INV", "fullname": "Invisible", "visible": 0, "hidden": false},
			map[string]any{"id": 96, "shortname": "TINV", "fullname": "Invisible, taught", "visible": 0, "hidden": false},
			map[string]any{"id": 95, "shortname": "DASH", "fullname": "Off the dashboard", "visible": 1, "hidden": true})
		f.Roles[97] = []string{"student"}
		f.Roles[96] = []string{"editingteacher"}
		f.Roles[95] = []string{"student"}
	})
	ws := open(t, f)
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.UsersCoursesReq(testmoodle.UserID)})
	if err != nil {
		t.Fatal(err)
	}
	var cs []moodle.Course
	if err := moodle.Decode(res[0], &cs); err != nil {
		t.Fatal(err)
	}
	invisible := map[int64]bool{}
	for _, c := range cs {
		invisible[c.ID] = c.Invisible()
	}
	if !invisible[97] || !invisible[96] || invisible[95] || invisible[testmoodle.CourseAlgo] || !invisible[99] {
		t.Errorf("invisible: %v", invisible)
	}
	for _, c := range []struct {
		course int64
		role   string
	}{{97, ""}, {96, moodle.RoleTeacher}, {95, moodle.RoleStudent}} {
		r, err := ws.Run(t.Context(), []moodle.Req{moodle.CourseRoleReq(testmoodle.UserID, c.course)})
		if err != nil {
			t.Fatal(err)
		}
		role, err := moodle.CourseRole(r[0], testmoodle.UserID)
		switch {
		case c.role == "" && !moodle.Refused(err):
			t.Errorf("course %d: role read not refused: %s %v", c.course, role, err)
		case c.role != "" && (err != nil || role != c.role):
			t.Errorf("course %d: %s %v, want %s", c.course, role, err, c.role)
		}
	}
}
