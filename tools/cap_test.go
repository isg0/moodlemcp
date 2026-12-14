// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// manyCourses adds n current courses to the fake, so a call over every
// course reaches the course cap.
func manyCourses(e *env, n int) {
	e.f.Lock(func() {
		for i := range n {
			id := int64(300 + i)
			e.f.Courses = append(e.f.Courses, map[string]any{"id": id, "shortname": "C" + strconv.Itoa(i),
				"startdate": testmoodle.Now - 10*86400 - int64(i)})
			e.f.Roles[id] = []string{"student"}
		}
	})
}

// Every answer the course cap cut says which courses it kept (the ones
// that started last) and how to reach the others.
func TestCappedAnswersSayWhichCoursesTheyKept(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	manyCourses(e, 60)
	for _, name := range []string{tools.ToolOverview, tools.ToolDue, tools.ToolGradeSum, tools.ToolAdmission, tools.ToolWhatsNew,
		tools.ToolAssignments, tools.ToolGradingQ} {
		v := e.ok(name, `{}`)
		term := obj(v["term"])
		if term["truncated"] != true || !strings.Contains(str(term["note"]), "started last") {
			t.Errorf("%s: term %v", name, term)
		}
		// 62 current courses (the seed's two and 60 more): 60 kept, 2 left out.
		if name == tools.ToolGradeSum && (len(list(v["courses"])) != 60 || term["omitted"] != float64(2)) {
			t.Errorf("course cap: %d courses, term %v", len(list(v["courses"])), term)
		}
	}
	if v := e.ok(tools.ToolGroups, `{}`); v["truncated"] != true || !strings.Contains(str(v["note"]), "started last") {
		t.Errorf("groups: %v %v", v["truncated"], v["note"])
	}
}

func str(v any) string { s, _ := v.(string); return s }

// The overview's role per course with one function switched off at a
// time: without the user's course profiles only the grading summary's
// tutor signal is left; without batching or grades the roles stay.
func TestOverviewRolesWithAFunctionOff(t *testing.T) {
	t.Parallel()
	for off, want := range map[string]map[string]string{
		"":                      {"ALGO": moodle.RoleStudent, "DB": moodle.RoleStudent, "PROG": moodle.RoleTutor, "OLD": moodle.RoleUnknown},
		moodle.FnCourseProfiles: {"ALGO": moodle.RoleUnknown, "DB": moodle.RoleUnknown, "PROG": moodle.RoleTutor, "OLD": moodle.RoleUnknown},
		moodle.BatchFunction:    {"ALGO": moodle.RoleStudent, "DB": moodle.RoleStudent, "PROG": moodle.RoleTutor, "OLD": moodle.RoleUnknown},
		moodle.FnCourseGrades:   {"ALGO": moodle.RoleStudent, "DB": moodle.RoleStudent, "PROG": moodle.RoleTutor, "OLD": moodle.RoleUnknown},
	} {
		e := newEnv(t)
		e.f.SeedTeacher()
		if off != "" {
			e.f.Offer(off, false)
		}
		v := e.ok(tools.ToolOverview, `{"term":"all"}`)
		got := map[string]string{}
		for _, co := range list(v["courses"]) {
			got[str(obj(co)["shortName"])] = str(obj(co)["role"])
		}
		if !maps.Equal(got, want) {
			t.Errorf("%q off: roles %v, want %v", off, got, want)
		}
	}
}

// moodle_my_courses lists every course but reads the role of at most 60,
// the ones that started last; the others are unknown, and it says so.
func TestMyCoursesCapsTheRoleReads(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	manyCourses(e, 70)
	v := e.ok(tools.ToolMyCourses, `{"includeHidden":true}`)
	cs := list(v["courses"])
	if len(cs) != 73 {
		t.Fatalf("courses: %d", len(cs))
	}
	if n := e.f.Count(moodle.FnCourseProfiles); n != 60 {
		t.Errorf("role reads: %d", n)
	}
	unknown := 0
	for _, co := range cs {
		if str(obj(co)["role"]) == moodle.RoleUnknown {
			unknown++
			if id := obj(co)["id"].(float64); id >= 300 && id < 360 {
				t.Errorf("one of the 60 newest courses lost its role: %v", id)
			}
		}
	}
	if unknown != 13 || v["rolesOmitted"] != float64(13) || !strings.Contains(str(v["note"]), "started last") {
		t.Errorf("unknown %d, rolesOmitted %v, note %v", unknown, v["rolesOmitted"], v["note"])
	}
}
