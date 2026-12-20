// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

func writeEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.pol.Write = true
	return e
}

func writes(e *env) int {
	n := 0
	e.f.Lock(func() { n = len(e.f.Writes) })
	return n
}

// preview runs a write tool without confirmation and checks nothing was sent.
func (e *env) preview(name, args string, c tools.Confirm) *tools.Pending {
	e.t.Helper()
	before := writes(e)
	a := e.call(name, args, c)
	if a.Err != "" || a.Pending == nil {
		e.t.Fatalf("%s %s: no preview: %q %s", name, args, a.Err, a.Value)
	}
	if writes(e) != before {
		e.t.Fatalf("%s wrote before the confirmation", name)
	}
	if a.Pending.Preview.Summary == "" || a.Pending.Expires.IsZero() {
		e.t.Errorf("%s preview: %+v", name, a.Pending)
	}
	return a.Pending
}

func withConfirm(args, token string) string {
	var m map[string]any
	_ = json.Unmarshal([]byte(args), &m)
	m["confirm"] = token
	b, _ := json.Marshal(m)
	return string(b)
}

func TestWriteToolsOffWithoutWrite(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, name := range []string{tools.ToolMarkDone, tools.ToolSaveSubmission, tools.ToolSubmit, tools.ToolForumPost} {
		if _, err := e.reg.Call(t.Context(), e.sess, e.pol, name, json.RawMessage(`{}`), tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
			t.Errorf("%s callable without Write: %v", name, err)
		}
	}
	if writes(e) != 0 {
		t.Error("something was written")
	}
}

func TestTokenConfirmationFlow(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	args := `{"cmid":502}`
	p := e.preview(tools.ToolMarkDone, args, tools.Confirm{})
	if !strings.HasPrefix(p.Token, "mc_") || p.State != "" {
		t.Fatalf("token: %+v", p)
	}
	// Other arguments with this token: refused, and the token is burned.
	a := e.call(tools.ToolMarkDone, withConfirm(`{"cmid":502,"done":false}`, p.Token), tools.Confirm{})
	if !strings.Contains(a.Err, "another call") || writes(e) != 0 {
		t.Fatalf("other args: %q", a.Err)
	}
	a = e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{})
	if !strings.Contains(a.Err, "unknown, used or expired") {
		t.Fatalf("burned token reused: %q", a.Err)
	}
	// A fresh token executes once.
	p = e.preview(tools.ToolMarkDone, args, tools.Confirm{})
	a = e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{})
	if a.Err != "" || !strings.Contains(string(a.Value), `"sent":true`) || writes(e) != 1 {
		t.Fatalf("confirmed write: %q %s", a.Err, a.Value)
	}
	w := e.f.Writes[0]
	if w.Function != moodle.FnCompletionManually || w.Params.Get("cmid") != "502" || w.Params.Get("completed") != "1" {
		t.Errorf("sent: %+v", w)
	}
	a = e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{})
	if a.Err == "" || writes(e) != 1 {
		t.Error("a token worked twice")
	}
	a = e.call(tools.ToolMarkDone, withConfirm(args, "mc_madeup"), tools.Confirm{})
	if a.Err == "" || writes(e) != 1 {
		t.Error("a made-up token worked")
	}
	a = e.call(tools.ToolMarkDone, `{"cmid":502,"confirm":true}`, tools.Confirm{})
	if !strings.Contains(a.Err, "confirm has the wrong type") {
		t.Errorf("confirm true: %q", a.Err)
	}
	// Another session cannot use the token.
	p = e.preview(tools.ToolMarkDone, args, tools.Confirm{})
	other := &tools.StaticSession{SiteURL: e.sess.SiteURL, TokenValue: testmoodle.Token}
	other.SiteURL = mustURL(t, strings.Replace(e.f.URL(), "127.0.0.1", "localhost", 1))
	if _, err := e.reg.Call(t.Context(), other, e.pol, tools.ToolMarkDone, json.RawMessage(withConfirm(args, p.Token)), tools.Confirm{}); err != nil {
		t.Fatal(err)
	}
	if writes(e) != 1 {
		t.Error("a token worked for another session")
	}
	// Audit outcomes.
	var outcomes []tools.Outcome
	for _, ev := range e.pol.events {
		outcomes = append(outcomes, ev.Outcome)
	}
	if !containsOutcome(outcomes, tools.OutcomePending) || !containsOutcome(outcomes, tools.OutcomeWritten) {
		t.Errorf("outcomes: %v", outcomes)
	}
}

func containsOutcome(l []tools.Outcome, o tools.Outcome) bool {
	for _, x := range l {
		if x == o {
			return true
		}
	}
	return false
}

