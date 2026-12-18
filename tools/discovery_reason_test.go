// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The batch function is denied to callers, but the server itself uses
// it: the reason says so instead of "area tool is never reached".
func TestBatchFunctionReasonNamesBatching(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolDescribe, `{"function":"`+moodle.BatchFunction+`"}`)
	if why := fmt.Sprint(v["reason"]); !strings.Contains(why, "batching") || strings.Contains(why, "never reached") {
		t.Errorf("describe: %q", why)
	}
	v = e.ok(tools.ToolListFunctions, `{"filter":"call_external_functions","access":"curated"}`)
	fns := list(v["functions"])
	if len(fns) != 1 {
		t.Fatalf("list: %v", v["functions"])
	}
	if why := fmt.Sprint(fns[0].(map[string]any)["reason"]); !strings.Contains(why, "batching") {
		t.Errorf("list: %q", why)
	}
	e.fails(tools.ToolCallReadOnly, `{"function":"`+moodle.BatchFunction+`"}`, "batching")
}

// A function the generic call may not run but a curated tool calls is
// marked curated, with the tools that use it, never denied with a reason
// that does not apply (the zone reads are the server's own).
func TestCuratedFunctionsAreNotDenied(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolListFunctions, `{"access":"curated"}`)
	got := map[string]string{}
	for _, f := range list(v["functions"]) {
		m := obj(f)
		if m["access"] != "curated" {
			t.Errorf("%v: access %v", m["name"], m["access"])
		}
		got[m["name"].(string)] = fmt.Sprint(m["reason"])
	}
	for fn, want := range map[string]string{
		moodle.FnUserByField:            "time zone",
		moodle.FnMobileConfig:           "time zone",
		"core_enrol_get_enrolled_users": "moodle_course_participants", //nolint:misspell // British on purpose: Moodle function name
		moodle.BatchFunction:            "batching",
	} {
		if !strings.Contains(got[fn], want) {
			t.Errorf("%s: reason %q, want %q", fn, got[fn], want)
		}
		if strings.Contains(got[fn], "never reached") || strings.Contains(got[fn], "other people's profiles") && fn == moodle.FnUserByField {
			t.Errorf("%s: wrong reason %q", fn, got[fn])
		}
	}
	if n := obj(v["byAccess"])["curated"]; n != float64(len(got)) {
		t.Errorf("byAccess curated %v, listed %d", n, len(got))
	}
	for _, f := range list(e.ok(tools.ToolListFunctions, `{"access":"denied"}`)["functions"]) {
		if _, ok := got[obj(f)["name"].(string)]; ok {
			t.Errorf("curated function listed as denied: %v", f)
		}
	}
	d := e.ok(tools.ToolDescribe, `{"function":"`+moodle.FnUserByField+`"}`)
	if d["access"] != "curated" || !strings.Contains(fmt.Sprint(d["reason"]), "time zone") {
		t.Errorf("describe: %v", d)
	}
}
