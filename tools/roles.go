// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"github.com/isg0/moodlemcp/moodle"
)

// The user's role is read per course, never per session: a student may
// tutor one course and study in the others. It comes from the user's own
// course profile (moodle.CourseRoleReq), sent in a batch the tool makes
// anyway, and is never asked for anybody else. The teacher tools leave
// out the courses where the user is a student before asking Moodle for
// what only tutors and teachers may read.

// roleEnums name the role values in the output schemas.
var roleEnums = map[string][]string{"role": {moodle.RoleStudent, moodle.RoleTutor, moodle.RoleTeacher, moodle.RoleUnknown}}

// roleReqs are the requests for the user's role in each course, in course
// order.
func (c *call) roleReqs(cs []moodle.Course) []moodle.Req {
	reqs := make([]moodle.Req, 0, len(cs))
	for _, co := range cs {
		reqs = append(reqs, moodle.CourseRoleReq(c.ws.Info.UserID, co.ID))
	}
	return reqs
}

// roles reads the answers of roleReqs (in course order) by course id. A
// course whose role could not be read (the site does not offer the
// function, Moodle refused it, as it does for a hidden course) is
// unknown: that says what it is and is never taken for student, so it is
// not reported as a failed read.
func (c *call) roles(cs []moodle.Course, res []moodle.Res) map[int64]string {
	out := make(map[int64]string, len(cs))
	for i, co := range cs {
		out[co.ID] = moodle.RoleUnknown
		if i < len(res) {
			if role, err := moodle.CourseRole(res[i], c.ws.Info.UserID); err == nil {
				out[co.ID] = role
			}
		}
	}
	return out
}

// skippedCourse is a course a teacher tool left out because the user
// studies there (detail full).
type skippedCourse struct {
	CourseID int64  `json:"courseId"`
	Course   string `json:"course"`
	Note     string `json:"note"`
}

// studentNote is why a teacher tool leaves a course out.
const studentNote = "the user is a student in this course; Moodle shows its submissions only to tutors and teachers"
