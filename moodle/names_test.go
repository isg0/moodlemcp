// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// The decoders answer names without the entities format_string writes;
// the tracking fields of forums and discussions stay.
func TestDecodersPlainNames(t *testing.T) {
	t.Parallel()
	res := func(fn, raw string) moodle.Res { return moodle.Res{Function: fn, Raw: json.RawMessage(raw)} }
	fs, err := moodle.TrackedForums(res(moodle.FnForums, `[{"id":1,"name":"News &amp; Termine","istracked":1,"unreadpostscount":2}]`))
	if err != nil || len(fs) != 1 || fs[0].Name != "News & Termine" || !bool(fs[0].IsTracked) || *fs[0].UnreadPosts != 2 {
		t.Errorf("forums %+v %v", fs, err)
	}
	ds, err := moodle.TrackedDiscussions(res(moodle.FnDiscussions,
		`{"discussions":[{"id":1,"name":"A &amp; B","subject":"A &amp; B &lt;1&gt;","numunread":3}]}`))
	if err != nil || len(ds) != 1 || ds[0].Name != "A & B" || ds[0].Subject != "A & B <1>" || ds[0].NumUnread != 3 {
		t.Errorf("discussions %+v %v", ds, err)
	}
	if ds, _ := moodle.Discussions(res(moodle.FnDiscussions, `{"discussions":[{"subject":"Q&amp;A"}]}`)); ds[0].Subject != "Q&A" {
		t.Errorf("plain discussions %+v", ds)
	}
	secs, err := moodle.DecodeSections(res(moodle.FnContents,
		`[{"id":1,"name":"Fragen &amp; Antworten","modules":[{"id":5,"name":"L&amp;S","modname":"label"}]}]`))
	if err != nil || secs[0].Name != "Fragen & Antworten" || secs[0].Modules[0].Name != "L&S" {
		t.Errorf("sections %+v %v", secs, err)
	}
	acts, err := moodle.Activities(res(moodle.FnQuizzes, `{"quizzes":[{"id":1,"name":"Quiz &amp; more"}]}`))
	if err != nil || acts[0].Name != "Quiz & more" {
		t.Errorf("activities %+v %v", acts, err)
	}
	var cs []moodle.Course
	if err := moodle.Decode(res(moodle.FnUsersCourses, `[{"id":1,"shortname":"A&amp;D","fullname":"Algorithms &amp; Data"}]`), &cs); err != nil ||
		cs[0].ShortName != "A&D" || cs[0].FullName != "Algorithms & Data" {
		t.Errorf("courses %+v %v", cs, err)
	}
	as, err := moodle.AssignmentsByCourse(res(moodle.FnAssignments,
		`{"courses":[{"id":1,"assignments":[{"id":2,"course":1,"name":"Sheet &amp; notes"}]}]}`))
	if err != nil || as[1][0].Name != "Sheet & notes" {
		t.Errorf("assignments %+v %v", as, err)
	}
	ps, err := moodle.Posts(res(moodle.FnPosts, `{"posts":[{"id":1,"subject":"Re: A &amp; B"}]}`))
	if err != nil || ps.Posts[0].Subject != "Re: A & B" {
		t.Errorf("posts %+v %v", ps, err)
	}
	// A plain name stays as it is.
	if fs, _ := moodle.Forums(res(moodle.FnForums, `[{"id":1,"name":"Q & A"}]`)); fs[0].Name != "Q & A" {
		t.Errorf("plain forum %+v", fs)
	}
}
