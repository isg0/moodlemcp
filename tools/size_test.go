// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// modelBytes are the bytes of tools/list a model sees: name, description
// and input schema of every tool the policy allows (the output schemas
// reach the client only).
func modelBytes(t *testing.T, r *tools.Registry, p tools.Policy) int {
	t.Helper()
	n := 0
	for _, tl := range r.Allowed(p) {
		raw, err := json.Marshal(map[string]any{"name": tl.Name, "description": tl.Description, "inputSchema": tl.InputSchema})
		if err != nil {
			t.Fatal(err)
		}
		n += len(raw)
	}
	return n
}

// Every session carries the tool list: it may shrink, but grows only by
// a decision. Measured 2026-12-14 (phase 6, semester and teacher
// filters, forum unread, announcements and since, moodle_notifications at
// 628 bytes, section dates): 24 966 bytes read-only, 28 511 with the write
// tools; moodle_read_file brought them to 26 159 and 29 704, moodle_search
// (1 177 bytes) to 27 336 and 30 881; a rule group by the exercise type
// its section names (2026-12-15) to 27 926 and 31 471; the grade
// maxima, the curated access and the term on moodle_my_courses and
// moodle_my_groups (2026-12-18) to 29 039 and 32 584; the term on
// moodle_course_resources (2026-12-18, a shorter description pays back
// 30 of its 349 bytes) to 29 756 and 33 301; shorter shared argument
// texts and descriptions (2026-12-18) back to 28 940 and 32 485, under
// the baseline of 29 039 and 32 584 again; moodle_quiz_review
// (2026-12-29) to 29 867 and 33 466, moodle_choices and moodle_choose
// to 30 428 and 34 804, moodle_entries to 31 121 and 35 497; the caps are 2% above.
// Raise them on purpose when a tool or argument is added.
func TestToolListSizeGuard(t *testing.T) {
	t.Parallel()
	r := newEnv(t).reg
	const readCap, writeCap = 31_121 * 102 / 100, 35_497 * 102 / 100
	if n := modelBytes(t, r, &tools.StaticPolicy{}); n > readCap {
		t.Errorf("read-only tool list: %d bytes, cap %d", n, readCap)
	}
	if n := modelBytes(t, r, &tools.StaticPolicy{Write: true}); n > writeCap {
		t.Errorf("tool list with writes: %d bytes, cap %d", n, writeCap)
	}
	t.Logf("read-only %d bytes, with writes %d bytes", modelBytes(t, r, &tools.StaticPolicy{}), modelBytes(t, r, &tools.StaticPolicy{Write: true}))
}
