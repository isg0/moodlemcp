// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// answering is a site whose web service answers every request with
// status, content type and body.
func answering(t *testing.T, status int, ctype, body string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", ctype)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// A firewall or login page in front of the site refuses with an HTML
// page and a 4xx status: a fixed text that names the status class and
// the likely cause, never the page.
func TestRefusedWithAWebPage(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusForbidden, http.StatusUnauthorized, http.StatusTooManyRequests} {
		ts := answering(t, status, "text/html; charset=utf-8",
			"<!DOCTYPE html><html><body><h1>Access denied by WAF-secret-rule-17</h1></body></html>")
		_, err := client().Open(t.Context(), siteOf(t, ts), "tok-0123456789")
		var me *moodle.Error
		if !errors.As(err, &me) || me.Code != "refused" || !strings.Contains(err.Error(), "a firewall or login page may be in front of Moodle") {
			t.Errorf("HTTP %d: %v", status, err)
		}
		if err != nil && (strings.Contains(err.Error(), "<") || strings.Contains(err.Error(), "WAF")) {
			t.Errorf("HTTP %d: the page leaks into the error: %v", status, err)
		}
	}
}

// A web service exception that comes with a 4xx status is read as the
// exception it is (here: the token has no access to the service).
func TestRefusedWithAnException(t *testing.T) {
	t.Parallel()
	ts := answering(t, http.StatusForbidden, "application/json",
		`{"exception":"webservice_access_exception","errorcode":"accessexception","message":"Access control exception"}`)
	_, err := client().Open(t.Context(), siteOf(t, ts), "tok-0123456789")
	if !errors.Is(err, moodle.ErrAuth) || !strings.Contains(err.Error(), "mobile app service off") {
		t.Errorf("403 with an exception: %v", err)
	}
}

// Refused tells Moodle's own refusal of one request (and a function the
// site does not offer) apart from a read that failed: a web page, a
// refused token or an error of the way there.
func TestRefusedTellsARefusalFromAFailedRead(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Lock(func() { f.Missing[moodle.FnQuizBestGrade] = true })
	ws := open(t, f)
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.CourseModuleReq(999999), moodle.QuizBestGradeReq(71)})
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range res {
		if !moodle.Refused(r.Err) {
			t.Errorf("answer %d: a refusal is not Refused: %v", i, r.Err)
		}
	}
	for _, err := range []error{nil, moodle.ErrNotMoodle, moodle.ErrAuth, errors.New("connection reset")} {
		if moodle.Refused(err) {
			t.Errorf("%v is Refused", err)
		}
	}
	ts := answering(t, http.StatusOK, "application/json", `{"exception":"moodle_exception","errorcode":"invalidtoken"}`)
	if _, err := client().Open(t.Context(), siteOf(t, ts), "tok-0123456789"); err == nil || moodle.Refused(err) {
		t.Errorf("a refused token is Refused: %v", err)
	}
}
