// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

func client() *moodle.Client {
	return moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
}

func open(t *testing.T, f *testmoodle.Fake) *moodle.WS {
	t.Helper()
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := client().Open(context.Background(), site, testmoodle.Token)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestParseSite(t *testing.T) {
	for raw, want := range map[string]string{
		"moodle.example.org":          "https://moodle.example.org",
		" https://m.example.org/lms/": "https://m.example.org/lms",
	} {
		u, err := moodle.ParseSite(raw, false)
		if err != nil || u.String() != want {
			t.Errorf("ParseSite(%q) = %v, %v; want %s", raw, u, err, want)
		}
	}
	for _, raw := range []string{"", "http://m.example.org", "https://u:p@m.example.org", "https://m.example.org/?x=1", "https://m.example.org/#f", "ftp://x"} {
		if _, err := moodle.ParseSite(raw, false); err == nil {
			t.Errorf("ParseSite(%q) accepted", raw)
		}
	}
	if _, err := moodle.ParseSite("http://127.0.0.1:8080", true); err != nil {
		t.Error("allowHTTP refused http")
	}
}

func TestOpenAndAuth(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	if ws.Info.UserID != testmoodle.UserID || !ws.Batching() || !ws.Has(moodle.FnContents) {
		t.Fatalf("site info: %+v", ws.Info.UserID)
	}
	if s := ws.String() + ws.GoString(); strings.Contains(s, testmoodle.Token) {
		t.Error("WS prints its token")
	}
	site, _ := moodle.ParseSite(f.URL(), true)
	_, err := client().Open(context.Background(), site, "wrong-token-123")
	if !errors.Is(err, moodle.ErrAuth) {
		t.Fatalf("wrong token: %v", err)
	}
}

func TestRunBatchesInOrderBeyondTen(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() {
		for i := range 30 {
			f.BestGrades[int64(1000+i)] = float64(i)
		}
	})
	var reqs []moodle.Req
	for i := range 30 {
		reqs = append(reqs, moodle.QuizBestGradeReq(int64(1000+i)))
	}
	before := f.Requests
	res, err := ws.Run(context.Background(), reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range res {
		g, err := moodle.QuizBestGrade(r)
		if err != nil || g == nil || *g != float64(i) {
			t.Fatalf("answer %d misaligned: %v %v", i, g, err)
		}
	}
	if n := f.Requests - before; n != 2 {
		t.Errorf("30 requests took %d HTTP requests, want 2 batches", n)
	}
	// The fake answers in body order; the body must list 0..24 in order.
	first := f.BatchOrders[len(f.BatchOrders)-2]
	if len(first) != 25 {
		t.Fatalf("first batch has %d", len(first))
	}
}

func TestRunStopsAndContinuesAfterFailure(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	reqs := []moodle.Req{
		moodle.QuizBestGradeReq(71),
		moodle.CourseModuleReq(999999), // no such module: Moodle stops the batch here
		moodle.QuizBestGradeReq(71),
	}
	res, err := ws.Run(context.Background(), reqs)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Err != nil || res[1].Err == nil || res[2].Err != nil {
		t.Fatalf("results: %v / %v / %v", res[0].Err, res[1].Err, res[2].Err)
	}
	var me *moodle.Error
	if !errors.As(res[1].Err, &me) || me.Code != "invalidrecord" || moodle.FeatureOff(res[1].Err) {
		t.Errorf("missing record error: %#v", res[1].Err)
	}
}

func TestRunWithoutBatchingAndMissingFunction(t *testing.T) {
	f := testmoodle.New(t)
	f.Offer(moodle.BatchFunction, false)
	f.Lock(func() { f.Missing[moodle.FnQuizBestGrade] = true })
	ws := open(t, f)
	res, err := ws.Run(context.Background(), []moodle.Req{moodle.QuizBestGradeReq(71), moodle.UserGroupsReq(12, 42)})
	if err != nil {
		t.Fatal(err)
	}
	if !moodle.FeatureOff(res[0].Err) || ws.Has(moodle.FnQuizBestGrade) {
		t.Errorf("a missing function is not turned off: %v", res[0].Err)
	}
	if res[1].Err != nil {
		t.Errorf("single call: %v", res[1].Err)
	}
	if err := ws.Need(moodle.FnQuizBestGrade); err == nil {
		t.Error("Need passes a function turned off")
	}
}

func TestBatchFallsBackWhenBatchingIsRefused(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	f.Lock(func() { f.Missing[moodle.BatchFunction] = true })
	res, err := ws.Run(context.Background(), []moodle.Req{moodle.QuizBestGradeReq(71)})
	if err != nil || res[0].Err != nil || ws.Batching() {
		t.Fatalf("fallback: %v %v", err, res[0].Err)
	}
}

func TestDecodeSectionsLenient(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	var raw json.RawMessage
	if err := ws.One(context.Background(), moodle.ContentsReq(12, 0), &raw); err != nil {
		t.Fatal(err)
	}
	secs, err := moodle.DecodeSections(moodle.Res{Function: moodle.FnContents, Raw: raw})
	if err != nil {
		t.Fatal(err)
	}
	if len(secs) != 2 || len(secs[0].Modules) != 3 {
		t.Fatalf("sections: %d", len(secs))
	}
	if p := moodle.Problems(secs); len(p) != 1 || p[0] != "completiondata" {
		t.Errorf("problems: %v", p)
	}
	// Sections keyed by position (PHP's list with gaps) and broken answers.
	keyed := `{"1":{"id":2,"name":"B","section":1},"0":{"id":1,"name":"A","section":0}}`
	secs, err = moodle.DecodeSections(moodle.Res{Function: moodle.FnContents, Raw: json.RawMessage(keyed)})
	if err != nil || len(secs) != 2 || secs[0].Name != "A" {
		t.Fatalf("keyed: %v %v", secs, err)
	}
	for _, bad := range []string{`[{"id":"x"`, `{"1":[]}`, `[`, `"text"`} {
		if _, err := moodle.DecodeSections(moodle.Res{Function: moodle.FnContents, Raw: json.RawMessage(bad)}); err == nil {
			t.Errorf("accepted %s", bad)
		} else if strings.Contains(err.Error(), "text") && bad == `"text"` && strings.Contains(err.Error(), `"text"`) {
			t.Errorf("error quotes the answer: %v", err)
		}
	}
}

func TestCheckReadOnly(t *testing.T) {
	ok := []string{"core_course_get_contents", "gradereport_user_get_grade_items", "core_calendar_get_action_events_by_timesort",
		"core_course_get_updates_since", "mod_bigbluebuttonbn_get_recordings", "mod_quiz_get_user_best_grade"}
	for _, fn := range ok {
		if err := moodle.CheckReadOnly(fn); err != nil {
			t.Errorf("%s refused", fn)
		}
	}
	denied := []string{
		"core_enrol_get_enrolled_users", "core_user_get_users_by_field", "core_message_get_messages", //nolint:misspell // British on purpose: Moodle function names
		"tool_mobile_get_autologin_key", "mod_assign_save_submission", "mod_assign_submit_for_grading",
		"mod_forum_add_discussion_post", "core_completion_update_activity_completion_status_manually",
		"mod_quiz_get_attempt_data", "mod_assign_get_grades", "core_course_delete_courses", "mod_foo_get_things",
		"core_files_get_files", "Core_Course_Get_Contents", "core_course_get_contents;drop", "",
	}
	for _, fn := range denied {
		if moodle.CheckReadOnly(fn) == nil {
			t.Errorf("%s allowed", fn)
		}
	}
}

func TestDenyWordsBeatTheAllowlist(t *testing.T) {
	// A name on the allowlist that carries a write word is still refused.
	moodle.ReadOnlyFunctions["mod_forum_get_set_things"] = true
	moodle.ReadOnlyFunctions["core_auth_get_x"] = true
	moodle.ReadOnlyFunctions["mod_x_save_get_y"] = true
	t.Cleanup(func() {
		delete(moodle.ReadOnlyFunctions, "mod_forum_get_set_things")
		delete(moodle.ReadOnlyFunctions, "core_auth_get_x")
		delete(moodle.ReadOnlyFunctions, "mod_x_save_get_y")
	})
	for _, fn := range []string{"mod_forum_get_set_things", "core_auth_get_x", "mod_x_save_get_y"} {
		if moodle.CheckReadOnly(fn) == nil {
			t.Errorf("%s allowed", fn)
		}
	}
}

func TestClassifyAndWriteAllowlist(t *testing.T) {
	cases := map[string]moodle.Access{
		"core_course_get_contents":           moodle.AccessRead,
		moodle.FnSaveSubmission:              moodle.AccessWrite,
		moodle.FnAddPost:                     moodle.AccessWrite,
		"core_message_send_instant_messages": moodle.AccessDenied,
		"core_enrol_get_enrolled_users":      moodle.AccessDenied, //nolint:misspell // British on purpose: Moodle function name
	}
	for fn, want := range cases {
		if got := moodle.Classify(fn); got != want {
			t.Errorf("Classify(%s) = %s, want %s", fn, got, want)
		}
	}
	for fn := range moodle.WriteFunctions {
		if moodle.CheckReadOnly(fn) == nil {
			t.Errorf("write function %s passes the read check", fn)
		}
		if moodle.DeniedReason(fn) != "" {
			t.Errorf("write function %s has a deny reason", fn)
		}
	}
	if moodle.CheckWrite("core_course_delete_courses") == nil || moodle.CheckWrite("core_course_get_contents") == nil {
		t.Error("CheckWrite allows functions off the write allowlist")
	}
	for fn, want := range map[string]string{
		"core_enrol_get_enrolled_users":  "participant", //nolint:misspell // British on purpose: Moodle function name
		"core_message_get_conversations": "core_message",
		"mod_foo_delete_thing":           "delete",
		"mod_foo_get_bar":                "allowlist",
	} {
		if r := moodle.DeniedReason(fn); !strings.Contains(r, want) {
			t.Errorf("DeniedReason(%s) = %q", fn, r)
		}
	}
}

func TestRedact(t *testing.T) {
	tok := testmoodle.Token
	raw := json.RawMessage(`{"token":"` + tok + `","Wstoken":"x","privatetoken":"p","nested":{"sesskey":"s","url":"https://m.example.org/webservice/pluginfile.php/1/a.pdf?token=` + tok + `&forcedownload=1"},
		"file":"https://m.example.org/tokenpluginfile.php/` + tok + `/1/a.pdf","text":"see https://u:pw@m.example.org/x?wstoken=abc&id=2 and ` + tok + `","n":12345678901234567890,
		"list":["/tokenpluginfile.php/abc/1/b.pdf in text"]}`)
	out, err := moodle.Redact(raw, tok)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, bad := range []string{tok, "wstoken", "privatetoken", "sesskey", "Wstoken", "u:pw", "tokenpluginfile"} {
		if strings.Contains(s, bad) {
			t.Errorf("redacted answer still holds %q: %s", bad, s)
		}
	}
	for _, good := range []string{"/pluginfile.php/1/a.pdf", "forcedownload=1", "id=2", "12345678901234567890", "[redacted]"} {
		if !strings.Contains(s, good) {
			t.Errorf("redacted answer lost %q: %s", good, s)
		}
	}
	if _, err := moodle.Redact(json.RawMessage(`{`)); err == nil {
		t.Error("broken JSON accepted")
	}
	if moodle.RedactURL("::not a url") == "" {
		t.Error("RedactURL dropped an unparsable string")
	}
}

func TestFormParamsAndTokenParam(t *testing.T) {
	var args map[string]any
	dec := json.NewDecoder(strings.NewReader(`{"courseid":12,"events":{"courseids":[1,2]},"flag":true,"off":false,"name":"x","none":null}`))
	dec.UseNumber()
	if err := dec.Decode(&args); err != nil {
		t.Fatal(err)
	}
	v, err := moodle.FormParams(args)
	if err != nil {
		t.Fatal(err)
	}
	want := url.Values{"courseid": {"12"}, "events[courseids][0]": {"1"}, "events[courseids][1]": {"2"}, "flag": {"1"}, "off": {"0"}, "name": {"x"}}
	if v.Encode() != want.Encode() {
		t.Errorf("FormParams = %s", v.Encode())
	}
	if v, _ := moodle.FormParams(map[string]any{"f": 1.5}); v.Get("f") != "1.5" {
		t.Error("float")
	}
	bads := []map[string]any{
		{"bad name": 1}, {"a": map[string]any{"b[c]": 1}}, {"a": strings.Repeat("x", 2001)},
		{"a": map[string]any{"b": map[string]any{"c": map[string]any{"d": map[string]any{"e": map[string]any{"f": 1}}}}}},
		{"a": struct{}{}},
	}
	for _, b := range bads {
		if _, err := moodle.FormParams(b); err == nil {
			t.Errorf("accepted %v", b)
		}
	}
	many := map[string]any{}
	list := make([]any, 201)
	for i := range list {
		list[i] = strconv.Itoa(i)
	}
	many["l"] = list
	if _, err := moodle.FormParams(many); err == nil {
		t.Error("201 arguments accepted")
	}
	for _, k := range []string{"wstoken", "WSFUNCTION", "token[0]", "moodlewsrestformat", "sesskey", "password"} {
		if !moodle.TokenParam(k) {
			t.Errorf("TokenParam(%s) = false", k)
		}
	}
	if moodle.TokenParam("courseid") {
		t.Error("courseid is no token")
	}
}

func TestHTMLTextAndClip(t *testing.T) {
	got := moodle.HTMLText("<p>Hello&nbsp;<b>World</b></p><p>Line\u0007 two</p><br><br>")
	if got != "Hello World\nLine two" {
		t.Errorf("HTMLText = %q", got)
	}
	if moodle.Clip("äöü", 2) != "äö" || moodle.Clip("ab", 5) != "ab" {
		t.Error("Clip")
	}
}

func TestWriteGate(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	if _, err := ws.Write(context.Background(), moodle.Req{Function: "core_course_get_contents"}); !errors.Is(err, moodle.ErrNotWritable) {
		t.Errorf("a read function went through Write: %v", err)
	}
	f.Offer(moodle.FnAddPost, false)
	ws = open(t, f)
	if _, err := ws.Write(context.Background(), moodle.AddPostReq(1, "s", "m")); err == nil {
		t.Error("a function the site does not offer was written")
	}
	raw, err := ws.Write(context.Background(), moodle.CompletionReq(502, true))
	if err != nil || !strings.Contains(string(raw), "status") {
		t.Fatalf("write: %s %v", raw, err)
	}
	if len(f.Writes) != 1 || f.Writes[0].Params.Get("completed") != "1" || f.Writes[0].Params.Get("wstoken") != "" {
		t.Errorf("writes: %+v", f.Writes)
	}
}

func TestErrors(t *testing.T) {
	f := testmoodle.New(t)
	ws := open(t, f)
	var out any
	err := ws.Call(context.Background(), "core_nothing_get_x", nil, &out)
	if !moodle.FeatureOff(err) || !strings.Contains(err.Error(), "accessexception") {
		t.Errorf("refused: %v", err)
	}
	f.Lock(func() { f.Extra["mod_page_get_pages_by_courses"] = "oops" })
	f.Lock(func() { f.Extra["core_course_get_recent_courses"] = []any{1, 2} })
	f.Offer("core_course_get_recent_courses", true)
	var bad struct{ X string }
	err = ws.Call(context.Background(), "core_course_get_recent_courses", nil, &bad)
	if err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Errorf("unreadable: %v", err)
	}
	if moodle.FeatureOff(errors.New("x")) {
		t.Error("FeatureOff on a plain error")
	}
}
