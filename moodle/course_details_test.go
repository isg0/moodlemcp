// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// The teachers of a course are its contacts' names, trimmed; a contact
// without a name is no teacher, so the overview never lists a blank one.
func TestTeachersSkipBlankNames(t *testing.T) {
	t.Parallel()
	var c moodle.CourseInfo
	if err := json.Unmarshal([]byte(`{"id":1,"contacts":[{"fullname":" Ada Example "},{"fullname":"  "}]}`), &c); err != nil {
		t.Fatal(err)
	}
	if got := c.Teachers(); !slices.Equal(got, []string{"Ada Example"}) {
		t.Errorf("teachers %q", got)
	}
}

// A category's parents come from its path, from the top. The path is
// the site's answer and so untrusted: segments that are no id, id 0 and
// the category itself are left out.
func TestCategoryParentsFromThePath(t *testing.T) {
	t.Parallel()
	if got := (moodle.Category{ID: 5, Path: "/1/0/x/3/5"}).Parents(); !slices.Equal(got, []int64{1, 3}) {
		t.Errorf("parents %v, want [1 3]", got)
	}
}

// Categories keeps only the ids asked for, with plain names, and a
// failed answer is an error rather than "no categories".
func TestCategoriesKeepTheAskedIDs(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`[{"id":3,"name":"Math &amp; CS","path":"/3"},{"id":4,"name":"Other","path":"/4"}]`)
	got, err := moodle.Categories(moodle.Res{Function: moodle.FnCategories, Raw: raw}, []int64{3})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[3].Name != "Math & CS" {
		t.Errorf("categories %+v", got)
	}
	if _, err := moodle.Categories(moodle.Res{Function: moodle.FnCategories, Raw: json.RawMessage(`{`)}, []int64{3}); err == nil {
		t.Error("a broken answer gave no error")
	}
}

// Open tells whether the user can open a module: hidden from the user
// or hidden on the course page means closed, and a site that sends
// neither field means open.
func TestModuleOpen(t *testing.T) {
	t.Parallel()
	no, yes := moodle.Bool(false), moodle.Bool(true)
	hidden, shown := 0, 1
	for _, c := range []struct {
		name string
		m    moodle.Module
		want bool
	}{
		{"no fields", moodle.Module{}, true},
		{"not visible to the user", moodle.Module{UserVisible: &no}, false},
		{"visible to the user", moodle.Module{UserVisible: &yes}, true},
		{"hidden on the course page", moodle.Module{Visible: &hidden}, false},
		{"shown on the course page", moodle.Module{Visible: &shown}, true},
		{"visible to the user but hidden", moodle.Module{UserVisible: &yes, Visible: &hidden}, false},
	} {
		if got := c.m.Open(); got != c.want {
			t.Errorf("%s: Open() = %v, want %v", c.name, got, c.want)
		}
	}
}

// Old sites without mod_quiz_get_user_quiz_attempts are asked the older
// function instead; other functions have no stand-in.
func TestFallbackNamesTheOldQuizFunction(t *testing.T) {
	t.Parallel()
	if got := moodle.Fallback(moodle.FnQuizAttempts); got != moodle.FnQuizAttemptsOld {
		t.Errorf("Fallback(quiz attempts) = %q", got)
	}
	if got := moodle.Fallback(moodle.FnContents); got != "" {
		t.Errorf("Fallback(contents) = %q, want none", got)
	}
}

// The grading summary of a group asks for that group; group 0 means
// every group and sends no groupid at all, so a teacher's queue is not
// narrowed to a group nobody chose.
func TestSubmissionStatusForGroup(t *testing.T) {
	t.Parallel()
	all := moodle.SubmissionStatusForGroupReq(1, 0)
	if _, ok := all.Params["groupid"]; ok {
		t.Errorf("all groups: %v", all.Params)
	}
	one := moodle.SubmissionStatusForGroupReq(1, 5)
	if got := one.Params.Get("groupid"); got != "5" || one.Params.Get("assignid") != "1" {
		t.Errorf("group 5: %v", one.Params)
	}
}

// Course modules and calendar events arrive with plain names, and an
// answer that does not fit is an error, not a module without a name.
func TestModuleAndEventNamesArePlain(t *testing.T) {
	t.Parallel()
	var m moodle.CourseModule
	if err := json.Unmarshal([]byte(`{"id":1,"name":"Q &amp; A"}`), &m); err != nil || m.Name != "Q & A" {
		t.Errorf("course module %+v %v", m, err)
	}
	if err := json.Unmarshal([]byte(`{"id":"x"}`), new(moodle.CourseModule)); err == nil {
		t.Error("a course module with a text id decoded")
	}
	var e moodle.CalendarEvent
	if err := json.Unmarshal([]byte(`{"id":1,"name":"Exam &lt;room 2&gt;"}`), &e); err != nil || e.Name != "Exam <room 2>" {
		t.Errorf("calendar event %+v %v", e, err)
	}
	if err := json.Unmarshal([]byte(`{"id":"x"}`), new(moodle.CalendarEvent)); err == nil {
		t.Error("a calendar event with a text id decoded")
	}
}
