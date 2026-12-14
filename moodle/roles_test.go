// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

func TestRoleOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		names []string
		want  string
	}{
		{nil, moodle.RoleUnknown},
		{[]string{"guest"}, moodle.RoleUnknown},
		{[]string{"student"}, moodle.RoleStudent},
		{[]string{"teacher"}, moodle.RoleTutor},
		{[]string{"editingteacher"}, moodle.RoleTeacher},
		{[]string{"manager"}, moodle.RoleTeacher},
		{[]string{"coursecreator"}, moodle.RoleTeacher},
		// Several roles: the highest.
		{[]string{"student", "teacher"}, moodle.RoleTutor},
		{[]string{"teacher", "student", "editingteacher"}, moodle.RoleTeacher},
		{[]string{"own-tutor-role", "student"}, moodle.RoleStudent},
		{[]string{" Student "}, moodle.RoleStudent},
	} {
		if got := moodle.RoleOf(c.names); got != c.want {
			t.Errorf("%v: %s, want %s", c.names, got, c.want)
		}
	}
}

// The role comes from the user's own course profile, one course per
// request, all in one batch.
func TestCourseRoleOfTheUser(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.SeedTeacher()
	f.Lock(func() { f.Courses = append(f.Courses, map[string]any{"id": 15, "shortname": "NOROLE"}) })
	ws := open(t, f)
	courses := []int64{testmoodle.CourseAlgo, testmoodle.CourseTeach, 15, 77}
	var reqs []moodle.Req
	for _, id := range courses {
		reqs = append(reqs, moodle.CourseRoleReq(testmoodle.UserID, id))
	}
	res, err := ws.Run(t.Context(), reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{moodle.RoleStudent, moodle.RoleTutor, moodle.RoleUnknown} {
		got, err := moodle.CourseRole(res[i], testmoodle.UserID)
		if err != nil || got != want {
			t.Errorf("course %d: %s %v, want %s", courses[i], got, err, want)
		}
	}
	// 77: not enrolled, Moodle refuses the course.
	if got, err := moodle.CourseRole(res[3], testmoodle.UserID); err == nil || got != moodle.RoleUnknown {
		t.Errorf("course 77: %s %v", got, err)
	}
	// A profile of nobody (Moodle leaves out a user it does not show).
	if got, err := moodle.CourseRole(moodle.Res{Raw: []byte(`[]`)}, testmoodle.UserID); err != nil || got != moodle.RoleUnknown {
		t.Errorf("empty: %s %v", got, err)
	}
	// Another user's id is refused, as Moodle refuses a missing capability.
	res, err = ws.Run(t.Context(), []moodle.Req{moodle.CourseRoleReq(7, testmoodle.CourseAlgo)})
	if err != nil {
		t.Fatal(err)
	}
	if role, err := moodle.CourseRole(res[0], testmoodle.UserID); err == nil || role != moodle.RoleUnknown {
		t.Errorf("another user: %s %v", role, err)
	}
}

// The generic call never reaches profiles and roles, the user's own
// included: the area is denied with a reason.
func TestCourseProfilesStayOutOfTheGenericCall(t *testing.T) {
	t.Parallel()
	if moodle.IsReadOnly(moodle.FnCourseProfiles) || moodle.Classify(moodle.FnCourseProfiles) != moodle.AccessDenied {
		t.Fatal("core_user_get_course_user_profiles is open to the generic call")
	}
	// The reason names both tools that show the user's own role.
	if r := moodle.DeniedReason(moodle.FnCourseProfiles); !strings.Contains(r, "moodle_overview") || !strings.Contains(r, "moodle_my_courses") {
		t.Errorf("reason %q", r)
	}
}
