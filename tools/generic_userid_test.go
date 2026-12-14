// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A teacher's token asking gradereport_user_get_grade_items or
// gradereport_user_get_grades_table without a user id would get every
// student's grades (Moodle reads userid 0 as every user the caller may
// see). The generic call sends the caller's own id instead.
func TestGenericCallFillsOwnUserIDForEveryoneFunctions(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.AllowInvalid = true
	me := strconv.Itoa(testmoodle.UserID)
	for _, fn := range []string{"gradereport_user_get_grade_items", "gradereport_user_get_grades_table"} {
		e.f.Offer(fn, true)
		e.call(tools.ToolCallReadOnly, `{"function":"`+fn+`","arguments":{"courseid":14}}`, tools.Confirm{})
		var got string
		e.f.Lock(func() { got = e.f.Params[fn].Get("userid") })
		if got != me {
			t.Errorf("%s without userid sent userid %q, want the caller's own %s", fn, got, me)
		}
	}
}

// Zero, null and empty user ids are refused before Moodle is asked: 0
// means every user to the grade report, and null would be dropped and
// read as 0.
func TestGenericCallRefusesZeroAndNullUserID(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const fn = "gradereport_user_get_grade_items"
	for _, args := range []string{
		`{"courseid":12,"userid":0}`,
		`{"courseid":12,"userid":null}`,
		`{"courseid":12,"userid":""}`,
		`{"courseid":12,"userids":[null]}`,
		`{"courseid":12,"options":{"userid":null}}`,
	} {
		before := e.f.Count(fn)
		e.fails(tools.ToolCallReadOnly, `{"function":"`+fn+`","arguments":`+args+`}`, "only your own user id")
		if e.f.Count(fn) != before {
			t.Errorf("%s reached Moodle", args)
		}
	}
}

// Functions whose missing user id means the caller (Moodle's default)
// are sent as asked: core_calendar_get_action_events_by_timesort even
// refuses an explicit id without moodle/calendar:manageentries.
func TestGenericCallLeavesSelfDefaultUserIDAlone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const fn = "core_calendar_get_action_events_by_timesort"
	e.call(tools.ToolCallReadOnly, `{"function":"`+fn+`","arguments":{"timesortfrom":1}}`, tools.Confirm{})
	var got []string
	e.f.Lock(func() { got = e.f.Params[fn]["userid"] })
	if len(got) != 0 {
		t.Errorf("%s got a user id the caller did not send: %v", fn, got)
	}
}

func TestGenericCallDescriptionNamesTheFilledUserID(t *testing.T) {
	t.Parallel()
	tl, _ := newEnv(t).reg.Lookup(tools.ToolCallReadOnly)
	if !strings.Contains(tl.Description, "missing user id") {
		t.Errorf("description does not say a missing user id is filled: %s", tl.Description)
	}
}
