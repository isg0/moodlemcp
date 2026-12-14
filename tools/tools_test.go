// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// recPolicy is a StaticPolicy that keeps the audit events.
type recPolicy struct {
	tools.StaticPolicy
	mu     sync.Mutex
	events []tools.Event
	refuse error
}

func (p *recPolicy) AfterCall(_ context.Context, e tools.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, e)
}

func (p *recPolicy) BeforeCall(ctx context.Context, t *tools.Tool) error {
	if p.refuse != nil {
		return p.refuse
	}
	return p.StaticPolicy.BeforeCall(ctx, t)
}

type env struct {
	t    *testing.T
	f    *testmoodle.Fake
	reg  *tools.Registry
	sess *tools.StaticSession
	pol  *recPolicy
}

func newEnv(t *testing.T) *env {
	t.Helper()
	f := testmoodle.New(t)
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, tools.Options{Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, f: f, reg: reg, sess: &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, pol: &recPolicy{}}
}

// call runs a tool and fails the test on a missing tool or a leaked token.
func (e *env) call(name, args string, c tools.Confirm) *tools.Answer {
	e.t.Helper()
	a, err := e.reg.Call(e.t.Context(), e.sess, e.pol, name, json.RawMessage(args), c)
	if err != nil {
		e.t.Fatalf("%s: %v", name, err)
	}
	all, _ := json.Marshal(a)
	if strings.Contains(string(all), testmoodle.Token) {
		e.t.Fatalf("%s leaked the token: %s", name, all)
	}
	return a
}

// ok runs a read tool and decodes its answer.
func (e *env) ok(name, args string) map[string]any {
	e.t.Helper()
	a := e.call(name, args, tools.Confirm{})
	if a.Err != "" || a.Pending != nil {
		e.t.Fatalf("%s %s: %q", name, args, a.Err)
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		e.t.Fatal(err)
	}
	if v["stored"] != false {
		e.t.Errorf("%s: stored is not false", name)
	}
	return v
}

func (e *env) fails(name, args, want string) {
	e.t.Helper()
	a := e.call(name, args, tools.Confirm{})
	if a.Err == "" || !strings.Contains(a.Err, want) {
		e.t.Errorf("%s %s: error %q, want %q", name, args, a.Err, want)
	}
}

func list(v any) []any { l, _ := v.([]any); return l }

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

func TestRegistryShape(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	all := e.reg.Tools()
	groups := map[tools.Group]int{}
	for _, tl := range all {
		groups[tl.Group]++
		if tl.InputSchema["type"] != "object" || tl.Description == "" {
			t.Errorf("%s: schema or description missing", tl.Name)
		}
		if tl.Group == tools.GroupWrite {
			if !tl.Annotations.Destructive || tl.Annotations.ReadOnly {
				t.Errorf("%s: write annotations", tl.Name)
			}
			if _, ok := obj(tl.InputSchema["properties"])["confirm"]; !ok {
				t.Errorf("%s: no confirm argument", tl.Name)
			}
		} else if !tl.Annotations.ReadOnly || tl.Annotations.Destructive {
			t.Errorf("%s: read annotations", tl.Name)
		}
	}
	// Every tool is in one of the four groups, each group has tools.
	if groups[tools.GroupRead]+groups[tools.GroupTeach]+groups[tools.GroupDiscovery]+groups[tools.GroupWrite] != len(all) {
		t.Errorf("tools outside the groups: %v", groups)
	}
	for _, g := range []tools.Group{tools.GroupRead, tools.GroupTeach, tools.GroupDiscovery, tools.GroupWrite} {
		if groups[g] == 0 {
			t.Errorf("group %s is empty", g)
		}
	}
	// Read-only: everything but the writes. A course limit with writes:
	// everything but the generic call.
	if n := len(e.reg.Allowed(&tools.StaticPolicy{})); n != len(all)-groups[tools.GroupWrite] {
		t.Errorf("read-only policy allows %d of %d tools", n, len(all))
	}
	if n := len(e.reg.Allowed(&tools.StaticPolicy{Write: true, Courses: []int64{12}})); n != len(all)-1 {
		t.Errorf("scoped write policy allows %d of %d tools", n, len(all))
	}
	if _, ok := e.reg.Lookup(tools.ToolListFunctions); !ok {
		t.Error("Lookup")
	}
	if err := e.reg.Add(&tools.Tool{Name: tools.ToolListFunctions, InputSchema: map[string]any{"type": "object"},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return nil, nil
		}}); err == nil {
		t.Error("duplicate accepted")
	}
	if err := e.reg.Add(&tools.Tool{Name: "x"}); err == nil {
		t.Error("tool without handler accepted")
	}
	if err := e.reg.Add(&tools.Tool{Name: "w", Group: tools.GroupWrite, InputSchema: map[string]any{"type": "object"}, Annotations: tools.Annotations{ReadOnly: true},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return nil, nil
		}}); err == nil {
		t.Error("read-only write tool accepted")
	}
	if _, err := tools.New(nil, tools.Options{ConfirmKey: []byte("short")}); err == nil {
		t.Error("short confirm key accepted")
	}
}

