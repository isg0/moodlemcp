// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A running course the user hid from the dashboard is neither current
// nor past; term all reaches it. A hidden course whose dates have passed
// is past.
func TestHiddenRunningCourseIsNotPast(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Courses = append(e.f.Courses,
			map[string]any{"id": 30, "shortname": "HIDRUN", "fullname": "Hidden running", "hidden": true, "visible": 1,
				"startdate": testmoodle.Now - 20*86400, "enddate": testmoodle.Now + 60*86400},
			map[string]any{"id": 31, "shortname": "HIDOLD", "fullname": "Hidden ended", "hidden": true, "visible": 1,
				"startdate": testmoodle.Now - 400*86400, "enddate": testmoodle.Now - 200*86400})
	})
	names := func(args string) string {
		var out []string
		for _, c := range items(e.ok(tools.ToolOverview, args), "courses") {
			out = append(out, c["shortName"].(string))
		}
		return strings.Join(out, ",")
	}
	for args, want := range map[string]string{
		`{}`:              "ALGO,DB",
		`{"term":"past"}`: "OLD,HIDOLD",
		`{"term":"all"}`:  "ALGO,DB,OLD,HIDRUN,HIDOLD",
	} {
		if got := names(args); got != want {
			t.Errorf("%s: %s, want %s", args, got, want)
		}
	}
}

// The role of a course hidden from students (visible 0) is asked last in
// its batch: Moodle's refusal of it ends no batch early. A course hidden
// only from the dashboard is no risk.
func TestInvisibleCourseRoleIsRisky(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		// First in course order, visible 0 but not hidden on the dashboard.
		e.f.Courses = append([]map[string]any{{"id": 32, "shortname": "STAFF", "fullname": "Staff only", "hidden": false, "visible": 0,
			"startdate": testmoodle.Now - 20*86400, "enddate": testmoodle.Now + 60*86400}}, e.f.Courses...)
		e.f.Roles[32] = []string{"student"}
	})
	v := e.use(tools.ToolOverview, `{}`, 4)
	if got := rolesBy(v, "courses"); got["STAFF"] != "unknown" || got["ALGO"] != "student" || got["DB"] != "student" {
		t.Errorf("roles: %v", got)
	}
}
