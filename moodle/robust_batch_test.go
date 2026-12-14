// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// Two canaries open every batch and one closes it: the order is
// bracketed, also for answers that name no entity, and not symmetrically
// (a batch answered back to front is caught).
func TestCanaryOpensAndClosesEveryBatch(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	if _, err := ws.Run(t.Context(), []moodle.Req{moodle.QuizBestGradeReq(71), moodle.SubmissionStatusReq(61)}); err != nil {
		t.Fatal(err)
	}
	got := f.BatchOrders[len(f.BatchOrders)-1]
	if len(got) != 5 || got[0] != moodle.FnActionEvents || got[1] != moodle.FnActionEvents || got[4] != moodle.FnActionEvents {
		t.Errorf("batch: %v", got)
	}
}

// swapGrades swaps the first two best-grade answers of a batch, wherever
// they stand.
func swapGrades(r []map[string]any) []map[string]any {
	var at []int
	for i, x := range r {
		if d, _ := x["data"].(string); strings.Contains(d, "hasgrade") {
			at = append(at, i)
		}
	}
	if len(at) >= 2 {
		r[at[0]], r[at[1]] = r[at[1]], r[at[0]]
	}
	return r
}

// A batch that stops early (a refusal) has no closing canary: the
// answers before the refusal that no id confirmed are asked again one by
// one, so two swapped answers without ids never land on each other's
// request.
func TestEarlyStopRechecksUncheckedAnswers(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() {
		f.Reorder = swapGrades
		f.BestGrades[72] = 3
	})
	refused := moodle.CourseModuleReq(999999)
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.QuizBestGradeReq(71), moodle.QuizBestGradeReq(72), refused})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []float64{7.5, 3} {
		if g, err := moodle.QuizBestGrade(res[i]); err != nil || g == nil || *g != want {
			t.Errorf("quiz %d: %v %v, want %v", i, g, err, want)
		}
	}
	if res[2].Err == nil {
		t.Error("the missing module has no error")
	}
	if ws.Rechecked != 2 || !ws.Batching() {
		t.Errorf("rechecked %d, batching %v", ws.Rechecked, ws.Batching())
	}
}

