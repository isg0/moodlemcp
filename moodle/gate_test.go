// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// The read path of a session never sends a write function, whatever a
// tool asks for: only WS.Write does, after the write allowlist.
func TestReadPathRefusesWrites(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	before := f.Requests
	var out any
	for _, fn := range []string{moodle.FnSaveSubmission, moodle.FnAddPost, "mod_foo_delete_thing", "core_course_update_courses", "mod_x_get_submit_y"} {
		if err := ws.Call(context.Background(), fn, nil, &out); !errors.Is(err, moodle.ErrWriteFunction) {
			t.Errorf("Call(%s) = %v", fn, err)
		}
	}
	if err := ws.One(context.Background(), moodle.CompletionReq(502, true), &out); !errors.Is(err, moodle.ErrWriteFunction) {
		t.Errorf("One(completion) = %v", err)
	}
	res, err := ws.Run(context.Background(), []moodle.Req{moodle.AddPostReq(1, "s", "m"), moodle.QuizBestGradeReq(71), moodle.SubmitReq(61)})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(res[0].Err, moodle.ErrWriteFunction) || res[1].Err != nil || !errors.Is(res[2].Err, moodle.ErrWriteFunction) {
		t.Errorf("Run: %v / %v / %v", res[0].Err, res[1].Err, res[2].Err)
	}
	if g, _ := moodle.QuizBestGrade(res[1]); g == nil || *g != 7.5 {
		t.Errorf("the read in between: %v", g)
	}
	if len(f.Writes) != 0 || f.Count(moodle.FnAddPost) != 0 || f.Count(moodle.FnSubmitForGrading) != 0 {
		t.Errorf("a write reached Moodle: %+v", f.Writes)
	}
	if n := f.Requests - before; n != 1 {
		t.Errorf("%d HTTP requests, want 1 (the read)", n)
	}
	if _, err := ws.Write(context.Background(), moodle.CompletionReq(502, true)); err != nil {
		t.Errorf("Write: %v", err)
	}
}

// Only limits a session to the functions a tool declares (and the site
// info); the session it came from keeps all of them.
func TestOnlyLimitsTheFunctions(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	ctx := context.Background()
	v := ws.Only(moodle.FnQuizBestGrade, moodle.FnCompletionManually)
	res, err := v.Run(ctx, []moodle.Req{moodle.QuizBestGradeReq(71), moodle.UserGroupsReq(12, testmoodle.UserID)})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Err != nil || !errors.Is(res[1].Err, moodle.ErrNotForTool) {
		t.Errorf("Run: %v / %v", res[0].Err, res[1].Err)
	}
	var out any
	if err := v.Call(ctx, moodle.SiteInfoFunction, nil, &out); err != nil {
		t.Errorf("site info: %v", err)
	}
	if err := v.One(ctx, moodle.UserGroupsReq(12, testmoodle.UserID), &out); !errors.Is(err, moodle.ErrNotForTool) {
		t.Errorf("One: %v", err)
	}
	if err := ws.One(ctx, moodle.UserGroupsReq(12, testmoodle.UserID), &out); err != nil {
		t.Errorf("the full session lost a function: %v", err)
	}
	// Narrowing again never widens.
	w := v.Only(moodle.FnQuizBestGrade, moodle.FnUserGroups)
	if err := w.One(ctx, moodle.UserGroupsReq(12, testmoodle.UserID), &out); !errors.Is(err, moodle.ErrNotForTool) {
		t.Errorf("Only widened a limited session: %v", err)
	}
	if _, err := w.Write(ctx, moodle.CompletionReq(502, true)); !errors.Is(err, moodle.ErrNotForTool) {
		t.Errorf("Write outside Only: %v", err)
	}
	if _, err := v.Write(ctx, moodle.CompletionReq(502, true)); err != nil {
		t.Errorf("Write inside Only: %v", err)
	}
	if v.Token() != ws.Token() || v.Info.UserID != ws.Info.UserID {
		t.Error("the limited session lost the site")
	}
}
