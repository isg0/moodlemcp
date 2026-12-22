// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// courseZeroFn is a read function whose answer the tests set.
const courseZeroFn = "core_course_get_recent_courses"

// Course id 0 (Moodle's id of a user's own event or a site-wide item) is
// no course: an answer that names only course 0 is masked with the
// participants of the courses the call read.
func TestContactAddressesCourseZeroInTheAnswer(t *testing.T) {
	t.Parallel()
	e := contactEnv(t)
	e.f.Offer(courseZeroFn, true)
	e.f.Lock(func() {
		e.f.Extra[courseZeroFn] = map[string]any{"courseid": 0, "message": "Fragen an una.tutor@uni.example."}
	})
	raw := rawOf(t, e.ok(tools.ToolCallReadOnly, `{"function":"`+courseZeroFn+`","arguments":{"courseid":12}}`))
	if strings.Contains(strings.ToLower(raw), "una.tutor@uni.example") {
		t.Errorf("the participant's address stayed: %s", raw)
	}
}

// A call with course 0 in its arguments reads no participant list for
// it.
func TestContactAddressesCourseZeroInTheArguments(t *testing.T) {
	t.Parallel()
	e := contactEnv(t)
	e.f.Offer(courseZeroFn, true)
	e.f.Lock(func() { e.f.Extra[courseZeroFn] = map[string]any{"message": "The sheet uses carol@example.net."} })
	before := e.f.Count(moodle.FnParticipants)
	raw := rawOf(t, e.ok(tools.ToolCallReadOnly, `{"function":"`+courseZeroFn+`","arguments":{"courseid":0}}`))
	if n := e.f.Count(moodle.FnParticipants) - before; n != 0 || !strings.Contains(raw, "carol@example.net") {
		t.Errorf("%d participant lists read: %s", n, raw)
	}
}

// An answer that names 25 courses, as many as participant lists are read
// for, is still masked.
func TestContactAddressesOfTheMostCourses(t *testing.T) {
	t.Parallel()
	e := contactEnv(t)
	manyCourses(e, 24)
	e.f.Offer(courseZeroFn, true)
	items := []map[string]any{{"courseid": 12, "message": "Fragen an una.tutor@uni.example."}}
	for i := range 24 {
		items = append(items, map[string]any{"courseid": 300 + i})
	}
	e.f.Lock(func() { e.f.Extra[courseZeroFn] = items })
	raw := rawOf(t, e.ok(tools.ToolCallReadOnly, `{"function":"`+courseZeroFn+`"}`))
	if strings.Contains(strings.ToLower(raw), "una.tutor@uni.example") {
		t.Errorf("the participant's address stayed: %s", raw)
	}
}
