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

// gradeRun asks the grade items of courses 1..20, where courses 2 and 4
// hide their grades (Moodle refuses those, which ends a batch early).
func gradeRun(t *testing.T, risky bool) (*testmoodle.Fake, []moodle.Res, int) {
	t.Helper()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() { f.NoGrades = map[int64]bool{2: true, 4: true} })
	var reqs []moodle.Req
	for c := int64(1); c <= 20; c++ {
		r := moodle.GradeItemsReq(c, testmoodle.UserID)
		r.Risky = risky && (c == 2 || c == 4)
		reqs = append(reqs, r)
	}
	before := f.Requests
	res, err := ws.Run(t.Context(), reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range res {
		if refused := i == 1 || i == 3; refused != (r.Err != nil) {
			t.Errorf("answer %d (course %d): %v", i, i+1, r.Err)
		}
		if r.Err == nil {
			if _, err := moodle.GradeItems(r); err != nil {
				t.Errorf("answer %d: %v", i, err)
			}
		}
	}
	if !ws.Batching() {
		t.Error("refused requests turned batching off for the session")
	}
	return f, res, f.Requests - before
}

// Two refusals early in a run of 20 cost one batch each, then the rest
// goes as a batch again: three requests, not two batches and sixteen
// single calls.
func TestRefusalsKeepTheRestBatched(t *testing.T) {
	t.Parallel()
	if _, _, n := gradeRun(t, false); n != 3 {
		t.Errorf("%d HTTP requests, want 3 (a batch per refusal, then one batch for the rest)", n)
	}
}

// Requests the caller marks risky go last: the batch holds everything up
// to the first refusal, the one request left goes alone.
func TestRiskyRequestsGoLast(t *testing.T) {
	t.Parallel()
	f, _, n := gradeRun(t, true)
	if n != 2 {
		t.Errorf("%d HTTP requests, want 2 (one batch, one single call)", n)
	}
	var order []string
	f.Lock(func() { order = f.BatchOrders[len(f.BatchOrders)-1] })
	// Moodle answered the two opening canaries, the 18 safe requests and
	// the canary before the first risky one, and stopped at that one.
	if len(order) != 22 {
		t.Errorf("the batch stopped after %d requests, want 22", len(order))
	}
}

// A run of one request is a single call, not a batch of one.
func TestOneRequestIsASingleCall(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	before := f.Requests
	res, err := ws.Run(t.Context(), bestGrades(f, 1))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if n := f.Count(moodle.BatchFunction); n != 0 {
		t.Errorf("%d batches for one request", n)
	}
	if n := f.Requests - before; n != 1 {
		t.Errorf("%d HTTP requests, want 1", n)
	}
}

// A batch whose answer is over the size cap goes one by one at once: the
// big answers are read once more, not again for every half.
func TestTooLargeBatchGoesOneByOne(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	d := &doer{maxFns: 7}
	ws := session(t, f, d)
	res, err := ws.Run(t.Context(), bestGrades(f, 20))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if n := d.sent.Load(); n != 21 {
		t.Errorf("%d HTTP requests, want 21 (the batch, then 20 single calls)", n)
	}
}

// A refused token in a batch ends the run: every answer carries an
// error, none is empty.
func TestBatchStopsOnAuth(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	bad := client().NewWS(ws.Base, "wrong-token-123", ws.Info)
	res, err := bad.Run(t.Context(), bestGrades(f, 5))
	if !errors.Is(err, moodle.ErrAuth) {
		t.Fatalf("Run = %v", err)
	}
	for i, r := range res {
		if r.Err == nil {
			t.Errorf("answer %d has no error", i)
		}
	}
}

// A context already ended sends nothing; every answer carries its error.
func TestRunAfterTheContextEnded(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	before := f.Requests
	res, err := ws.Run(ctx, bestGrades(f, 5))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v", err)
	}
	for i, r := range res {
		if !errors.Is(r.Err, context.Canceled) {
			t.Errorf("answer %d: %v", i, r.Err)
		}
	}
	if f.Requests != before {
		t.Errorf("%d requests sent", f.Requests-before)
	}
}
