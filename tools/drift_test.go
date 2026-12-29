// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/drift"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// driftEnv is newEnvLine with a drift watch.
func driftEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvLine(t, testmoodle.Line45)
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, tools.Options{Drift: drift.New(drift.Options{Fields: moodle.ReadFields, Optional: moodle.OptionalField})})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	return e
}

// answered runs a tool and returns its answer's fields.
func (e *env) answered(name, args string) map[string]any {
	e.t.Helper()
	a := e.call(name, args, tools.Confirm{})
	var v map[string]any
	if a.Err != "" || json.Unmarshal(a.Value, &v) != nil {
		e.t.Fatalf("%s: %s %s", name, a.Err, a.Value)
	}
	return v
}

// TestDriftNote: after an update that renamed a field, the tools that read
// it say so, the others do not, and moodle_list_functions names the update.
func TestDriftNote(t *testing.T) {
	t.Parallel()
	e := driftEnv(t)
	courses := func(name string) []map[string]any {
		var out []map[string]any
		for i := range 5 {
			out = append(out, map[string]any{"id": 900 + i, name: "Course", "shortname": "C", "visible": 1, "hidden": false, "startdate": 1, "enddate": 0})
		}
		return out
	}
	e.f.Override[moodle.FnUsersCourses] = courses("fullname")
	for range 3 {
		if v := e.answered(tools.ToolMyCourses, `{"term":"all"}`); v["drift"] != nil {
			t.Fatalf("a note without an update: %v", v["drift"])
		}
	}
	if v := e.answered(tools.ToolListFunctions, `{}`); v["update"] != nil || v["drift"] != nil {
		t.Errorf("an update before there was one: %v %v", v["update"], v["drift"])
	}
	e.f.Line.Release, e.f.Line.Version = testmoodle.Line53.Release, testmoodle.Line53.Version
	e.f.Functions = slices.DeleteFunc(slices.Clone(e.f.Functions), func(f string) bool { return f == moodle.FnBBB || f == moodle.FnQuizAttemptsOld })
	e.f.Override[moodle.FnUsersCourses] = courses("name")
	var last map[string]any
	for range 3 {
		last = e.answered(tools.ToolMyCourses, `{"term":"all"}`)
	}
	note, _ := last["drift"].(string)
	if !strings.Contains(note, "from 4.5.17 to 5.3.2 (first seen ") || !strings.Contains(note, moodle.FnUsersCourses+" no longer sends fullname") {
		t.Errorf("drift = %q", note)
	}
	if strings.Contains(note, moodle.FnBBB) {
		t.Errorf("the note names a function the tool does not use: %q", note)
	}
	if v := e.answered(tools.ToolNotifications, `{}`); v["drift"] != nil {
		t.Errorf("a tool the update did not touch has a note: %v", v["drift"])
	}
	v := e.answered(tools.ToolListFunctions, `{}`)
	all, _ := v["drift"].(string)
	if !strings.Contains(all, "fullname") || !strings.Contains(all, "the function "+moodle.FnBBB+" is gone") {
		t.Errorf("moodle_list_functions: drift = %q", all)
	}
	if strings.Contains(all, moodle.FnQuizAttemptsOld) {
		t.Errorf("a function with a successor is reported as gone: %q", all)
	}
	if up, _ := v["update"].(map[string]any); up["from"] != testmoodle.Line45.Release || up["firstSeen"] == "" {
		t.Errorf("update = %v", v["update"])
	}
}

// TestDriftField: a tool's schema names the field only where a watch may
// fill it.
func TestDriftField(t *testing.T) {
	t.Parallel()
	for want, e := range map[bool]*env{true: driftEnv(t), false: newEnv(t)} {
		tool, ok := e.reg.Lookup(tools.ToolMyCourses)
		if !ok {
			t.Fatal("no tool")
		}
		if _, got := obj(tool.OutputSchema["properties"])["drift"]; got != want {
			t.Errorf("with a watch %t: the schema has the field: %t", want, got)
		}
	}
}

func TestDriftText(t *testing.T) {
	t.Parallel()
	rep := drift.Report{Release: "5.3 (Build: 1)", Since: "2026-12-04", Before: "4.5", Changes: []drift.Change{{Function: "f", Field: "a.b", Was: "a number", Now: "text"}}}
	if got := tools.DriftText(rep, nil); !strings.Contains(got, "from 4.5 to 5.3 (first seen 2026-12-04), f sends a.b as text, before as a number.") {
		t.Errorf("DriftText = %q", got)
	}
	if got := tools.DriftText(rep, []string{"g"}); got != "" {
		t.Errorf("DriftText of another function = %q", got)
	}
}
