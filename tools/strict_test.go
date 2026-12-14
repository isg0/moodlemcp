// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// eachReadCall runs every typical call of every read tool and hands its
// answer to check.
func eachReadCall(t *testing.T, e *env, check func(name, args string, a *tools.Answer)) {
	t.Helper()
	for _, tl := range e.reg.Tools() {
		if tl.Group == tools.GroupWrite {
			continue
		}
		for _, args := range toolRuns[tl.Name] {
			check(tl.Name, args, e.call(tl.Name, args, tools.Confirm{}))
		}
	}
}

// A site in maintenance or behind a failing proxy: every tool says to
// try again later, and no part of the page reaches the answer.
func TestToolsDuringAnOutage(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]*testmoodle.Outage{"maintenance": testmoodle.Maintenance(), "proxy": testmoodle.ProxyError()} {
		e := newEnv(t)
		e.f.SeedTeacher()
		e.f.Lock(func() { e.f.Outage = o })
		eachReadCall(t, e, func(tool, args string, a *tools.Answer) {
			if !strings.Contains(a.Err, "try again later") || strings.Contains(a.Err+string(a.Value), "<") ||
				strings.Contains(a.Err+string(a.Value), "nginx") {
				t.Errorf("%s: %s %s: %q %s", name, tool, args, a.Err, a.Value)
			}
		})
	}
}

// A login or portal page in place of the batch answers (mid-session):
// the tools report "not Moodle" for what they could not read, and the
// page never reaches the answer.
func TestToolsWithAWebPageForTheBatch(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		e.f.Outage = &testmoodle.Outage{Status: 200, Body: "<!DOCTYPE html><html><body>Single sign-on portal</body></html>",
			Functions: []string{moodle.BatchFunction}}
	})
	eachReadCall(t, e, func(tool, args string, a *tools.Answer) {
		all := a.Err + string(a.Value)
		if strings.Contains(all, "portal") || strings.Contains(all, "<!DOCTYPE") || strings.Contains(all, "unreadable answer to tool_mobile") {
			t.Errorf("%s %s: %q %s", tool, args, a.Err, a.Value)
		}
	})
}

// A site with debugging on adds debuginfo to every exception: no tool
// passes it on.
func TestToolsNeverPassOnDebugInfo(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		e.f.Debug = true
		e.f.NoGrades[testmoodle.CourseAlgo] = true
		e.f.Missing[moodle.FnUpdatesSince] = true
		e.f.Missing[moodle.FnUserGroups] = true
		e.f.Posts = map[int64]map[string]any{}
	})
	eachReadCall(t, e, func(tool, args string, a *tools.Answer) {
		if all := a.Err + string(a.Value); strings.Contains(all, "mdl_user") || strings.Contains(all, "debuginfo") {
			t.Errorf("%s %s leaks debuginfo: %s", tool, args, all)
		}
	})
}
