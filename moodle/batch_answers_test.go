// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// failGrade marks the first best-grade answer of a batch as failed, with
// no exception text at all.
func failGrade(r []map[string]any) []map[string]any {
	for _, x := range r {
		if d, _ := x["data"].(string); strings.Contains(d, "hasgrade") {
			x["error"] = true
			delete(x, "data")
			delete(x, "exception")
			break
		}
	}
	return r
}

// A batch answer marked as failed but without an exception is still a
// refusal of that request (code "error"), never an empty success; the
// other requests of the batch keep their answers.
func TestBatchFailureWithoutAnException(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() { f.Reorder = failGrade })
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.QuizBestGradeReq(71), moodle.SubmissionStatusReq(61)})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Err == nil || res[0].Raw != nil || !strings.Contains(res[0].Err.Error(), "(error)") {
		t.Errorf("the failed answer: %q %v", res[0].Raw, res[0].Err)
	}
	if res[1].Err != nil || res[1].Raw == nil {
		t.Errorf("the other answer: %v", res[1].Err)
	}
}

// A token refused while the requests of a lost batch go one by one stops
// the run with ErrAuth, and the requests after that batch, never sent,
// carry the error too: none is left without an answer or an error.
func TestRefusedTokenAfterALostBatchStopsTheRun(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	reqs := bestGrades(f, 30)
	d := &failing{err: errors.New("connection reset by peer")}
	d.function = reqs[0].Function
	d.body = `{"exception":"moodle_exception","errorcode":"invalidtoken","message":"Invalid token - token not found"}`
	ws := replaced(t, f, &d.replacer)
	ws = moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
	res, err := ws.Run(t.Context(), reqs)
	if !errors.Is(err, moodle.ErrAuth) {
		t.Fatalf("the run: %v", err)
	}
	for i, r := range res {
		if r.Raw != nil || !errors.Is(r.Err, moodle.ErrAuth) {
			t.Errorf("request %d: %q %v", i, r.Raw, r.Err)
		}
	}
}
