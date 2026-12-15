// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// interceptWrites puts a proxy in front of the fake: a call of the write
// function fn reaches the fake (so it is recorded as sent) and its answer
// is replaced by answer's. The session then talks to the proxy.
func interceptWrites(t *testing.T, e *env, fn string, answer func(w http.ResponseWriter)) {
	t.Helper()
	target, err := url.Parse(e.f.URL())
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		if form.Get("wsfunction") != fn {
			proxy.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, r)
		answer(w)
	}))
	t.Cleanup(srv.Close)
	site, err := moodle.ParseSite(srv.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	e.sess = &tools.StaticSession{SiteURL: site, TokenValue: e.sess.TokenValue}
}

func TestWriteRefusedByMoodleIsNotAccepted(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	interceptWrites(t, e, moodle.FnCompletionManually, func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"status":false,"warnings":[{"item":"cm","warningcode":"nopermission<script>","message":"secret text"}]}`)
	})
	a := e.confirmed(tools.ToolMarkDone, `{"cmid":502}`)
	if a.Err != "" {
		t.Fatalf("refused write: %q", a.Err)
	}
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	if v["sent"] != true || v["accepted"] != false || list(v["moodleWarnings"])[0] != "nopermissionscript" {
		t.Errorf("answer: %s", a.Value)
	}
	if strings.Contains(string(a.Value), "secret text") {
		t.Error("Moodle's warning message was passed on")
	}
}

func TestWriteAcceptedWithoutWarnings(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	a := e.confirmed(tools.ToolMarkDone, `{"cmid":502}`)
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	if a.Err != "" || v["accepted"] != true || v["moodleWarnings"] != nil {
		t.Errorf("answer: %q %s", a.Err, a.Value)
	}
	// Warnings alone (status not false) are not an acceptance either.
	e = writeEnv(t)
	interceptWrites(t, e, moodle.FnAddDiscussion, func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"discussionid":0,"warnings":[{"warningcode":"cannotcreatediscussion"}]}`)
	})
	a = e.confirmed(tools.ToolForumPost, `{"forumId":32,"courseId":12,"subject":"Study group","message":"Who joins?"}`)
	v = nil
	_ = json.Unmarshal(a.Value, &v)
	if a.Err != "" || v["accepted"] != false || list(v["moodleWarnings"])[0] != "cannotcreatediscussion" {
		t.Errorf("warnings: %q %s", a.Err, a.Value)
	}
}

func TestWriteMayHaveBeenApplied(t *testing.T) {
	t.Parallel()
	const want = "the write may have been applied; check Moodle before trying again"
	// An unreadable answer after the request was sent.
	e := writeEnv(t)
	interceptWrites(t, e, moodle.FnCompletionManually, func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"status":tru`)
	})
	if a := e.confirmed(tools.ToolMarkDone, `{"cmid":502}`); !strings.Contains(a.Err, want) || writes(e) != 1 {
		t.Errorf("unreadable: %q", a.Err)
	}
	// No answer in time: the write is applied, its answer never comes
	// before the budget ends (it waits for the test's end, not for a
	// fixed time); the budget leaves the reads before it room on a loaded
	// machine.
	e = writeEnv(t)
	reg, err := tools.New(clientFor(), tools.Options{Timeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	release := make(chan struct{})
	interceptWrites(t, e, moodle.FnCompletionManually, func(http.ResponseWriter) { <-release })
	t.Cleanup(func() { close(release) }) // runs before the server closes
	if a := e.confirmed(tools.ToolMarkDone, `{"cmid":502}`); !strings.Contains(a.Err, want) {
		t.Errorf("timeout: %q", a.Err)
	}
	// Moodle's own refusal says so: nothing was applied.
	e = writeEnv(t)
	interceptWrites(t, e, moodle.FnCompletionManually, func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"exception":"moodle_exception","errorcode":"nopermissions","message":"x"}`)
	})
	if a := e.confirmed(tools.ToolMarkDone, `{"cmid":502}`); strings.Contains(a.Err, "may have been") || !strings.Contains(a.Err, "nopermissions") {
		t.Errorf("refusal: %q", a.Err)
	}
}

func TestChangedPreviewNeedsNewConfirmation(t *testing.T) {
	t.Parallel()
	rename := func(e *env, name string) {
		e.f.Lock(func() { e.f.Modules[502]["name"] = name })
	}
	// Token flow.
	e := writeEnv(t)
	p := e.preview(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{})
	rename(e, "Another activity")
	a := e.call(tools.ToolMarkDone, withConfirm(`{"cmid":502}`, p.Token), tools.Confirm{})
	if !strings.Contains(a.Err, "preview changed") || writes(e) != 0 {
		t.Fatalf("token, changed preview: %q, %d writes", a.Err, writes(e))
	}
	// MRTR flow.
	e = writeEnv(t)
	p = e.preview(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{Mode: tools.ModeMRTR})
	rename(e, "Another activity")
	a = e.call(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if !strings.Contains(a.Err, "preview changed") || writes(e) != 0 {
		t.Fatalf("MRTR, changed preview: %q, %d writes", a.Err, writes(e))
	}
	// An unchanged preview still goes through.
	p = e.preview(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{Mode: tools.ModeMRTR})
	a = e.call(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if a.Err != "" || writes(e) != 1 {
		t.Fatalf("unchanged: %q", a.Err)
	}
}