// A function noted as not offered is answered with that error at once,
// in batches and in single calls; nothing is sent for it.
func TestOffFunctionsAreNotSent(t *testing.T) {
	t.Parallel()
	for _, batching := range []bool{true, false} {
		f := testmoodle.New(t)
		f.Offer(moodle.BatchFunction, batching)
		ws := open(t, f)
		f.Lock(func() { f.Missing[moodle.FnQuizBestGrade] = true })
		var out any
		if err := ws.Call(t.Context(), moodle.FnQuizBestGrade, moodle.QuizBestGradeReq(71).Params, &out); !moodle.FeatureOff(err) {
			t.Fatalf("missing function: %v", err)
		}
		calls := f.Count(moodle.FnQuizBestGrade)
		res, err := ws.Run(t.Context(), []moodle.Req{
			moodle.QuizBestGradeReq(71), moodle.SubmissionStatusReq(61), moodle.QuizBestGradeReq(72), moodle.SubmissionStatusReq(62),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !moodle.FeatureOff(res[0].Err) || !moodle.FeatureOff(res[2].Err) || res[1].Err != nil || res[3].Err != nil {
			t.Errorf("batching %v: %v %v %v %v", batching, res[0].Err, res[1].Err, res[2].Err, res[3].Err)
		}
		if n := f.Count(moodle.FnQuizBestGrade); n != calls {
			t.Errorf("batching %v: %d calls of a function noted off", batching, n-calls)
		}
	}
}

// riskyGrades asks the grade items of n courses whose grades Moodle
// refuses, each marked risky, after one safe request.
func riskyGrades(f *testmoodle.Fake, n int) []moodle.Req {
	reqs := []moodle.Req{moodle.QuizBestGradeReq(71)}
	f.Lock(func() {
		for i := range n {
			f.NoGrades[int64(3000+i)] = true
		}
	})
	for i := range n {
		r := moodle.GradeItemsReq(int64(3000+i), testmoodle.UserID)
		r.Risky = true
		reqs = append(reqs, r)
	}
	return reqs
}

// After a refusal in the risky tail, the rest of the tail (more than
// singleWorkers) goes as single calls side by side, not as a chain of
// batches that each stop at the next refusal.
func TestRiskyTailGoesParallel(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	res, err := ws.Run(t.Context(), riskyGrades(f, 8))
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range res[1:] {
		if r.Err == nil {
			t.Errorf("risky %d answered", i)
		}
	}
	if n := f.Count(moodle.BatchFunction); n != 1 {
		t.Errorf("%d batches, want 1 and then single calls", n)
	}
}

// failing makes the first batch fail with err before it is sent.
type failing struct {
	replacer
	err    error
	failed atomic.Bool
}

func (d *failing) Do(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	req.Body = io.NopCloser(bytes.NewReader(body))
	if strings.Contains(string(body), "wsfunction="+moodle.BatchFunction) && d.failed.CompareAndSwap(false, true) {
		return nil, d.err
	}
	return d.replacer.Do(req)
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// A batch lost on the way (a connection reset) is no answer of Moodle's:
// its requests go one by one, and every one gets its answer.
func TestTransportErrorOnABatchGoesOneByOne(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	d := &failing{err: errors.New("connection reset by peer")}
	ws := replaced(t, f, &d.replacer)
	ws = moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
	res, err := ws.Run(t.Context(), bestGrades(f, 3))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if n := f.Count(moodle.BatchFunction); n != 0 {
		t.Errorf("%d batches reached the site after the lost one", n)
	}
}

// A batch that timed out is split once: two halves, each a batch.
func TestTimedOutBatchIsSplitOnce(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	d := &failing{err: timeoutError{}}
	ws := replaced(t, f, &d.replacer)
	ws = moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
	res, err := ws.Run(t.Context(), bestGrades(f, 10))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	// Five requests and three canaries each.
	if len(f.BatchOrders) != 2 || len(f.BatchOrders[0]) != 8 || len(f.BatchOrders[1]) != 8 {
		t.Errorf("batches after the timeout: %v", f.BatchOrders)
	}
}

// Course contents are heavy answers: at most eight go in one batch.
func TestHeavyFunctionsBatchAtMostEight(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	var reqs []moodle.Req
	for c := range int64(10) {
		reqs = append(reqs, moodle.ContentsReq(4000+c, 0))
	}
	if _, err := ws.Run(t.Context(), reqs); err != nil {
		t.Fatal(err)
	}
	// Eight and two requests, each with three canaries.
	if len(f.BatchOrders) != 2 || len(f.BatchOrders[0]) != 11 || len(f.BatchOrders[1]) != 5 {
		t.Errorf("batches: %v", f.BatchOrders)
	}
}

// The canary before a risky request closes everything before it: a
// refusal there, the common early stop, leaves no answer to ask again.
func TestRefusalAtARiskyRequestLeavesNothingOpen(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	refused := moodle.CourseModuleReq(999999)
	refused.Risky = true
	before := f.Requests
	res, err := ws.Run(t.Context(), []moodle.Req{refused, moodle.QuizBestGradeReq(71), moodle.QuizBestGradeReq(72)})
	if err != nil || res[0].Err == nil || res[1].Err != nil || res[2].Err != nil {
		t.Fatalf("%v %v %v %v", err, res[0].Err, res[1].Err, res[2].Err)
	}
	if n := f.Requests - before; n != 1 || ws.Rechecked != 0 {
		t.Errorf("%d requests, %d rechecked; want one batch", n, ws.Rechecked)
	}
	got := f.BatchOrders[len(f.BatchOrders)-1]
	if len(got) != 6 || got[4] != moodle.FnActionEvents || got[5] != moodle.FnCourseModule {
		t.Errorf("batch: %v", got)
	}
}
