// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// A role of the site's own making may grade (a student assistant with a
// custom tutor role who is also enrolled as a student): the role is
// student only when every role is student; a custom role beside it makes
// it unknown, and a standard teaching role still wins.
func TestRoleOfWithCustomRoles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		names []string
		want  string
	}{
		{[]string{"custom tutor role", "student"}, moodle.RoleUnknown},
		{[]string{"student", "studentassistant"}, moodle.RoleUnknown},
		{[]string{"student", "student"}, moodle.RoleStudent},
		{[]string{"student", ""}, moodle.RoleUnknown},
		{[]string{"grader", "teacher"}, moodle.RoleTutor},
		{[]string{"grader", "student", "editingteacher"}, moodle.RoleTeacher},
		{[]string{"grader"}, moodle.RoleUnknown},
	} {
		if got := moodle.RoleOf(c.names); got != c.want {
			t.Errorf("%q: %s, want %s", c.names, got, c.want)
		}
	}
}
