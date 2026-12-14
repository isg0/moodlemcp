// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// rolesBy maps the courses of an answer (key: the course list) to their
// role.
func rolesBy(v map[string]any, key string) map[string]any {
	out := map[string]any{}
	for _, c := range items(v, key) {
		out[c["shortName"].(string)] = c["role"]
	}
	return out
}

// A mixed user studies in ALGO and DB and tutors in PROG: every tool sees
// the role per course, and the teacher tools spend nothing on the
// courses where the user studies.
func TestMixedUserRolePerCourse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	// Moodle would list DB's assignment as gradable too: only the role
	// keeps the queue from asking about it.
	e.f.Lock(func() { e.f.Gradable[testmoodle.CourseDB] = true })

	// The roles ride in batches the tools send anyway.
	v := e.use(tools.ToolOverview, `{}`, 4)
	if got := rolesBy(v, "courses"); got["ALGO"] != "student" || got["DB"] != "student" || got["PROG"] != "tutor" {
		t.Errorf("overview roles: %v", got)
	}
	v = e.use(tools.ToolMyCourses, `{}`, 3)
	if got := rolesBy(v, "courses"); got["ALGO"] != "student" || got["PROG"] != "tutor" || len(got) != 3 {
		t.Errorf("my courses roles: %v", got)
	}
	if p := e.f.Params[moodle.FnCourseProfiles]; p.Get("userlist[0][userid]") != "42" {
		t.Errorf("profile asked for another user: %v", p)
	}

	// The grading queue covers only the tutor course.
	before := e.f.Count(moodle.FnSubmissionStatus)
	v = e.use(tools.ToolGradingQ, `{}`, 4)
	if v["teaching"] != true || v["skipped"] != float64(2) || v["skippedCourses"] != nil {
		t.Fatalf("queue: %v", v)
	}
	for _, c := range items(v, "courses") {
		if c["courseId"] != float64(testmoodle.CourseTeach) {
			t.Errorf("queue lists a course the user studies in: %v", c)
		}
	}
	if n := (e.f.Count(moodle.FnSubmissionStatus) - before) / 2; n != 3 { // use calls twice
		t.Errorf("%d status reads, want the tutor course's 3", n)
	}
	v = e.ok(tools.ToolGradingQ, `{"detail":"full"}`)
	if sk := items(v, "skippedCourses"); len(sk) != 2 || sk[0]["note"] == "" {
		t.Errorf("full skipped courses: %v", v["skippedCourses"])
	}
	// Only a student course asked about: a note, no status read.
	before = e.f.Count(moodle.FnSubmissionStatus)
	v = e.use(tools.ToolGradingQ, `{"courseId":12}`, 3)
	if v["teaching"] != false || v["skipped"] != float64(1) || v["note"] == nil || e.f.Count(moodle.FnSubmissionStatus) != before {
		t.Errorf("student course: %v", v)
	}

	// What is due: teaching items only in the tutor course.
	v = e.ok(tools.ToolDue, `{"days":30}`)
	teaching := 0
	for _, it := range items(v, "items") {
		if it["status"] == "teaching" {
			teaching++
			if it["courseId"] != float64(testmoodle.CourseTeach) {
				t.Errorf("teaching item outside the tutor course: %v", it)
			}
		} else if it["courseId"] == float64(testmoodle.CourseTeach) {
			t.Errorf("tutor course item not teaching: %v", it)
		}
	}
	if teaching == 0 {
		t.Error("no teaching items")
	}
}

// Without the profile function the overview falls back to Moodle's
// grading summary and says unknown elsewhere; the teacher tools skip
// nothing and Moodle decides.
func TestRoleFallback(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Offer(moodle.FnCourseProfiles, false)
	v := e.use(tools.ToolOverview, `{}`, 4)
	if got := rolesBy(v, "courses"); got["ALGO"] != "unknown" || got["PROG"] != "tutor" {
		t.Errorf("fallback roles: %v", got)
	}
	if v["incomplete"] != nil {
		t.Errorf("a site without the function is not a failed read: %v", v["errors"])
	}
	if v := e.use(tools.ToolGradingQ, `{}`, 4); v["skipped"] != nil || v["teaching"] != true {
		t.Errorf("queue without roles: %v", v)
	}
	// Role names of the site's own making are unknown, not student.
	e.f.Offer(moodle.FnCourseProfiles, true)
	e.f.Lock(func() { e.f.Roles[testmoodle.CourseAlgo] = []string{"hiwi"} })
	if got := rolesBy(e.ok(tools.ToolOverview, `{}`), "courses"); got["ALGO"] != "unknown" || got["DB"] != "student" {
		t.Errorf("own role names: %v", got)
	}
}

// A course Moodle does not let the user enter (hidden) has an unknown
// role, and the rest of the answer stays whole.
func TestHiddenCourseRoleIsUnknown(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolOverview, `{"term":"all"}`)
	if got := rolesBy(v, "courses"); got["OLD"] != "unknown" || got["ALGO"] != "student" || got["DB"] != "student" {
		t.Errorf("roles: %v", got)
	}
	if v["incomplete"] != nil {
		t.Errorf("an unknown role is not a failed read: %v", v["errors"])
	}
	v = e.ok(tools.ToolMyCourses, `{"includeHidden":true}`)
	if got := rolesBy(v, "courses"); got["OLD"] != "unknown" || got["ALGO"] != "student" {
		t.Errorf("my courses: %v", got)
	}
}
