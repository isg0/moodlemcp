// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// The fake Moodle checks PARAM_BOOL ("0" or "1" only) and PARAM_ALPHA,
// PARAM_ALPHANUM and PARAM_ALPHANUMEXT parameters (only those letters)
// as Moodle's validate_parameters does.
func TestFakeChecksBoolAndAlphaParams(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		fn     string
		params url.Values
		ok     bool
	}{
		{moodle.FnPosts, url.Values{"discussionid": {"101"}, "includeinlineattachments": {"1"}, "sortby": {"created"}}, true},
		{moodle.FnPosts, url.Values{"discussionid": {"101"}, "includeinlineattachments": {"true"}}, false},
		{moodle.FnPosts, url.Values{"discussionid": {"101"}, "sortby": {"time_created"}}, false},
		{moodle.FnContents, url.Values{"courseid": {"12"}, "options[0][name]": {"cmid"}, "options[0][value]": {"504"}}, true},
		{moodle.FnContents, url.Values{"courseid": {"12"}, "options[0][name]": {"cm_id"}, "options[0][value]": {"504"}}, false},
		{moodle.FnParticipants, url.Values{"courseid": {"12"}, "options[0][name]": {"user-fields"}, "options[0][value]": {"id"}}, true},
		{moodle.FnParticipants, url.Values{"courseid": {"12"}, "options[0][name]": {"user fields"}, "options[0][value]": {"id"}}, false},
	} {
		f := testmoodle.New(t)
		f.AllowInvalid = true
		ws := open(t, f)
		var out json.RawMessage
		err := ws.Call(t.Context(), c.fn, c.params, &out)
		refused := err != nil && strings.Contains(err.Error(), "invalidparameter")
		if refused == c.ok {
			t.Errorf("%s %v: %v", c.fn, c.params, err)
		}
	}
}

// On 5.3 the fake sends the answer fields 5.3 declares beyond 4.5, so the
// code is tested against them; 4.5 sends none of them.
func TestFakeSends53Fields(t *testing.T) {
	t.Parallel()
	want := map[string][]string{
		moodle.FnContents:       {`"candisplay":`},
		moodle.FnParticipants:   {`"initials":`},
		moodle.FnDiscussions:    {`"userinitials":`, `"usermodifiedinitials":`},
		moodle.FnForums:         {`"showimmediately":`},
		moodle.FnQuizzes:        {`"duedate":`, `"precreateattempts":`},
		moodle.FnGradeItems:     {`"parentcategoryid":`},
		moodle.FnQuizBestGrade:  {`"feedback":`},
		moodle.SiteInfoFunction: {`"usercanchangeconfig":`, `"usercanviewconfig":`},
	}
	reqs := map[string]moodle.Req{
		moodle.FnContents:       moodle.ContentsReq(testmoodle.CourseAlgo, 0),
		moodle.FnParticipants:   moodle.ParticipantsReq(testmoodle.CourseAlgo),
		moodle.FnDiscussions:    moodle.DiscussionsReq(32, 0, 10),
		moodle.FnForums:         moodle.ForumsReq([]int64{testmoodle.CourseAlgo}),
		moodle.FnQuizzes:        moodle.ByCoursesReq(moodle.FnQuizzes, []int64{testmoodle.CourseAlgo}),
		moodle.FnGradeItems:     moodle.GradeItemsReq(testmoodle.CourseAlgo, testmoodle.UserID),
		moodle.FnQuizBestGrade:  moodle.QuizBestGradeReq(71),
		moodle.SiteInfoFunction: {Function: moodle.SiteInfoFunction},
	}
	for _, line := range testmoodle.Lines() {
		f := testmoodle.NewLine(t, line)
		ws := open(t, f)
		for fn, r := range reqs {
			var raw json.RawMessage
			if err := ws.One(t.Context(), r, &raw); err != nil {
				t.Fatalf("%s %s: %v", line.Name, fn, err)
			}
			for _, field := range want[fn] {
				if has := strings.Contains(string(raw), field); has != (line == testmoodle.Line53) {
					t.Errorf("%s %s: %s sent = %v", line.Name, fn, field, has)
				}
			}
		}
	}
}

// 5.x quizzes may have a due date (0: none); the quiz activity reads it.
func TestQuizDueDateOn53(t *testing.T) {
	t.Parallel()
	f := testmoodle.NewLine(t, testmoodle.Line53)
	f.Lock(func() {
		for _, q := range f.ByCourses[moodle.FnQuizzes] {
			if q["id"] == 71 {
				q["duedate"] = 1797000000
			}
		}
	})
	ws := open(t, f)
	var raw json.RawMessage
	if err := ws.One(t.Context(), moodle.ByCoursesReq(moodle.FnQuizzes, []int64{testmoodle.CourseAlgo}), &raw); err != nil {
		t.Fatal(err)
	}
	acts, err := moodle.Activities(moodle.Res{Function: moodle.FnQuizzes, Raw: raw})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range acts {
		if a.ID == 71 {
			found = true
			if a.DueDate != 1797000000 {
				t.Errorf("DueDate = %d", a.DueDate)
			}
		} else if a.DueDate != 0 {
			t.Errorf("quiz %d: DueDate = %d, want 0", a.ID, a.DueDate)
		}
	}
	if !found {
		t.Fatal("quiz 71 missing")
	}
}

// The participants read takes its limit as Moodle's limitnumber option.
func TestParticipantsUpTo(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Lock(func() {
		f.Participants[testmoodle.CourseAlgo] = []map[string]any{
			{"fullname": "A B", "roles": []any{}}, {"fullname": "C D", "roles": []any{}}, {"fullname": "E F", "roles": []any{}},
		}
	})
	ws := open(t, f)
	for limit, want := range map[int]int{2: 2, 3: 3, 4: 3} {
		var raw json.RawMessage
		if err := ws.One(t.Context(), moodle.ParticipantsUpToReq(testmoodle.CourseAlgo, limit), &raw); err != nil {
			t.Fatal(err)
		}
		ps, err := moodle.Participants(moodle.Res{Function: moodle.FnParticipants, Raw: raw})
		if err != nil || len(ps) != want {
			t.Errorf("limit %d: %d participants, want %d (%v)", limit, len(ps), want, err)
		}
	}
}
