// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// genericExtra runs the generic call of a function the fake answers with
// answer.
func genericExtra(t *testing.T, e *env, answer any) (*tools.Answer, map[string]any) {
	t.Helper()
	const fn = "core_course_get_recent_courses"
	e.f.Offer(fn, true)
	e.f.Lock(func() { e.f.Extra[fn] = answer })
	a := e.call(tools.ToolCallReadOnly, `{"function":"`+fn+`"}`, tools.Confirm{})
	var v map[string]any
	if a.Err == "" {
		if err := json.Unmarshal(a.Value, &v); err != nil {
			t.Fatal(err)
		}
	}
	return a, v
}

// A course list carries full names; its course ids stay (a course is
// never a person), while a course contact's id goes.
func TestGenericCallKeepsCourseIDs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolCallReadOnly, `{"function":"core_enrol_get_users_courses","arguments":{"userid":42}}`) //nolint:misspell // British on purpose: Moodle function name
	courses := list(v["result"])
	if len(courses) == 0 {
		t.Fatalf("no courses: %v", v)
	}
	for _, c := range courses {
		if obj(c)["id"] == nil {
			t.Errorf("a course lost its id: %v", c)
		}
	}
	_, v = genericExtra(t, newEnv(t), map[string]any{"courses": []any{map[string]any{"id": 12, "shortname": "ALGO", "fullname": "Algorithms",
		"contacts": []any{map[string]any{"id": 77, "fullname": "Prof Pat"}}}}})
	c := obj(list(obj(v["result"])["courses"])[0])
	if c["id"] != float64(12) || obj(list(c["contacts"])[0])["id"] != nil || obj(list(c["contacts"])[0])["fullname"] != "Prof Pat" {
		t.Errorf("course %v: want the course id kept and the contact's id gone", c)
	}
}

// Credential keys Moodle sent are dropped and counted.
func TestGenericCallCountsRedactedKeys(t *testing.T) {
	t.Parallel()
	_, v := genericExtra(t, newEnv(t), map[string]any{"name": "a", "privatetoken": "p1", "items": []any{map[string]any{"userprivateaccesskey": "k"}}})
	if v["redactedKeys"] != float64(2) {
		t.Errorf("redactedKeys %v, want 2: %v", v["redactedKeys"], v)
	}
	_, v = genericExtra(t, newEnv(t), map[string]any{"name": "a"})
	if _, ok := v["redactedKeys"]; ok {
		t.Errorf("redactedKeys without a dropped key: %v", v)
	}
}

// An object answer of quote-heavy, non-ASCII text above the default
// output cap is cut to a text that fits it, escaping included, and says
// how much is missing.
func TestGenericCallClipsToTheOutputCap(t *testing.T) {
	t.Parallel()
	row := strings.Repeat(`„Grüße" \ «Übung» "ä" `, 40)
	items := make([]any, 120)
	for i := range items {
		items[i] = map[string]any{"name": row}
	}
	a, v := genericExtra(t, newEnv(t), map[string]any{"items": items})
	if a.Err != "" {
		t.Fatalf("error %q", a.Err)
	}
	if len(a.Value) > tools.DefaultMaxOutputBytes {
		t.Errorf("answer %d bytes, cap %d", len(a.Value), tools.DefaultMaxOutputBytes)
	}
	text, _ := v["text"].(string)
	if v["truncated"] != true || text == "" || v["note"] == nil {
		t.Fatalf("not cut: %v", v["truncated"])
	}
	if n, _ := v["omittedBytes"].(float64); int(n) != int(v["bytes"].(float64))-len(text) || n <= 0 {
		t.Errorf("omittedBytes %v, bytes %v, text %d", v["omittedBytes"], v["bytes"], len(text))
	}
	if len(a.Value) < tools.DefaultMaxOutputBytes*9/10 {
		t.Errorf("cut far below the cap: %d bytes", len(a.Value))
	}
}

// With a course limit the generic call is off: read functions are marked
// as reachable by the curated tools only.
func TestAccessSaysCuratedOnlyWithoutTheGenericCall(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pol.Courses = []int64{12}
	v := e.ok(tools.ToolDescribe, `{"function":"mod_forum_get_forums_by_courses"}`)
	if v["access"] != "read (curated tools only)" {
		t.Errorf("describe access %v", v["access"])
	}
	v = e.ok(tools.ToolListFunctions, `{"filter":"mod_forum_get_forums","access":"read"}`)
	if l := list(v["functions"]); len(l) != 1 || obj(l[0])["access"] != "read (curated tools only)" {
		t.Errorf("list_functions %v", v["functions"])
	}
	e.pol.Courses = nil
	if v := e.ok(tools.ToolDescribe, `{"function":"mod_forum_get_forums_by_courses"}`); v["access"] != "read" {
		t.Errorf("describe access with the generic call %v", v["access"])
	}
}
