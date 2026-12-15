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
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// A site in maintenance mode answers the web service with the exception
// sitemaintenance: the site is unavailable, not refusing the request.
// Exceptions of a bad request or a broken answer (invalidparameter,
// invalidresponse, codingerror) are no refusal either: Moodle did not
// decide that the user may not see it.
func TestExceptionsThatAreNoRefusal(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.AllowInvalid = true
	const fn = "core_completion_get_course_completion_status"
	f.Offer(fn, true)
	ws := open(t, f)
	for _, c := range []struct {
		code, text string
	}{
		{"sitemaintenance", "unavailable right now"},
		{"invalidparameter", "(invalidparameter)"},
		{"invalidresponse", "(invalidresponse)"},
		{"codingerror", "(codingerror)"},
	} {
		f.Lock(func() {
			f.Extra[fn] = map[string]any{"exception": "moodle_exception", "errorcode": c.code, "message": "secret-msg"}
		})
		var out any
		err := ws.Call(t.Context(), fn, nil, &out)
		var me *moodle.Error
		if !errors.As(err, &me) || me.Code != c.code || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", c.code, err)
		}
		if moodle.Refused(err) || moodle.FeatureOff(err) {
			t.Errorf("%s reads as a refusal", c.code)
		}
		if err != nil && strings.Contains(err.Error(), "secret-msg") {
			t.Errorf("%s: Moodle's message leaks: %v", c.code, err)
		}
	}
	// A real refusal stays one.
	f.Lock(func() {
		f.Extra[fn] = map[string]any{"exception": "required_capability_exception", "errorcode": "nopermissions"}
	})
	var out any
	if err := ws.Call(t.Context(), fn, nil, &out); !moodle.Refused(err) {
		t.Errorf("nopermissions: %v", err)
	}
}

// A redirect on the token POST has its own text: the site moved, open it
// in a browser and use the address it ends on. It is still ErrNotMoodle.
func TestRedirectHasItsOwnText(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect} {
		ts := answer(t, status, "")
		_, err := client().Open(t.Context(), siteOf(t, ts), "tok-0123456789")
		if !errors.Is(err, moodle.ErrNotMoodle) ||
			err.Error() != "the address redirects; open the site in a browser and use the address it ends on" {
			t.Errorf("%d: %v", status, err)
		}
	}
}

// replacer answers the requests of one function with a fixed body and
// sends the rest to the fake; it can also cancel a context once a number
// of answers were read in full.
type replacer struct {
	inner    moodle.Doer
	function string
	body     string
	cancelAt int64
	cancel   context.CancelFunc
	answered atomic.Int64
}

func (d *replacer) Do(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	req.Body = io.NopCloser(bytes.NewReader(body))
	if d.function != "" && strings.Contains(string(body), "wsfunction="+d.function) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(d.body)), Request: req}, nil
	}
	resp, err := d.inner.Do(req)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(data))
	if n := d.answered.Add(1); d.cancel != nil && n == d.cancelAt {
		d.cancel()
	}
	return resp, err
}

func replaced(t *testing.T, f *testmoodle.Fake, d *replacer) *moodle.WS {
	t.Helper()
	ws := open(t, f)
	d.inner = netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }})
	return moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
}

// The batch call refused as a whole with "function missing" (an inner
// function the site does not know) turns batching off for the session,
// but the batch function is not noted as missing: the site has it.
func TestMissingFunctionInABatchKeepsTheBatchFunction(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	d := &replacer{function: moodle.BatchFunction,
		body: `{"exception":"dml_missing_record_exception","errorcode":"invalidrecord","message":"Can't find data record in database table external_functions."}`}
	ws := replaced(t, f, d)
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.QuizBestGradeReq(71), moodle.SubmissionStatusReq(61)})
	if err != nil || res[0].Err != nil || res[1].Err != nil {
		t.Fatalf("%v %v %v", err, res[0].Err, res[1].Err)
	}
	if !ws.Has(moodle.BatchFunction) || ws.Batching() {
		t.Errorf("has the batch function %v, batching %v", ws.Has(moodle.BatchFunction), ws.Batching())
	}
}

// Single calls that all got their answer return no error, even when the
// context ends right after the last answer.
func TestAnsweredSinglesIgnoreALaterEnd(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Offer(moodle.BatchFunction, false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := &replacer{cancelAt: 2, cancel: cancel}
	ws := replaced(t, f, d)
	res, err := ws.Run(ctx, []moodle.Req{moodle.QuizBestGradeReq(71), moodle.SubmissionStatusReq(61)})
	if err != nil || res[0].Err != nil || res[1].Err != nil {
		t.Errorf("%v %v %v", err, res[0].Err, res[1].Err)
	}
}

// endless is a body that never ends.
type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

type uncapped struct{}

func (uncapped) Do(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(endless{}), Request: req}, nil
}

// A host's Doer that does not cap the answer cannot make the client read
// without end: the client stops at its own cap.
func TestClientCapsAnUncappedDoer(t *testing.T) {
	t.Parallel()
	site, err := moodle.ParseSite("https://moodle.example.org", false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = moodle.New(uncapped{}).Open(t.Context(), site, "tok-0123456789")
	if !errors.Is(err, netguard.ErrTooLarge) {
		t.Errorf("uncapped answer: %v", err)
	}
}
