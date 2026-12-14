// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// reverse answers a batch back to front: a Moodle that is out of step.
func reverse(r []map[string]any) []map[string]any {
	slices.Reverse(r)
	return r
}

// swapFirst swaps the first two answers that are not a canary's only, so
// the canaries stay in their places.
func swapFirst(r []map[string]any) []map[string]any {
	var at []int
	for i, x := range r {
		if d, _ := x["data"].(string); !strings.Contains(d, "firstid") {
			at = append(at, i)
		}
	}
	if len(at) > 1 {
		r[at[0]], r[at[1]] = r[at[1]], r[at[0]]
	}
	return r
}

func status(t *testing.T, r moodle.Res) string {
	t.Helper()
	var st moodle.SubmissionStatus
	if err := moodle.Decode(r, &st); err != nil {
		t.Fatalf("status: %v", err)
	}
	if sub := st.Own(); sub != nil {
		return sub.Status
	}
	return ""
}

// The Serie 4 case of the host app: the submission status of one assignment
// must never show up under another, whatever order Moodle answers in.
func TestSwappedStatusesLandOnTheirAssignment(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		reorder func([]map[string]any) []map[string]any
		asked   int // answers asked again: those no id confirmed
	}{
		// [canary, 62, 61, canary, canary]: the second opening place
		// holds 62's answer, 61's place holds 61's (confirmed), 62's
		// place a canary's.
		{"reversed", reverse, 1},
		{"first two swapped", swapFirst, 2},
	} {
		reorder := c.reorder
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := testmoodle.New(t)
			ws := open(t, f)
			f.Lock(func() { f.Reorder = reorder })
			res, err := ws.Run(t.Context(), []moodle.Req{moodle.SubmissionStatusReq(61), moodle.SubmissionStatusReq(62)})
			if err != nil {
				t.Fatal(err)
			}
			if a, b := status(t, res[0]), status(t, res[1]); a != "draft" || b != "submitted" {
				t.Errorf("assignment 61 got %q, 62 got %q", a, b)
			}
			if f.Reordered != 1 || ws.Rechecked != c.asked {
				t.Errorf("reordered %d batches, rechecked %d answers", f.Reordered, ws.Rechecked)
			}
		})
	}
}

// Answers that name no entity (best grades, recordings) are caught by the
// canary and by their shape, and asked again.
func TestSwappedAnswersWithoutIDs(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() {
		f.Reorder = reverse
		f.BestGrades[72] = 3
	})
	res, err := ws.Run(t.Context(), []moodle.Req{
		moodle.QuizBestGradeReq(71), moodle.QuizBestGradeReq(72), moodle.QuizBestGradeReq(73),
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []float64{7.5, 3, -1} {
		g, err := moodle.QuizBestGrade(res[i])
		switch {
		case err != nil:
			t.Errorf("quiz %d: %v", i, err)
		case want < 0 && g != nil, want >= 0 && (g == nil || *g != want):
			t.Errorf("quiz %d: best grade %v, want %v", i, g, want)
		}
	}
	if ws.Rechecked != 3 {
		t.Errorf("rechecked %d", ws.Rechecked)
	}

	// Mixed functions: each answer has its function's shape. The out of
	// step batch above turned batching off for that session; a fresh one
	// batches again.
	ws = open(t, f)
	f.Lock(func() { f.Reorder = swapFirst; f.Reordered = 0 })
	res, err = ws.Run(t.Context(), []moodle.Req{moodle.RecordingsReq(91), moodle.QuizBestGradeReq(71), moodle.GradeItemsReq(12, testmoodle.UserID)})
	if err != nil {
		t.Fatal(err)
	}
	if f.Reordered != 1 || ws.Rechecked == 0 {
		t.Errorf("not batched: %d batches reordered, %d rechecked", f.Reordered, ws.Rechecked)
	}
	recs, err := moodle.Recordings(res[0])
	if err != nil || len(recs) != 1 {
		t.Errorf("recordings: %v %v", recs, err)
	}
	if g, err := moodle.QuizBestGrade(res[1]); err != nil || g == nil || *g != 7.5 {
		t.Errorf("best grade: %v %v", g, err)
	}
	if items, err := moodle.GradeItems(res[2]); err != nil || len(items) != 3 {
		t.Errorf("grade items: %v %v", items, err)
	}
}

// An answer confirmed by its id is kept; an answer that still names
// another entity on its own is dropped with an error, never handed out.
func TestMismatchOnItsOwnIsAnError(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() {
		// Moodle names assignment 62 in the answer for 61.
		st := f.Status[61]
		st["lastattempt"].(map[string]any)["submission"].(map[string]any)["assignment"] = 62
	})
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.SubmissionStatusReq(61), moodle.SubmissionStatusReq(62)})
	if err != nil {
		t.Fatal(err)
	}
	var me *moodle.Error
	if !errors.As(res[0].Err, &me) || me.Code != moodle.CodeMismatch || res[0].Raw != nil {
		t.Errorf("answer for 61: %v %s", res[0].Err, res[0].Raw)
	}
	if status(t, res[1]) != "submitted" || ws.Rechecked != 1 {
		t.Errorf("answer for 62 or recheck count %d", ws.Rechecked)
	}

	// Without batching, the same check applies.
	f.Offer(moodle.BatchFunction, false)
	ws = open(t, f)
	res, err = ws.Run(t.Context(), []moodle.Req{moodle.SubmissionStatusReq(61)})
	if err != nil || !errors.As(res[0].Err, &me) || me.Code != moodle.CodeMismatch {
		t.Errorf("single call: %v %v", err, res[0].Err)
	}
}

