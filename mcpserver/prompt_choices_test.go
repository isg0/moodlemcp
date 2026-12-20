// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"
)

// An optional prompt argument changes the instructions only when it is
// given: notes to compare, a number of tasks, one forum. Without it the
// prompt says what it does instead, so the model neither invents notes
// nor reads one forum when the user asked about all of them.
func TestPromptOptionalArgumentsSteerTheTask(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, c := range []struct {
		name       string
		args       map[string]any
		want, lack string
	}{
		{"lecture_review", map[string]any{"course": "Analysis I", "notes": "Limits are unique."}, "Compare the user's notes", "No notes were given"},
		{"lecture_review", map[string]any{"course": "Analysis I"}, "No notes were given", "Compare the user's notes"},
		{"exercise_create", map[string]any{"course": "Analysis I", "count": "3"}, "3 tasks", "as many tasks as a sheet"},
		{"exercise_create", map[string]any{"course": "Analysis I"}, "as many tasks as a sheet", "3 tasks"},
		{"forum_digest", map[string]any{"course": "Analysis I", "forum": "Q&A"}, `the forum "Q&A"`, "all forums of the course"},
		{"forum_digest", map[string]any{"course": "Analysis I"}, "all forums of the course", `the forum "`},
	} {
		text := promptText(t, fx.getPrompt(c.name, c.args))
		if !strings.Contains(text, c.want) || strings.Contains(text, c.lack) {
			t.Errorf("%s %v: want %q and no %q", c.name, c.args, c.want, c.lack)
		}
	}
}
