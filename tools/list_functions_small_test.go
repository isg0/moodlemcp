// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_list_functions answers small by default: the counts and the
// names of the functions the user can use (those the offered curated
// tools call, and the read-only ones the generic call may run). The
// whole list with access and reasons comes with detail full, a filter or
// an access.
func TestListFunctionsIsSmallByDefault(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args string
		full bool
	}{
		{`{}`, false},
		{`{"detail":"concise"}`, false},
		{`{"access":"all"}`, false},
		{`{"detail":"full"}`, true},
		{`{"filter":"forum"}`, true},
		{`{"access":"read"}`, true},
	}
	e := newEnv(t)
	whole := len(e.call(tools.ToolListFunctions, `{"detail":"full"}`, tools.Confirm{}).Value)
	for _, c := range cases {
		a := e.call(tools.ToolListFunctions, c.args, tools.Confirm{})
		v := e.ok(tools.ToolListFunctions, c.args)
		_, listed := v["functions"]
		if listed != c.full {
			t.Errorf("%s: functions listed %v, want %v", c.args, listed, c.full)
		}
		if c.full {
			continue
		}
		if len(a.Value)*2 > whole {
			t.Errorf("%s: %d bytes, the full answer %d", c.args, len(a.Value), whole)
		}
		n := obj(v["counts"])
		total := float64(len(testmoodle.AllFunctions()))
		if n["total"] != total || n["total"] != v["callable"] {
			t.Errorf("%s: total %v, want %v", c.args, n["total"], total)
		}
		curated, readOnly := strList(v["curatedFunctions"]), strList(v["readOnlyFunctions"])
		if n["curated"] != float64(len(curated)) || n["readOnly"] != float64(len(readOnly)) ||
			n["curated"].(float64)+n["readOnly"].(float64)+n["other"].(float64) != total {
			t.Errorf("%s: counts %v for %d curated, %d read-only", c.args, n, len(curated), len(readOnly))
		}
		for _, fn := range []string{moodle.FnCalendarEvents, moodle.FnModuleByInstance, moodle.FnNotifications} {
			if !slices.Contains(curated, fn) {
				t.Errorf("%s: %s is not among the curated functions", c.args, fn)
			}
		}
		for _, fn := range append(moodle.ZoneFunctions(), moodle.BatchFunction, moodle.FnSaveSubmission) {
			if slices.Contains(curated, fn) || slices.Contains(readOnly, fn) {
				t.Errorf("%s: %s is listed as usable", c.args, fn)
			}
		}
		for _, fn := range readOnly {
			if moodle.Classify(fn) != moodle.AccessRead || slices.Contains(curated, fn) {
				t.Errorf("%s: read-only %s", c.args, fn)
			}
		}
		if len(readOnly) == 0 || !slices.IsSorted(curated) || !slices.IsSorted(readOnly) {
			t.Errorf("%s: read-only %v, curated %v", c.args, readOnly, curated)
		}
	}
}

// Without the generic call (a course limit) no read-only function is
// usable on its own; with writes on, the write tools' functions are.
func TestListFunctionsUsableFollowsThePolicy(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pol.Courses = []int64{12}
	v := e.ok(tools.ToolListFunctions, `{}`)
	if obj(v["counts"])["readOnly"] != float64(0) || len(list(v["readOnlyFunctions"])) != 0 {
		t.Errorf("without the generic call: %v %v", v["counts"], v["readOnlyFunctions"])
	}
	e.pol.Courses = nil
	e.pol.Write = true
	if v := e.ok(tools.ToolListFunctions, `{}`); !slices.Contains(strList(v["curatedFunctions"]), moodle.FnSaveSubmission) {
		t.Errorf("with writes: %v", v["curatedFunctions"])
	}
	e.fails(tools.ToolListFunctions, `{"detail":"some"}`, "detail")
}
