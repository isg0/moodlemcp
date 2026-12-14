// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"strings"
)

// FnCourseProfiles reads user profiles in a course context, with the
// user's roles there. The tools ask it only for the token's own user
// (CourseRoleReq), one course per request: Moodle keys the courses of one
// call by user id, so one call cannot hold the same user twice. The
// generic call never reaches it (the core_user_ area is denied there), so
// nobody reads other people's roles through this server.
const FnCourseProfiles = "core_user_get_course_user_profiles"

// Roles of the user in a course, from the role short names of Moodle's
// standard roles.
const (
	// RoleStudent: the student role only (every role the user holds in
	// the course is student).
	RoleStudent = "student"
	// RoleTutor: a non-editing teacher (short name "teacher").
	RoleTutor = "tutor"
	// RoleTeacher: an editing teacher, a manager or a course creator.
	RoleTeacher = "teacher"
	// RoleUnknown: no role, only roles of the site's own making, student
	// beside a role of the site's own making, or the role could not be
	// read. Roles above the course (category, site) are not seen.
	RoleUnknown = "unknown"
)

// CourseRoleReq reads the user's own profile in a course, for the role.
// userID must be the token's user (WS.Info.UserID): the tools never ask
// for anybody else.
func CourseRoleReq(userID, courseID int64) Req {
	return Req{Function: FnCourseProfiles, Params: url.Values{
		"userlist[0][userid]": {itoa(userID)}, "userlist[0][courseid]": {itoa(courseID)},
	}}
}

// profileRoles is the part of a course profile the tools read: the id (to
// check the answer is the user's) and the role short names. Nothing else
// of the profile is decoded.
type profileRoles struct {
	ID    int64 `json:"id"`
	Roles []struct {
		ShortName string `json:"shortname"`
	} `json:"roles"`
}

// CourseRole decodes the answer of CourseRoleReq for userID into one of
// the Role constants. An answer without the user (Moodle leaves out a
// user it does not show) is RoleUnknown.
func CourseRole(r Res, userID int64) (string, error) {
	var ps []profileRoles
	if err := Decode(r, &ps); err != nil {
		return RoleUnknown, err
	}
	var names []string
	for _, p := range ps {
		if p.ID != userID {
			continue
		}
		for _, ro := range p.Roles {
			names = append(names, ro.ShortName)
		}
	}
	return RoleOf(names), nil
}

// roleRank orders the standard role short names: several roles in a
// course give the highest.
var roleRank = map[string]int{
	"student":        1,
	"teacher":        2, // Moodle's non-editing teacher
	"editingteacher": 3,
	"coursecreator":  3,
	"manager":        3,
}

// RoleOf maps role short names to a Role constant: student, tutor (the
// non-editing teacher), teacher (editing teacher, manager, course
// creator). Several roles give the highest standard teaching role. The
// role is student only when every role is student: a role of the site's
// own making may grade (a student assistant with a custom tutor role), so
// beside student it gives RoleUnknown, as do no roles or only custom ones.
//
// The roles are those of the course profile: roles held above the course
// (in its category or for the whole site, a site manager's) are not in
// it, so such a user reads RoleUnknown, not teacher.
func RoleOf(shortNames []string) string {
	best, custom := 0, false
	for _, n := range shortNames {
		rank := roleRank[strings.ToLower(strings.TrimSpace(n))]
		custom = custom || rank == 0
		best = max(best, rank)
	}
	switch {
	case best == 1 && !custom:
		return RoleStudent
	case best == 2:
		return RoleTutor
	case best == 3:
		return RoleTeacher
	}
	return RoleUnknown
}
