// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// lostFirst opens a session on f whose first batch is lost on the way (a
// connection reset before it reaches the site).
func lostFirst(t *testing.T, f *testmoodle.Fake) *moodle.WS {
	t.Helper()
	d := &failing{err: errors.New("connection reset by peer")}
	ws := replaced(t, f, &d.replacer)
	return moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
}

// A lost batch followed by more requests than it held: its requests go
// one by one, and the rest of the run still gets every answer.
func TestLostBatchLeavesNoRequestUnanswered(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	res, err := lostFirst(t, f).Run(t.Context(), bestGrades(f, 30))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
}

// A lost batch counts as an early stop: when at most four requests are
// left after it, they go one by one, not in another batch.
func TestLostBatchCountsAsAnEarlyStop(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	res, err := lostFirst(t, f).Run(t.Context(), bestGrades(f, 26)) // 22 fill the first batch
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if n := f.Count(moodle.BatchFunction); n != 0 {
		t.Errorf("%d batches after the lost one, want single calls", n)
	}
}

// Answers over the size cap go one by one, and the requests after the
// batch still get theirs.
func TestTooLargeBatchLeavesNoRequestUnanswered(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	d := &doer{maxFns: 10}
	res, err := session(t, f, d).Run(t.Context(), bestGrades(f, 30))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
}

// stopping is a run whose batches each stop early at a refused request:
// stops times one answered request and one refused, then tail requests.
func stopping(f *testmoodle.Fake, stops, tail int) []moodle.Req {
	all := bestGrades(f, stops+tail)
	var reqs []moodle.Req
	for i := range stops {
		reqs = append(reqs, all[i], moodle.CourseModuleReq(int64(990000+i)))
	}
	return append(reqs, all[stops:]...)
}

// The limits of a run, counted in batches: four early stops, then the
// rest one by one; after one early stop, four requests left go one by
// one, five in a batch.
func TestEarlyStopLimits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		stops, tail, batches int
	}{
		{4, 6, 4}, // the fourth stop ends batching for the run
		{3, 6, 4}, // three stops, then the six go in a batch
		{1, 4, 1}, // four left after a stop go one by one
		{1, 5, 2}, // five go in a batch
	} {
		f := testmoodle.New(t)
		ws := open(t, f)
		res, err := ws.Run(t.Context(), stopping(f, c.stops, c.tail))
		if err != nil {
			t.Fatal(err)
		}
		for i, r := range res {
			refused := i < 2*c.stops && i%2 == 1
			if (r.Err != nil) != refused {
				t.Errorf("%+v: answer %d: %v", c, i, r.Err)
			}
		}
		if n := f.Count(moodle.BatchFunction); n != c.batches {
			t.Errorf("%+v: %d batches, want %d", c, n, c.batches)
		}
	}
}

// Risky requests that all succeed go in one batch, each behind a canary:
// nothing stopped yet, so there is no reason to send them one by one.
func TestRiskyRequestsBatchBeforeAnyStop(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	reqs := bestGrades(f, 6)
	for i := range reqs {
		reqs[i].Risky = true
	}
	res, err := open(t, f).Run(t.Context(), reqs)
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if len(f.BatchOrders) != 1 || len(f.BatchOrders[0]) != 2+6+5+1 {
		t.Errorf("batches: %v", f.BatchOrders)
	}
}

// A batch takes requests up to exactly 25 places, canaries included.
func TestBatchFillsExactlyTheLimit(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	res, err := open(t, f).Run(t.Context(), bestGrades(f, 22))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if n := f.Requests; len(f.BatchOrders) != 1 || len(f.BatchOrders[0]) != 25 {
		t.Errorf("%d requests, batches %v", n, f.BatchOrders)
	}
}

// A timed-out batch of risky requests is split in halves that count the
// canaries before them: ten risky requests go in two batches of five.
func TestTimedOutRiskyBatchIsSplitInHalves(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	d := &failing{err: timeoutError{}}
	ws := replaced(t, f, &d.replacer)
	ws = moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
	reqs := bestGrades(f, 10)
	for i := range reqs {
		reqs[i].Risky = true
	}
	res, err := ws.Run(t.Context(), reqs)
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	// Two opening canaries, five requests with a canary before each but
	// the first, one closing canary.
	if len(f.BatchOrders) != 2 || len(f.BatchOrders[0]) != 12 || len(f.BatchOrders[1]) != 12 {
		t.Errorf("batches after the timeout: %v", f.BatchOrders)
	}
}

// Without the canary's function, a batch that stopped early leaves its
// answers without an id unconfirmed: they are asked again. A batch
// answered in full is trusted as it is.
func TestBatchWithoutCanariesRechecksOnlyAnEarlyStop(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Offer(moodle.FnActionEvents, false)
	ws := open(t, f)
	res, err := ws.Run(t.Context(), bestGrades(f, 3))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if ws.Rechecked != 0 || f.Count(moodle.FnQuizBestGrade) != 3 {
		t.Errorf("full batch: %d rechecked, %d reads", ws.Rechecked, f.Count(moodle.FnQuizBestGrade))
	}

	f = testmoodle.New(t)
	f.Offer(moodle.FnActionEvents, false)
	ws = open(t, f)
	reqs := bestGrades(f, 3)
	reqs = []moodle.Req{reqs[0], reqs[1], moodle.CourseModuleReq(999999), reqs[2]}
	res, err = ws.Run(t.Context(), reqs)
	if err != nil || res[2].Err == nil {
		t.Fatalf("%v %v", err, res[2].Err)
	}
	checkGrades(t, res[:2])
	if ws.Rechecked != 2 {
		t.Errorf("early stop without canaries: %d rechecked, want the two answers before the stop", ws.Rechecked)
	}
}

// A canary's answer in the place of a request (every canary place still
// holding one) puts the batch out of step: the answer is asked again on
// its own, and batching is off for the session.
func TestCanaryAnswerInARequestsPlace(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() {
		f.Reorder = func(r []map[string]any) []map[string]any {
			r[3] = r[0] // the courses get the first canary's answer
			return r
		}
	})
	// A courses-by-field answer has no key of its own: only the canary
	// places tell it from a canary's answer.
	g := bestGrades(f, 2)
	res, err := ws.Run(t.Context(), []moodle.Req{g[0], moodle.CoursesByIDsReq([]int64{testmoodle.CourseAlgo}), g[1]})
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, []moodle.Res{res[0]})
	if cs, err := moodle.CourseInfos(res[1], []int64{testmoodle.CourseAlgo}); err != nil || len(cs) != 1 {
		t.Errorf("courses: %v %v", cs, err)
	}
	if ws.Batching() || ws.Rechecked == 0 {
		t.Errorf("batching %v, %d rechecked", ws.Batching(), ws.Rechecked)
	}
}
