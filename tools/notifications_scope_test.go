// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The notifications are about every course of the user: under a course
// limit they are not listed and not run, like the generic call; without
// one, or with the unscoped opt-in, they are.
func TestNotificationsHiddenUnderACourseLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	args := json.RawMessage(`{}`)
	for name, p := range map[string]tools.Policy{
		"host":   hostPolicy{courses: []int64{12}},
		"static": &tools.StaticPolicy{Courses: []int64{12}},
	} {
		if slices.Contains(toolNames(e.reg.Allowed(p)), tools.ToolNotifications) {
			t.Errorf("%s: a course-limited policy lists the notifications", name)
		}
		before := e.f.Count(moodle.FnNotifications)
		if _, err := e.reg.Call(t.Context(), e.sess, p, tools.ToolNotifications, args, tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
			t.Errorf("%s: a course-limited policy ran the notifications: %v", name, err)
		}
		if e.f.Count(moodle.FnNotifications) != before {
			t.Errorf("%s: the refused call reached Moodle", name)
		}
	}
	for name, p := range map[string]tools.Policy{
		"opted":  unscopedHost{hostPolicy{courses: []int64{12}}},
		"static": &tools.StaticPolicy{},
	} {
		if !slices.Contains(toolNames(e.reg.Allowed(p)), tools.ToolNotifications) {
			t.Errorf("%s: the notifications are not listed", name)
		}
	}
}