func TestSiteHeaderAndCourses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// moodle_list_functions starts with what moodle_site_info gave, also
	// with a filter that lists nothing.
	for _, args := range []string{`{}`, `{"filter":"nothing_matches_this"}`} {
		v := e.ok(tools.ToolListFunctions, args)
		u := obj(v["user"])
		if v["site"] != "Fake Moodle" || v["siteUrl"] == nil || v["release"] != "4.5.2+ (Build: 20250221)" || v["version"] == nil ||
			v["lang"] != "en" || u["id"] != float64(42) || u["fullName"] == nil || u["username"] == nil ||
			v["callable"] != float64(len(testmoodle.AllFunctions())) || v["batching"] != true {
			t.Errorf("site header %s: %v", args, v)
		}
	}
	if strings.Contains(string(e.call(tools.ToolListFunctions, "", tools.Confirm{}).Value), "privkey") {
		t.Error("the site header hands out the private access key")
	}
	v := e.ok(tools.ToolMyCourses, `{}`)
	if v["count"] != float64(2) {
		t.Errorf("courses: %v", v["count"])
	}
	c := obj(list(v["courses"])[0])
	if c["fullName"] != "Algorithms and Data Structures" || c["summary"] != "Lecture Monday 10:00" || c["gradesShown"] != true {
		t.Errorf("course: %v", c)
	}
	if v = e.ok(tools.ToolMyCourses, `{"includeHidden":true}`); v["count"] != float64(3) {
		t.Errorf("hidden: %v", v["count"])
	}
	e.pol.Courses = []int64{13}
	if v = e.ok(tools.ToolMyCourses, `{}`); v["count"] != float64(1) {
		t.Errorf("scoped: %v", v["count"])
	}
	e.fails(tools.ToolMyCourses, `{"bogus":1}`, "invalid arguments")
}

func TestCourseContents(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolCourseContents, `{"courseId":12}`)
	secs := list(v["sections"])
	if len(secs) != 2 {
		t.Fatalf("sections: %d", len(secs))
	}
	mods := list(obj(secs[0])["activities"])
	file := obj(list(obj(mods[1])["files"])[0])
	if url, _ := file["url"].(string); strings.Contains(url, "token=") || !strings.Contains(url, "forcedownload=1") {
		t.Errorf("file url: %v", url)
	}
	if obj(mods[1])["completion"] == nil || obj(mods[2])["completion"] != nil {
		t.Errorf("completion: %v / %v", obj(mods[1])["completion"], obj(mods[2])["completion"])
	}
	if lo := list(v["leftOut"]); len(lo) != 1 {
		t.Errorf("leftOut: %v", v["leftOut"])
	}
	sheet := obj(list(obj(list(obj(secs[1])["activities"])[0])["files"])[0])
	if u := sheet["url"].(string); !strings.Contains(u, "/pluginfile.php/9/mod_assign") {
		t.Errorf("tokenpluginfile url: %v", u)
	}
	if obj(list(obj(secs[1])["activities"])[1])["open"] != false || obj(secs[1])["restriction"] == nil {
		t.Error("restriction or open missing")
	}
	v = e.ok(tools.ToolCourseContents, `{"courseId":12,"moduleId":504,"includeText":false}`)
	if len(list(v["sections"])) != 1 || obj(list(v["sections"])[0])["summary"] != nil {
		t.Errorf("one module: %v", v)
	}
	e.fails(tools.ToolCourseContents, `{"courseId":0}`, "positive")
	e.pol.Courses = []int64{13}
	calls := e.f.Count(moodle.FnContents)
	e.fails(tools.ToolCourseContents, `{"courseId":12}`, "not part")
	if e.f.Count(moodle.FnContents) != calls {
		t.Error("an out-of-scope course reached Moodle")
	}
}

