// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A malformed termFrom, termTo or since is refused by the input schema,
// before any request reaches Moodle, with the argument's path.
func TestDateArgumentsAreCheckedByTheSchema(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ tool, args, path string }{
		{tools.ToolAssignments, `{"termFrom":"2026-1-5","termTo":"2026-03-01"}`, "termFrom"},
		{tools.ToolAssignments, `{"termFrom":"2026-01-05","termTo":"next week"}`, "termTo"},
		{tools.ToolWhatsNew, `{"since":"yesterday"}`, "since"},
		{tools.ToolWhatsNew, `{"since":"2026-12-10T08:00"}`, "since"},
	} {
		e := newEnv(t)
		e.fails(c.tool, c.args, c.path)
		if e.f.Requests != 0 {
			t.Errorf("%s %s: %d requests reached Moodle", c.tool, c.args, e.f.Requests)
		}
	}
	e := newEnv(t)
	for _, args := range []string{`{"since":"2026-12-10"}`, `{"since":"2026-12-10T08:00:00+01:00"}`, `{"since":"2026-12-10T08:00:00.5Z"}`} {
		e.ok(tools.ToolWhatsNew, args)
	}
}
