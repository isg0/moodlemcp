// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// doer wraps the test client: it can hold each request a while, or until
// gather requests run at once (to see how many run at once, whatever the
// machine's load), refuse batches over a number of functions as too
// large, and cancel a context when a request starts (cancelAt counts
// from 1).
type doer struct {
	inner    moodle.Doer
	hold     time.Duration
	gather   int64
	gathered chan struct{} // closed once gather requests ran at once
	closed   bool
	maxFns   int // batches with more functions fail with ErrTooLarge (0: no limit)
	cancelAt int64
	cancel   context.CancelFunc

	sent     atomic.Int64
	inFlight atomic.Int64
	mu       sync.Mutex
	most     int64
}

type tooLarge struct{}

func (tooLarge) Read([]byte) (int, error) { return 0, netguard.ErrTooLarge }

func (d *doer) Do(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	req.Body = io.NopCloser(bytes.NewReader(body))
	if n := d.sent.Add(1); d.cancel != nil && n == d.cancelAt {
		// Before the request goes on: a worker that starts another
		// request afterwards sees the context ended.
		d.cancel()
	}
	now := d.inFlight.Add(1)
	defer d.inFlight.Add(-1)
	d.mu.Lock()
	d.most = max(d.most, now)
	if d.gather > 0 && now == d.gather && !d.closed {
		d.closed = true
		close(d.gathered)
	}
	d.mu.Unlock()
	if d.gather > 0 {
		// Hold until gather requests ran at once; a client that never
		// runs that many lets the wait end and the peak tell.
		select {
		case <-d.gathered:
		case <-time.After(5 * time.Second):
			d.mu.Lock()
			if !d.closed {
				d.closed = true
				close(d.gathered)
			}
			d.mu.Unlock()
		}
	}
	time.Sleep(d.hold)
	resp, err := d.inner.Do(req)
	if err == nil && d.maxFns > 0 && strings.Count(string(body), "%5Bfunction%5D") > d.maxFns {
		_ = resp.Body.Close()
		resp.Body = io.NopCloser(tooLarge{})
	}
	return resp, err
}

func (d *doer) peak() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.most
}

// session opens a session on f whose requests go through d.
func session(t *testing.T, f *testmoodle.Fake, d *doer) *moodle.WS {
	t.Helper()
	ws := open(t, f)
	d.inner = netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }})
	return moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
}

func bestGrades(f *testmoodle.Fake, n int) []moodle.Req {
	var reqs []moodle.Req
	f.Lock(func() {
		for i := range n {
			f.BestGrades[int64(2000+i)] = float64(i)
		}
	})
	for i := range n {
		reqs = append(reqs, moodle.QuizBestGradeReq(int64(2000+i)))
	}
	return reqs
}

func checkGrades(t *testing.T, res []moodle.Res) {
	t.Helper()
	for i, r := range res {
		g, err := moodle.QuizBestGrade(r)
		if err != nil || g == nil || *g != float64(i) {
			t.Errorf("answer %d: %v %v", i, g, err)
		}
	}
}

// A batch found out of step turns batching off for the rest of the
// session: later runs go one by one at once, not batch then recheck.
func TestOutOfStepBatchTurnsBatchingOff(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() { f.Reorder = reverse })
	if _, err := ws.Run(t.Context(), bestGrades(f, 3)); err != nil {
		t.Fatal(err)
	}
	if ws.Batching() {
		t.Error("batching stays on after a batch out of step")
	}
	batches := f.Count(moodle.BatchFunction)
	res, err := ws.Run(t.Context(), bestGrades(f, 3))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if n := f.Count(moodle.BatchFunction); n != batches {
		t.Errorf("%d more batches after the session turned batching off", n-batches)
	}
}

// Two batches that stop early in one run and few requests left (at most
// four): the rest goes one by one.
func TestTwoEarlyStopsSwitchToSingleCalls(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	reqs := []moodle.Req{
		moodle.CourseModuleReq(999999), moodle.QuizBestGradeReq(71), moodle.CourseModuleReq(999998),
		moodle.QuizBestGradeReq(71), moodle.QuizBestGradeReq(71), moodle.QuizBestGradeReq(71),
	}
	before := f.Requests
	res, err := ws.Run(t.Context(), reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range res {
		if (i == 0 || i == 2) != (r.Err != nil) {
			t.Errorf("answer %d: %v", i, r.Err)
		}
	}
	// Two batches (each stopped by a missing module, the second after a
	// best grade, which no id confirms and which is asked again on its
	// own), then three single calls; a third batch would have been one
	// request.
	if n := f.Requests - before; n != 6 {
		t.Errorf("%d HTTP requests, want 6", n)
	}
	if !ws.Batching() {
		t.Error("early stops turned batching off for the whole session")
	}
}

// A batch whose answer is over the size cap goes one by one; the session
// keeps batching.
func TestTooLargeBatchIsSplit(t *testing.T) {
	t.Parallel()
	for _, maxFns := range []int{7, 1} {
		f := testmoodle.New(t)
		d := &doer{maxFns: maxFns}
		ws := session(t, f, d)
		res, err := ws.Run(t.Context(), bestGrades(f, 20))
		if err != nil {
			t.Fatal(err)
		}
		checkGrades(t, res)
		if !ws.Batching() {
			t.Errorf("max %d: a batch over the cap turned batching off", maxFns)
		}
	}
}

// Without batching the requests run four at a time, answers in order.
// The first requests wait until four run at once, so a slow machine does
// not let one finish before the fourth starts.
func TestSingleCallsRunConcurrently(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Offer(moodle.BatchFunction, false)
	d := &doer{gather: 4, gathered: make(chan struct{})}
	ws := session(t, f, d)
	res, err := ws.Run(t.Context(), bestGrades(f, 12))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if p := d.peak(); p != 4 {
		t.Errorf("%d requests at once, want 4", p)
	}
	if ws.Requests != 12 {
		t.Errorf("Requests = %d", ws.Requests)
	}
}

// A context that ends stops the single calls; what was not asked carries
// the error, never an empty answer. The context ends when the second
// request starts; each of the other workers may have passed its check
// already and sends at most one more, so at most 2+3 requests go out,
// however the goroutines are scheduled.
func TestSingleCallsStopWithTheContext(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Offer(moodle.BatchFunction, false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := &doer{hold: 10 * time.Millisecond, cancelAt: 2, cancel: cancel}
	ws := session(t, f, d)
	res, err := ws.Run(ctx, bestGrades(f, 20))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v", err)
	}
	if n := d.sent.Load(); n > 5 {
		t.Errorf("%d requests sent after the context ended", n)
	}
	for i, r := range res {
		if r.Err == nil && r.Raw == nil {
			t.Errorf("answer %d is empty without an error", i)
		}
	}
}

// A refused token ends the single calls too.
func TestSingleCallsStopOnAuth(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Offer(moodle.BatchFunction, false)
	ws := open(t, f)
	bad := client().NewWS(ws.Base, "wrong-token-123", ws.Info)
	res, err := bad.Run(t.Context(), bestGrades(f, 10))
	if !errors.Is(err, moodle.ErrAuth) {
		t.Fatalf("Run = %v", err)
	}
	for i, r := range res {
		if r.Err == nil {
			t.Errorf("answer %d has no error", i)
		}
	}
}
