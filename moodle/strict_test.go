// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// A site down for maintenance or behind a failing proxy answers with an
// HTML page and an HTTP error: a fixed text that says to try later,
// never the page.
func TestOutagePagesGiveAFixedText(t *testing.T) {
	for name, o := range map[string]*testmoodle.Outage{"maintenance": testmoodle.Maintenance(), "proxy": testmoodle.ProxyError()} {
		f := testmoodle.New(t)
		f.Outage = o
		site, _ := moodle.ParseSite(f.URL(), true)
		_, err := client().Open(context.Background(), site, testmoodle.Token)
		var me *moodle.Error
		if !errors.As(err, &me) || me.Code != "unavailable" || !strings.Contains(err.Error(), "try again later") {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), "<") || strings.Contains(err.Error(), "nginx")) {
			t.Errorf("%s: the page leaks into the error: %v", name, err)
		}
	}
}

// An HTML page in place of a web service answer, also mid-session and for
// a batch, is "not Moodle", not an unreadable answer.
func TestHTMLAnswerIsNotMoodle(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() {
		f.Outage = &testmoodle.Outage{Status: 200, Body: "<!DOCTYPE html><html><body>Sign in</body></html>",
			Functions: []string{moodle.BatchFunction, moodle.FnContents}}
	})
	var out any
	if err := ws.Call(context.Background(), moodle.FnContents, url.Values{"courseid": {"12"}}, &out); !errors.Is(err, moodle.ErrNotMoodle) {
		t.Errorf("single call: %v", err)
	}
	res, err := ws.Run(context.Background(), []moodle.Req{
		{Function: moodle.FnContents, Params: url.Values{"courseid": {"12"}}},
		{Function: moodle.FnContents, Params: url.Values{"courseid": {"13"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if !errors.Is(r.Err, moodle.ErrNotMoodle) {
			t.Errorf("batch answer: %v", r.Err)
		}
	}
}

// Moodle's debuginfo (a site with debugging on) never reaches an error,
// single or batched.
func TestDebugInfoNeverLeaks(t *testing.T) {
	f := testmoodle.New(t)
	f.Debug = true
	ws := open(t, f)
	var out any
	err := ws.Call(context.Background(), moodle.FnGradeItems, url.Values{"courseid": {"13"}}, &out)
	if err == nil || strings.Contains(err.Error(), "debuginfo") || strings.Contains(err.Error(), "mdl_user") {
		t.Errorf("single: %v", err)
	}
	res, err := ws.Run(context.Background(), []moodle.Req{
		{Function: moodle.FnGradeItems, Params: url.Values{"courseid": {"12"}}},
		{Function: moodle.FnGradeItems, Params: url.Values{"courseid": {"13"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res[1].Err == nil || strings.Contains(res[1].Err.Error(), "mdl_user") {
		t.Errorf("batched: %v", res[1].Err)
	}
}

// Parameters Moodle does not declare are refused with its
// invalid_parameter_exception: the error has the code, never the name or
// value sent.
func TestInvalidParametersAreRefused(t *testing.T) {
	f := testmoodle.New(t)
	f.AllowInvalid = true
	f.Debug = true
	ws := open(t, f)
	var out any
	for _, p := range []url.Values{
		{"courseid": {"12"}, "planted_name": {"x"}}, // unknown
		{},                              // courseid missing
		{"courseid": {"planted-value"}}, // not an integer
	} {
		err := ws.Call(context.Background(), moodle.FnContents, p, &out)
		var me *moodle.Error
		if !errors.As(err, &me) || me.Code != "invalidparameter" || strings.Contains(err.Error(), "planted") {
			t.Errorf("%v: %v", p, err)
		}
	}
	res, err := ws.Run(context.Background(), []moodle.Req{
		{Function: moodle.FnContents, Params: url.Values{"courseid": {"12"}}},
		{Function: moodle.FnContents, Params: url.Values{"courseid": {"12"}, "planted_name": {"x"}}},
	})
	if err != nil || res[0].Err != nil || res[1].Err == nil || strings.Contains(res[1].Err.Error(), "planted") {
		t.Errorf("batched: %v %v %v", err, res[0].Err, res[1].Err)
	}
	if len(f.Invalid) != 4 {
		t.Errorf("refused calls recorded: %q", f.Invalid)
	}
}