// Grade items of one course never land on another course.
func TestSwappedGradeItems(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() {
		f.Reorder = reverse
		f.NoGrades[testmoodle.CourseDB] = false
		f.GradeItems[testmoodle.CourseDB] = []map[string]any{{"id": 9, "itemname": "DB sheet", "itemtype": "mod", "graderaw": 4.0}}
	})
	res, err := ws.Run(t.Context(), []moodle.Req{
		moodle.GradeItemsReq(testmoodle.CourseAlgo, testmoodle.UserID), moodle.GradeItemsReq(testmoodle.CourseDB, testmoodle.UserID),
	})
	if err != nil {
		t.Fatal(err)
	}
	algo, err1 := moodle.GradeItems(res[0])
	db, err2 := moodle.GradeItems(res[1])
	if err1 != nil || err2 != nil || len(algo) != 3 || len(db) != 1 || db[0].ItemName != "DB sheet" {
		t.Errorf("algo %v (%v), db %v (%v)", algo, err1, db, err2)
	}
}

// Without the canary function, swapped answers are still caught where
// they name their entity.
func TestSwappedWithoutCanary(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Offer(moodle.FnActionEvents, false)
	ws := open(t, f)
	f.Lock(func() { f.Reorder = reverse })
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.SubmissionStatusReq(61), moodle.SubmissionStatusReq(62)})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := status(t, res[0]), status(t, res[1]); a != "draft" || b != "submitted" {
		t.Errorf("assignment 61 got %q, 62 got %q", a, b)
	}
	if got := f.BatchOrders[len(f.BatchOrders)-1]; len(got) != 2 {
		t.Errorf("batch without canary: %v", got)
	}
}

// In step, nothing is asked twice; two canaries open each batch and one
// closes it.
func TestInStepBatchIsTrusted(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	before := f.Requests
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.SubmissionStatusReq(61), moodle.QuizBestGradeReq(71)})
	if err != nil || res[0].Err != nil || res[1].Err != nil {
		t.Fatalf("%v %v %v", err, res[0].Err, res[1].Err)
	}
	if ws.Rechecked != 0 || f.Requests-before != 1 {
		t.Errorf("rechecked %d, %d requests", ws.Rechecked, f.Requests-before)
	}
	if got := f.BatchOrders[len(f.BatchOrders)-1]; len(got) != 5 || got[0] != moodle.FnActionEvents || got[4] != moodle.FnActionEvents {
		t.Errorf("batch: %v", got)
	}
}