func TestTokenExpires(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	now := time.Unix(testmoodle.Now, 0)
	clock := func() time.Time { return now }
	reg, err := tools.New(clientFor(), tools.Options{Now: clock, ConfirmTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	e.pol.Write = true
	p := e.preview(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{})
	now = now.Add(2 * time.Minute)
	a := e.call(tools.ToolMarkDone, withConfirm(`{"cmid":502}`, p.Token), tools.Confirm{})
	if !strings.Contains(a.Err, "expired") || writes(e) != 0 {
		t.Errorf("expired token: %q", a.Err)
	}
}

func TestMRTRConfirmationFlow(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	args := `{"discussionId":101,"replyToPostId":1002,"message":"Thanks!\nSee you <there>."}`
	p := e.preview(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR})
	if p.State == "" || p.Token != "" {
		t.Fatalf("state: %+v", p)
	}
	// Declined: nothing is sent.
	a := e.call(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: false})
	if a.Err != "" || !strings.Contains(string(a.Value), "declined") || writes(e) != 0 {
		t.Fatalf("decline: %q %s", a.Err, a.Value)
	}
	// A state is single-use, even after a decline.
	a = e.call(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if a.Err == "" || writes(e) != 0 {
		t.Fatal("a used state worked")
	}
	// Tampered state and changed arguments are refused.
	p = e.preview(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR})
	body, mac, _ := strings.Cut(p.State, ".")
	for _, bad := range []string{body + "." + strings.Repeat("A", len(mac)), "x" + p.State, "nonsense", body} {
		a = e.call(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR, State: bad, Answered: true, Accepted: true})
		if a.Err == "" || writes(e) != 0 {
			t.Fatalf("tampered state %q worked", bad)
		}
	}
	changed := strings.Replace(args, "Thanks!", "Thanks a lot!", 1)
	a = e.call(tools.ToolForumPost, changed, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if !strings.Contains(a.Err, "another call") || writes(e) != 0 {
		t.Fatalf("changed args: %q", a.Err)
	}
	// Accepted: sent once.
	p = e.preview(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR})
	a = e.call(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if a.Err != "" || writes(e) != 1 {
		t.Fatalf("accepted: %q", a.Err)
	}
	w := e.f.Writes[0]
	if w.Function != moodle.FnAddPost || w.Params.Get("postid") != "1002" ||
		w.Params.Get("message") != "<p>Thanks!<br>See you &lt;there&gt;.</p>" || w.Params.Get("subject") != "Re: Exam dates" {
		t.Errorf("sent: %+v", w.Params)
	}
	a = e.call(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if a.Err == "" || writes(e) != 1 {
		t.Error("state replayed")
	}
	// A state from another registry key does not verify.
	other, _ := tools.New(clientFor(), tools.Options{})
	p = e.preview(tools.ToolForumPost, args, tools.Confirm{Mode: tools.ModeMRTR})
	a2, _ := other.Call(t.Context(), e.sess, e.pol, tools.ToolForumPost, json.RawMessage(args), tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if a2.Err == "" || writes(e) != 1 {
		t.Error("a state verified under another key")
	}
}

func TestSharedConfirmKey(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	key := []byte(strings.Repeat("k", 32))
	store := tools.NewMemoryConfirmStore()
	a, _ := tools.New(clientFor(), tools.Options{ConfirmKey: key, ConfirmStore: store, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	b, _ := tools.New(clientFor(), tools.Options{ConfirmKey: key, ConfirmStore: store, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	e.reg = a
	p := e.preview(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{Mode: tools.ModeMRTR})
	e.reg = b
	ans := e.call(tools.ToolMarkDone, `{"cmid":502}`, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if ans.Err != "" || writes(e) != 1 {
		t.Errorf("a state of a sibling instance with the same key: %q", ans.Err)
	}
}

// confirmed runs a write through the token flow and returns the answer.
func (e *env) confirmed(name, args string) *tools.Answer {
	e.t.Helper()
	p := e.preview(name, args, tools.Confirm{})
	return e.call(name, withConfirm(args, p.Token), tools.Confirm{})
}

func TestMarkDoneChecks(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	e.fails(tools.ToolMarkDone, `{"cmid":503}`, "no manual completion")
	e.fails(tools.ToolMarkDone, `{"cmid":504}`, "no manual completion")
	e.fails(tools.ToolMarkDone, `{"cmid":0}`, "positive")
	e.fails(tools.ToolMarkDone, `{"cmid":999}`, "invalidrecord")
	e.pol.Courses = []int64{13}
	e.fails(tools.ToolMarkDone, `{"cmid":502}`, "not part")
	if a := e.confirmed(tools.ToolMarkDone, `{"cmid":601,"done":false}`); a.Err != "" || e.f.Writes[0].Params.Get("completed") != "0" {
		t.Errorf("undo: %q", a.Err)
	}
}

func TestSaveAndSubmit(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	p := e.preview(tools.ToolSaveSubmission, `{"assignmentId":61,"text":"My answer: 42"}`, tools.Confirm{})
	if !strings.Contains(p.Preview.Summary, "Sheet 1") {
		t.Errorf("preview: %+v", p.Preview)
	}
	a := e.call(tools.ToolSaveSubmission, withConfirm(`{"assignmentId":61,"text":"My answer: 42"}`, p.Token), tools.Confirm{})
	if a.Err != "" {
		t.Fatal(a.Err)
	}
	w := e.f.Writes[0]
	if w.Function != moodle.FnSaveSubmission || w.Params.Get("assignmentid") != "61" ||
		w.Params.Get("plugindata[onlinetext_editor][text]") != "<p>My answer: 42</p>" {
		t.Errorf("save: %+v", w.Params)
	}
	e.fails(tools.ToolSaveSubmission, `{"assignmentId":62,"text":"x"}`, "already")
	e.fails(tools.ToolSaveSubmission, `{"assignmentId":61,"text":""}`, "text")
	e.fails(tools.ToolSaveSubmission, `{"assignmentId":61,"text":"`+strings.Repeat("x", 60001)+`"}`, "text")
	e.fails(tools.ToolSaveSubmission, `{"assignmentId":4711,"text":"x"}`, "invalidrecord")

	p = e.preview(tools.ToolSubmit, `{"assignmentId":61}`, tools.Confirm{})
	if p.Preview.Warning == "" {
		t.Error("submit has no warning")
	}
	a = e.call(tools.ToolSubmit, withConfirm(`{"assignmentId":61}`, p.Token), tools.Confirm{})
	if a.Err != "" || e.f.Writes[1].Function != moodle.FnSubmitForGrading || e.f.Writes[1].Params.Get("acceptsubmissionstatement") != "1" {
		t.Fatalf("submit: %q %+v", a.Err, e.f.Writes)
	}
	e.fails(tools.ToolSubmit, `{"assignmentId":62}`, "already")
	e.fails(tools.ToolSubmit, `{"assignmentId":63}`, "nothing")
}

func TestForumPostChecks(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	a := e.confirmed(tools.ToolForumPost, `{"forumId":32,"courseId":12,"subject":"Study group","message":"Who joins?"}`)
	if a.Err != "" || e.f.Writes[0].Function != moodle.FnAddDiscussion || e.f.Writes[0].Params.Get("forumid") != "32" {
		t.Fatalf("discussion: %q %+v", a.Err, e.f.Writes)
	}
	e.fails(tools.ToolForumPost, `{"forumId":31,"courseId":12,"subject":"x","message":"y"}`, "announcements")
	e.fails(tools.ToolForumPost, `{"forumId":33,"courseId":12,"subject":"x","message":"y"}`, "this forum is not in that course")
	e.fails(tools.ToolForumPost, `{"forumId":32,"courseId":12,"message":"y"}`, "subject")
	e.fails(tools.ToolForumPost, `{"message":"y"}`, "discussionId")
	e.fails(tools.ToolForumPost, `{"discussionId":101,"message":""}`, "message")
	e.pol.Courses = []int64{13}
	e.fails(tools.ToolForumPost, `{"discussionId":101,"message":"hi"}`, "not part")
	if writes(e) != 1 {
		t.Error("a refused post was sent")
	}
}

func TestWriteFunctionMissing(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	e.f.Offer(moodle.FnCompletionManually, false)
	e.fails(tools.ToolMarkDone, `{"cmid":502}`, "does not offer")
}

// StaticPolicy's audit log has one line per call that ties a written
// write to its preview (course and preview hash) and names the outcome,
// while the text written, the confirm token and the Moodle token never
// reach it: the log is kept on disk where a token would outlive the call.
func TestStaticPolicyAuditLogTiesWriteToPreview(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var buf bytes.Buffer
	pol := &tools.StaticPolicy{Write: true, Log: slog.New(slog.NewJSONHandler(&buf, nil))}
	call := func(args string) *tools.Answer {
		a, err := e.reg.Call(t.Context(), e.sess, pol, tools.ToolMarkDone, json.RawMessage(args), tools.Confirm{})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := call(`{"cmid":502}`)
	if a.Pending == nil {
		t.Fatalf("no preview: %q", a.Err)
	}
	if a = call(withConfirm(`{"cmid":502}`, a.Pending.Token)); a.Err != "" {
		t.Fatalf("confirmed write: %q", a.Err)
	}
	var lines []map[string]any
	for l := range strings.Lines(buf.String()) {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("log line %q: %v", l, err)
		}
		lines = append(lines, m)
	}
	if len(lines) != 2 {
		t.Fatalf("log lines: %s", buf.String())
	}
	pending, written := lines[0], lines[1]
	if pending["outcome"] != string(tools.OutcomePending) || written["outcome"] != string(tools.OutcomeWritten) {
		t.Errorf("outcomes: %v, %v", pending["outcome"], written["outcome"])
	}
	for _, l := range lines {
		if l["tool"] != tools.ToolMarkDone || l["group"] != string(tools.GroupWrite) || l["course"] != float64(12) {
			t.Errorf("line: %v", l)
		}
	}
	if pending["preview"] == nil || pending["preview"] != written["preview"] {
		t.Errorf("the written line is not tied to its preview: %v, %v", pending["preview"], written["preview"])
	}
	if strings.Contains(buf.String(), testmoodle.Token) || strings.Contains(buf.String(), "mc_") {
		t.Errorf("the log carries a token: %s", buf.String())
	}
}
