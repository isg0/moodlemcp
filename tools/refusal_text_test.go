// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A refused generic call never repeats the function name it was sent:
// error texts are fixed and never quote what the caller supplied.
func TestGenericCallRefusalDoesNotQuoteTheName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, fn := range []string{"local_attacker_get_x<script>", "core_user_update_users", "mod_forum_add_discussion"} {
		a := e.call(tools.ToolCallReadOnly, `{"function":"`+fn+`"}`, tools.Confirm{})
		if a.Err == "" {
			t.Fatalf("%s: not refused", fn)
		}
		if strings.Contains(a.Err, fn) {
			t.Errorf("%s: the refusal quotes the name: %q", fn, a.Err)
		}
	}
}

// A function the allowlist refuses for a known reason says that reason
// (a fixed text of the allowlist), not only "not on the allowlist".
func TestGenericCallRefusalGivesTheReason(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for fn, want := range map[string]string{
		"core_user_get_course_user_profiles": "moodle_my_courses show the user's own role per course",
		"mod_assign_get_grades":              "every student's grades",
		"core_message_get_conversations":     "area core_message is never reached",
	} {
		e.fails(tools.ToolCallReadOnly, `{"function":"`+fn+`"}`, want)
	}
}
