// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// hostPolicy is a host's policy as an embedding app writes one: every tool, a
// course limit, and no opt-in to unscoped reads.
type hostPolicy struct{ courses []int64 }

func (hostPolicy) ToolAllowed(*tools.Tool) bool                  { return true }
func (hostPolicy) BeforeCall(context.Context, *tools.Tool) error { return nil }
func (h hostPolicy) CourseAllowed(_ context.Context, id int64) bool {
	return slices.Contains(h.courses, id)
}
func (hostPolicy) AfterCall(context.Context, tools.Event) {}

// unscopedHost opts in to the generic call.
type unscopedHost struct{ hostPolicy }

func (unscopedHost) AllowsUnscopedReads() bool { return true }

func toolNames(ts []*tools.Tool) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

// The generic call cannot be scoped to courses: a host policy that limits
// courses and does not opt in never offers it, nor runs it.
func TestGenericCallNeedsTheUnscopedOptIn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const fn = "core_course_get_courses_by_field"
	args := json.RawMessage(`{"function":"` + fn + `","arguments":{"field":"id","value":99}}`)

	host := hostPolicy{courses: []int64{12}}
	if slices.Contains(toolNames(e.reg.Allowed(host)), tools.ToolCallReadOnly) {
		t.Error("a course-limited host policy lists the generic call")
	}
	before := e.f.Count(fn)
	if _, err := e.reg.Call(t.Context(), e.sess, host, tools.ToolCallReadOnly, args, tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
		t.Errorf("a course-limited host policy ran the generic call: %v", err)
	}
	if e.f.Count(fn) != before {
		t.Error("the refused generic call reached Moodle")
	}
	// Other tools stay.
	if !slices.Contains(toolNames(e.reg.Allowed(host)), tools.ToolOverview) {
		t.Error("the host policy lost the curated tools")
	}

	opted := unscopedHost{host}
	if !slices.Contains(toolNames(e.reg.Allowed(opted)), tools.ToolCallReadOnly) {
		t.Error("an opted-in host policy does not list the generic call")
	}
	if _, err := e.reg.Call(t.Context(), e.sess, opted, tools.ToolCallReadOnly, args, tools.Confirm{}); err != nil {
		t.Errorf("an opted-in host policy cannot run the generic call: %v", err)
	}

	// The standalone policy opts in only without a course limit.
	if !(&tools.StaticPolicy{}).AllowsUnscopedReads() || (&tools.StaticPolicy{Courses: []int64{12}}).AllowsUnscopedReads() {
		t.Error("StaticPolicy: unscoped reads only without a course limit")
	}
}

// A huge generic answer is refused before it is decoded and redacted,
// with a fixed text.
func TestGenericCallRefusesHugeAnswersEarly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const fn = "core_course_get_recent_courses"
	e.f.Offer(fn, true)
	items := make([]any, 0, 9000)
	for i := range 9000 {
		items = append(items, map[string]any{"id": i, "fullname": strings.Repeat("x", 60), "email": "a@example.org"})
	}
	e.f.Lock(func() { e.f.Extra[fn] = items })
	a := e.call(tools.ToolCallReadOnly, `{"function":"`+fn+`"}`, tools.Confirm{})
	if !strings.Contains(a.Err, "too large") || strings.Contains(a.Err, fn) {
		t.Errorf("a huge answer: %q", a.Err)
	}
}