func TestAssignments(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolAssignments, `{}`)
	as := list(v["assignments"])
	if len(as) != 3 {
		t.Fatalf("assignments: %d", len(as))
	}
	a := obj(as[0])
	if a["name"] != "Sheet 1" || a["intro"] != "Solve all tasks." || obj(a["status"])["submission"] != "draft" {
		t.Errorf("sheet 1: %v", a)
	}
	if st := obj(obj(as[1])["status"]); st["grade"] != "8,00 / 10,00" || st["grading"] != "graded" {
		t.Errorf("graded: %v", st)
	}
	v = e.ok(tools.ToolAssignments, `{"courseId":13,"withStatus":false}`)
	if as := list(v["assignments"]); len(as) != 1 || obj(as[0])["status"] != nil {
		t.Errorf("one course, no status: %v", v)
	}
	e.fails(tools.ToolAssignments, `{"courseId":77}`, "not enrolled")
	e.pol.Courses = []int64{12}
	e.fails(tools.ToolAssignments, `{"courseId":77}`, "not part")
	e.pol.Courses = []int64{12, 77}
	e.fails(tools.ToolAssignments, `{"courseId":77}`, "not enrolled")
	e.fails(tools.ToolAssignments, `{"courseId":-1}`, "positive")
}

func TestGrades(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`)
	items := list(obj(list(v["courses"])[0])["lines"])
	if len(items) != 1 {
		t.Fatalf("items (hidden left out): %d", len(items))
	}
	g := obj(items[0])
	if g["average"] != "6,50" || g["rank"] != float64(3) || g["users"] != float64(120) || g["feedback"] != "Good work" || g["gradedAt"] == nil {
		t.Errorf("grade item: %v", g)
	}
	if c := obj(list(e.ok(tools.ToolGradeSum, `{"courseId":13}`)["courses"])[0]); !strings.Contains(c["error"].(string), "nopermissiontoviewgrades") {
		t.Errorf("refused grades: %v", c)
	}
}

func TestCalendar(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolCalendar, `{}`)
	evs := list(v["events"])
	if len(evs) != 3 || obj(evs[0])["name"] != "DB lab" {
		t.Fatalf("events: %v", evs)
	}
	if strings.Contains(string(e.call(tools.ToolCalendar, `{}`, tools.Confirm{}).Value), "userid") {
		t.Error("an event creator leaked")
	}
	if evs := list(e.ok(tools.ToolCalendar, `{"courseId":13,"pastDays":10,"futureDays":5}`)["events"]); len(evs) != 1 {
		t.Errorf("one course: %v", evs)
	}
	e.fails(tools.ToolCalendar, `{"futureDays":401}`, "between")
}

func TestForumsPostsParticipants(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolForums, `{"courseId":12}`)
	if fs := list(v["forums"]); len(fs) != 2 {
		t.Errorf("forums: %v", fs)
	}
	v = e.ok(tools.ToolForums, `{"forumId":32,"perPage":1}`)
	ds := list(v["discussions"])
	if len(ds) != 1 || obj(ds[0])["discussionId"] != float64(101) || obj(ds[0])["message"] != "When is the exam?" {
		t.Errorf("discussions: %v", ds)
	}
	e.fails(tools.ToolForums, `{}`, "courseId")
	e.fails(tools.ToolForums, `{"forumId":-1}`, "forumId must be a positive number")
	e.fails(tools.ToolForums, `{"forumId":999}`, "not part")
	v = e.ok(tools.ToolForumPosts, `{"discussionId":101}`)
	ps := list(v["posts"])
	if len(ps) != 2 || obj(ps[1])["parentId"] != float64(1001) || obj(ps[0])["author"] != "Pat Peer" {
		t.Fatalf("posts: %v", ps)
	}
	if u := obj(list(obj(ps[0])["attachments"])[0])["url"].(string); strings.Contains(u, "token") {
		t.Errorf("attachment url: %s", u)
	}
	e.fails(tools.ToolForumPosts, `{"discussionId":0}`, "positive")
	e.fails(tools.ToolForumPosts, `{"discussionId":555}`, "invalidrecord")
	v = e.ok(tools.ToolParticipants, `{"courseId":12}`)
	if v["count"] != float64(2) || strings.Contains(string(e.call(tools.ToolParticipants, `{"courseId":12}`, tools.Confirm{}).Value), "@") {
		t.Errorf("participants: %v", v)
	}
	if p := obj(list(v["participants"])[0]); list(p["roles"])[0] != "editingteacher" || len(p) != 2 {
		t.Errorf("participant fields: %v", p)
	}
	// A unit-scoped caller reads only its course's discussions: the course
	// is checked against Moodle's answer before anything is handed out.
	e.pol.Courses = []int64{13}
	e.fails(tools.ToolForumPosts, `{"discussionId":101}`, "not part")
	e.fails(tools.ToolForums, `{"forumId":32}`, "not part")
	e.fails(tools.ToolParticipants, `{"courseId":12}`, "not part")
	if v := e.ok(tools.ToolForumPosts, `{"discussionId":202}`); v["courseId"] != float64(13) {
		t.Errorf("own course: %v", v)
	}
}

func TestActivitiesTools(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolQuizzes, `{}`)
	qs := list(v["quizzes"])
	if len(qs) != 2 || obj(qs[0])["bestGrade"] != 7.5 || obj(qs[1])["bestGrade"] != nil {
		t.Errorf("quizzes: %v", qs)
	}
	v = e.ok(tools.ToolResources, `{}`)
	if p := obj(list(v["pages"])[0]); p["content"] != "Books\nCormen et al." {
		t.Errorf("page: %v", p)
	}
	if u := obj(list(v["urls"])[0])["target"].(string); strings.Contains(u, "key=") || !strings.Contains(u, "lang=en") {
		t.Errorf("url target: %v", u)
	}
	if len(list(v["resources"])) != 1 || v["folders"] == nil {
		t.Errorf("resources/folders: %v", v)
	}
	v = e.ok(tools.ToolResources, `{"courseId":13,"kinds":["url"]}`)
	if v["pages"] != nil || len(list(v["urls"])) != 1 {
		t.Errorf("kinds: %v", v)
	}
	e.fails(tools.ToolResources, `{"kinds":["video"]}`, "kinds")
	v = e.ok(tools.ToolGroups, `{}`)
	if gs := list(v["groups"]); len(gs) != 1 || obj(gs[0])["description"] != "Tutor: Alex Example, Tue 14:00" {
		t.Errorf("groups: %v", gs)
	}
	v = e.ok(tools.ToolRecordings, `{"courseId":12}`)
	rec := obj(list(obj(list(v["rooms"])[0])["recordings"])[0])
	if rec["name"] != "Lecture 1" || !strings.HasPrefix(rec["playback"].(string), "https://bbb.example.org/playback/") || rec["at"] == nil {
		t.Errorf("recording: %v", rec)
	}
	e.f.Offer(moodle.FnUserGroups, false)
	e.fails(tools.ToolGroups, `{}`, "does not offer")
}

func TestDiscovery(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolListFunctions, `{}`)
	tot := obj(v["totals"])
	if tot["write"] != float64(5) || tot["denied"] == nil || tot["read"] == nil {
		t.Errorf("totals: %v", tot)
	}
	v = e.ok(tools.ToolListFunctions, `{"filter":"forum","access":"write"}`)
	if fs := list(v["functions"]); len(fs) != 2 {
		t.Errorf("forum writes: %v", fs)
	}
	v = e.ok(tools.ToolListFunctions, `{"access":"denied"}`)
	for _, f := range list(v["functions"]) {
		if obj(f)["reason"] == "" || obj(f)["reason"] == nil {
			t.Errorf("denied without reason: %v", f)
		}
	}
	e.fails(tools.ToolListFunctions, `{"access":"maybe"}`, "access")
	v = e.ok(tools.ToolDescribe, `{"function":"mod_forum_get_discussion_posts"}`)
	if v["offered"] != true || v["access"] != "read" || v["returns"] == nil || list(v["usedBy"])[0] != tools.ToolForumPosts {
		t.Errorf("describe: %v", v)
	}
	v = e.ok(tools.ToolDescribe, `{"function":"mod_forum_add_discussion_post"}`)
	if v["access"] != "write" || v["writes"] == nil {
		t.Errorf("describe write: %v", v)
	}
	v = e.ok(tools.ToolDescribe, `{"function":"core_message_get_messages"}`)
	if v["access"] != "denied" || v["reason"] == nil {
		t.Errorf("describe denied: %v", v)
	}
	e.fails(tools.ToolDescribe, `{"function":"DROP TABLE"}`, "function has the wrong form")
}

func TestCallReadOnly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolCallReadOnly, `{"function":"gradereport_user_get_grade_items","arguments":{"courseid":12,"userid":42}}`)
	if v["result"] == nil || v["truncated"] != nil {
		t.Errorf("call: %v", v)
	}
	// Redaction of a whole answer: the site info's keys and URLs.
	v = e.ok(tools.ToolCallReadOnly, `{"function":"core_course_get_contents","arguments":{"courseid":12}}`)
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "token=") || strings.Contains(string(raw), "tokenpluginfile") {
		t.Errorf("generic answer not redacted: %s", raw)
	}
	// Denied functions never reach Moodle.
	for _, fn := range []string{"core_enrol_get_enrolled_users", "mod_assign_save_submission", "core_message_get_messages", "core_user_get_users_by_field", "mod_forum_add_discussion_post"} { //nolint:misspell // British on purpose: Moodle function name
		before := e.f.Count(fn)
		e.fails(tools.ToolCallReadOnly, `{"function":"`+fn+`"}`, "allowlist")
		if e.f.Count(fn) != before {
			t.Errorf("%s reached Moodle", fn)
		}
	}
	e.fails(tools.ToolCallReadOnly, `{"function":"core_course_get_contents","arguments":{"wstoken":"x"}}`, "token")
	e.fails(tools.ToolCallReadOnly, `{"function":"core_course_get_contents","arguments":{"bad name":1}}`, "invalid name")
	e.fails(tools.ToolCallReadOnly, `{"function":"core_course_get_categories"}`, "does not offer")
	// A huge answer is cut.
	e.f.Offer("core_course_get_recent_courses", true)
	e.f.Lock(func() { e.f.Extra["core_course_get_recent_courses"] = []string{strings.Repeat("x", 160_000)} })
	if v := e.ok(tools.ToolCallReadOnly, `{"function":"core_course_get_recent_courses"}`); v["truncated"] != true || v["text"] == nil {
		t.Errorf("not truncated: %v", v["bytes"])
	}
	// With a course limit the generic call is not offered at all.
	e.pol.Courses = []int64{12}
	if _, err := e.reg.Call(t.Context(), e.sess, e.pol, tools.ToolCallReadOnly, json.RawMessage(`{"function":"core_course_get_contents"}`), tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
		t.Errorf("scoped generic call: %v", err)
	}
}

func TestPolicyHooksAndErrors(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.ok(tools.ToolListFunctions, `{}`)
	if len(e.pol.events) != 1 || e.pol.events[0].Outcome != tools.OutcomeOK || e.pol.events[0].Requests != 1 || e.pol.events[0].Session == "" {
		t.Errorf("event: %+v", e.pol.events)
	}
	e.pol.refuse = errors.New("too many calls")
	e.fails(tools.ToolListFunctions, `{}`, "too many calls")
	e.pol.refuse = nil
	if _, err := e.reg.Call(t.Context(), e.sess, e.pol, "nope", nil, tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
		t.Error("unknown tool")
	}
	if _, err := e.reg.Call(t.Context(), e.sess, e.pol, tools.ToolMarkDone, nil, tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
		t.Error("write tool reachable without Write")
	}
	bad := &tools.StaticSession{SiteURL: e.sess.SiteURL, TokenValue: "wrong-token-0000"}
	a, _ := e.reg.Call(t.Context(), bad, e.pol, tools.ToolListFunctions, nil, tools.Confirm{})
	// A refused token names its likely cause, not only that it was refused.
	if !strings.Contains(a.Err, "refused the token: it is wrong, was reset or has expired") {
		t.Errorf("bad token: %q", a.Err)
	}
	empty := &tools.StaticSession{SiteURL: e.sess.SiteURL}
	if a, _ := e.reg.Call(t.Context(), empty, e.pol, tools.ToolListFunctions, nil, tools.Confirm{}); !strings.Contains(a.Err, "no Moodle token") {
		t.Errorf("no token: %q", a.Err)
	}
	// A call whose context was canceled says so.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if a, _ := e.reg.Call(ctx, e.sess, e.pol, tools.ToolMyCourses, nil, tools.Confirm{}); !strings.Contains(a.Err, "canceled") || a.Value != nil {
		t.Errorf("canceled call: %q %s", a.Err, a.Value)
	}
	e.f.Server.Close()
	if a, _ := e.reg.Call(t.Context(), e.sess, e.pol, tools.ToolListFunctions, nil, tools.Confirm{}); a.Err != "Moodle could not be reached; try again later" {
		t.Errorf("unreachable: %q", a.Err)
	}
	lim := tools.NewLimiter(2, time.Minute)
	p := &tools.StaticPolicy{Limit: lim}
	for i := range 3 {
		err := p.BeforeCall(t.Context(), nil)
		if (err != nil) != (i == 2) {
			t.Errorf("limiter call %d: %v", i, err)
		}
	}
}

func TestPublicError(t *testing.T) {
	t.Parallel()
	cases := map[error]string{
		netguard.ErrBlocked:                          "not allowed",
		netguard.ErrTooLarge:                         "too much data",
		context.DeadlineExceeded:                     "in time",
		context.Canceled:                             "canceled",
		errors.New("dial tcp 10.0.0.1: secret path"): "could not be reached",
		&moodle.Error{Msg: "Moodle refused x (y)"}:   "Moodle refused x (y)",
	}
	for err, want := range cases {
		if got := tools.PublicError(err); !strings.Contains(got, want) {
			t.Errorf("PublicError(%v) = %q", err, got)
		}
	}
	if tools.PublicError(nil) != "" {
		t.Error("nil")
	}
	// Timeouts are found by type, not by the word in a text.
	const late = "Moodle did not answer in time"
	if got := tools.PublicError(fmt.Errorf("post: %w", timeoutError{})); got != late {
		t.Errorf("a net.Error timeout: %q", got)
	}
	if got := tools.PublicError(errors.New("lookup timeout.example.org: no such host")); got == late {
		t.Errorf("a text with timeout in it counts as a timeout: %q", got)
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o deadline reached" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestStaticSessionNeverPrintsToken(t *testing.T) {
	t.Parallel()
	s := &tools.StaticSession{SiteURL: nil, TokenValue: testmoodle.Token}
	if strings.Contains(s.String()+s.GoString()+s.ID(), testmoodle.Token) {
		t.Error("session prints its token")
	}
}

func clientFor() *moodle.Client {
	return moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
