// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/isg0/moodlemcp/admission"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// use runs a task-shaped tool, checks its answer against the tool's
// output schema and that it took exactly want Moodle requests (counted by
// the registry and by the fake).
func (e *env) use(name, args string, want int) map[string]any {
	e.t.Helper()
	before := e.f.Requests
	v := e.ok(name, args)
	tl, _ := e.reg.Lookup(name)
	if tl.OutputSchema == nil {
		e.t.Fatalf("%s has no output schema", name)
	}
	raw, _ := json.Marshal(tl.OutputSchema)
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		e.t.Fatal(err)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		e.t.Fatalf("%s schema: %v", name, err)
	}
	var inst any
	a := e.call(name, args, tools.Confirm{})
	_ = json.Unmarshal(a.Value, &inst)
	if err := rs.Validate(inst); err != nil {
		e.t.Errorf("%s %s: answer does not match the output schema: %v\n%s", name, args, err, a.Value)
	}
	// The registry's count (the first call) and the fake's agree.
	ev := e.pol.events[len(e.pol.events)-2]
	if got := (e.f.Requests - before) / 2; ev.Requests != want || got != want {
		e.t.Errorf("%s %s: %d Moodle requests (fake %d), want %d", name, args, ev.Requests, got, want)
	}
	return v
}

func items(v map[string]any, key string) []map[string]any {
	var out []map[string]any
	for _, x := range list(v[key]) {
		out = append(out, obj(x))
	}
	return out
}

func TestOverview(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.use(tools.ToolOverview, `{}`, 4)
	c := obj(v["counts"])
	if c["courses"] != float64(2) || c["due"] != float64(1) || c["needsAction"] != float64(1) {
		t.Fatalf("counts: %v", c)
	}
	cs := items(v, "courses")
	if cs[0]["shortName"] != "ALGO" || cs[0]["grade"] != "8,00" || cs[0]["due"] != float64(1) || cs[0]["start"] != nil {
		t.Errorf("course: %v", cs[0])
	}
	next := items(v, "next")
	if len(next) != 1 || next[0]["name"] != "Sheet 1" || next[0]["status"] != "draft" || next[0]["url"] != nil {
		t.Errorf("next: %v", next)
	}
	// Full detail reads the teachers too.
	v = e.use(tools.ToolOverview, `{"days":30,"detail":"full"}`, 5)
	if c := obj(v["counts"]); c["due"] != float64(4) || c["needsAction"] != float64(2) {
		t.Errorf("30 days: %v", c)
	}
	if cs := items(v, "courses"); cs[0]["start"] == nil {
		t.Error("full lacks dates")
	}
	if c := obj(e.use(tools.ToolOverview, `{"term":"all"}`, 4)["counts"]); c["courses"] != float64(3) {
		t.Errorf("all terms: %v", c)
	}
	// No course in the term: two requests, nothing batched.
	if c := obj(e.use(tools.ToolOverview, `{"term":"future"}`, 2)["counts"]); c["courses"] != float64(0) {
		t.Errorf("future: %v", c)
	}
	e.fails(tools.ToolOverview, `{"days":61}`, "days")
	e.fails(tools.ToolOverview, `{"detail":"long"}`, "detail")
	e.fails(tools.ToolOverview, `{"term":"spring"}`, "term")
}

func TestTermFilter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Courses = append(e.f.Courses,
			map[string]any{"id": 20, "shortname": "LAST", "fullname": "Last summer", "startdate": testmoodle.Now - 250*86400,
				"enddate": testmoodle.Now + 100*86400}, // has not ended: current, however long ago it started
			map[string]any{"id": 21, "shortname": "NEXT", "fullname": "Next term", "startdate": testmoodle.Now + 100*86400},
			map[string]any{"id": 22, "shortname": "OPEN", "fullname": "Open-ended", "startdate": 0, "enddate": 0})
	})
	names := func(args string) string {
		var out []string
		for _, c := range items(e.ok(tools.ToolOverview, args), "courses") {
			out = append(out, c["shortName"].(string))
		}
		return strings.Join(out, ",")
	}
	for args, want := range map[string]string{
		`{}`:                "ALGO,DB,LAST,OPEN",
		`{"term":"past"}`:   "OLD",
		`{"term":"future"}`: "NEXT",
		`{"term":"all"}`:    "ALGO,DB,OLD,LAST,NEXT,OPEN",
		`{"termFrom":"2026-10-01","termTo":"2026-10-31"}`: "ALGO,DB",
	} {
		if got := names(args); got != want {
			t.Errorf("%s: %s, want %s", args, got, want)
		}
	}
	// Moodle keeps a start at local midnight: 1 October in Berlin is
	// 30 September 22:00 UTC. The term dates are days of the user's zone:
	// for a user in Berlin that course starts on 1 October, not in a
	// term ending 30 September.
	e.f.Lock(func() {
		e.f.Zone.User = "Europe/Berlin"
		e.f.Courses = append(e.f.Courses,
			map[string]any{"id": 23, "shortname": "BERLIN", "startdate": 1790805600}, // 2026-10-01 00:00 Europe/Berlin
			map[string]any{"id": 24, "shortname": "SEPT", "startdate": 1790719200},   // 2026-09-30 00:00 Europe/Berlin
			map[string]any{"id": 25, "shortname": "HAWAII", "startdate": 1793440800}) // 2026-10-31 00:00 Pacific/Honolulu
	})
	if got := names(`{"termFrom":"2026-10-01","termTo":"2026-10-31"}`); got != "ALGO,DB,BERLIN,HAWAII" {
		t.Errorf("local midnights: %s", got)
	}
	if got := names(`{"termFrom":"2026-04-01","termTo":"2026-09-30"}`); got != "LAST,SEPT" {
		t.Errorf("summer term in Berlin: %s", got)
	}
	// Without a known zone a term date covers its day in every zone.
	e.f.Lock(func() { e.f.Zone = testmoodle.Zone{User: "99", Site: "99", Force: "99"} })
	if got := names(`{"termFrom":"2026-04-01","termTo":"2026-09-30"}`); got != "LAST,BERLIN,SEPT" {
		t.Errorf("summer term without a zone: %s", got)
	}
	e.fails(tools.ToolOverview, `{"termFrom":"2026-10-01"}`, "termFrom")
	e.fails(tools.ToolOverview, `{"termFrom":"2026-10-01","termTo":"2026-09-01"}`, "termFrom")
}

func TestDue(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.use(tools.ToolDue, `{"days":30,"detail":"full"}`, 4)
	its := items(v, "items")
	if len(its) != 4 {
		t.Fatalf("items: %v", its)
	}
	byName := map[string]map[string]any{}
	for _, it := range its {
		byName[it["name"].(string)] = it
	}
	s1 := byName["Sheet 1"]
	if s1["status"] != "draft" || s1["needsAction"] != true || s1["handInStep"] != true || s1["maxPoints"] != float64(10) || s1["points"] != nil ||
		!strings.HasSuffix(s1["url"].(string), "/mod/assign/view.php?id=504") {
		t.Errorf("sheet 1: %v", s1)
	}
	if s2 := byName["Sheet 2"]; s2["status"] != "graded" || s2["needsAction"] != false || s2["grade"] != "8,00 / 10,00" {
		t.Errorf("sheet 2: %v", s2)
	}
	if q := byName["Quiz 1"]; q["kind"] != "quiz" || q["status"] != "attempted" || q["attempts"] != float64(1) {
		t.Errorf("quiz: %v", q)
	}
	if d := byName["DB sheet"]; d["status"] != "not_submitted" || d["course"] != "DB" {
		t.Errorf("db sheet: %v", d)
	}
	c := obj(v["counts"])
	if c["total"] != float64(4) || c["needsAction"] != float64(2) || c["drafts"] != float64(1) || c["submitted"] != float64(2) ||
		c["notSubmitted"] != float64(1) || c["quizzes"] != float64(1) {
		t.Errorf("counts: %v", c)
	}
	if its := items(e.use(tools.ToolDue, `{"days":30,"only":"open"}`, 4), "items"); len(its) != 2 || its[0]["url"] != nil {
		t.Errorf("open only: %v", its)
	}
	// One course: still four requests; the course need not be in the term.
	if its := items(e.use(tools.ToolDue, `{"days":30,"courseId":13}`, 4), "items"); len(its) != 1 {
		t.Errorf("one course: %v", its)
	}
	e.fails(tools.ToolDue, `{"days":0,"overdueDays":61}`, "days")
	e.fails(tools.ToolDue, `{"only":"some"}`, "only")
	e.fails(tools.ToolDue, `{"courseId":99999}`, "not enrolled")
}

func TestDueStates(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		a := e.f.Assignments[testmoodle.CourseAlgo]
		a[0]["duedate"] = testmoodle.Now - 2*86400 // overdue draft, before the cut-off
		a[1]["duedate"] = testmoodle.Now - 3*86400 // submitted in the past: left out
		a[1]["cutoffdate"] = 0
		e.f.Assignments[testmoodle.CourseDB][0]["duedate"] = testmoodle.Now - 3*86400 // cut-off passed: closed
		e.f.Assignments[testmoodle.CourseDB][0]["cutoffdate"] = testmoodle.Now - 86400
		e.f.Status[61]["lastattempt"].(map[string]any)["submission"].(map[string]any)["status"] = "reopened"
		e.f.Status[61]["lastattempt"].(map[string]any)["extensionduedate"] = testmoodle.Now + 86400
		e.f.QuizAttempts[71] = []map[string]any{{"state": "inprogress"}}
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"][1]["timeopen"] = testmoodle.Now + 86400 // opens soon, no close
		e.f.ActionEvents = append(e.f.ActionEvents, map[string]any{"id": 900, "name": "Peer review", "modulename": "workshop",
			"eventtype": "submission", "timestart": testmoodle.Now + 2*86400, "overdue": false,
			"url":    "https://moodle.invalid/mod/workshop/view.php?id=9&sesskey=abc123secret",
			"course": map[string]any{"id": testmoodle.CourseAlgo}, "action": map[string]any{"name": "Submit", "actionable": true}})
	})
	v := e.use(tools.ToolDue, `{"days":14,"detail":"full"}`, 4)
	byName := map[string]map[string]any{}
	for _, it := range items(v, "items") {
		byName[it["name"].(string)] = it
	}
	if s := byName["Sheet 1"]; s["status"] != "reopened" || s["overdue"] != nil || s["extension"] == nil {
		t.Errorf("extension keeps it on time: %v", s)
	}
	if _, ok := byName["Sheet 2"]; ok {
		t.Error("a past submitted sheet is listed")
	}
	if _, ok := byName["DB sheet"]; ok {
		t.Error("a closed sheet is listed")
	}
	if q := byName["Quiz 1"]; q["status"] != "in_progress" || q["needsAction"] != true {
		t.Errorf("quiz in progress: %v", q)
	}
	if q := byName["Practice quiz"]; q["status"] != "not_attempted" {
		t.Errorf("opening quiz: %v", q)
	}
	o := byName["Peer review"]
	if o["kind"] != "other" || o["action"] != "Submit" || strings.Contains(o["url"].(string), "sesskey") {
		t.Errorf("other activity: %v", o)
	}
	// Without the extension the reopened sheet is overdue.
	e.f.Lock(func() { e.f.Status[61]["lastattempt"].(map[string]any)["extensionduedate"] = nil })
	for _, it := range items(e.ok(tools.ToolDue, `{}`), "items") {
		if it["name"] == "Sheet 1" && it["overdue"] != true {
			t.Errorf("overdue: %v", it)
		}
	}
	// Older sites: the old quiz attempts function; without either, no attempts.
	e.f.Offer(moodle.FnQuizAttempts, false)
	before := e.f.Count(moodle.FnQuizAttemptsOld)
	e.ok(tools.ToolDue, `{"days":14}`)
	if e.f.Count(moodle.FnQuizAttemptsOld) == before {
		t.Error("old quiz attempts function not used")
	}
	e.f.Offer(moodle.FnQuizAttemptsOld, false)
	e.f.Offer(moodle.FnActionEvents, false)
	for _, it := range items(e.ok(tools.ToolDue, `{"days":14}`), "items") {
		if it["kind"] == "quiz" && it["status"] != "unknown" || it["kind"] == "other" {
			t.Errorf("without attempts or timeline: %v", it)
		}
	}
}

func TestDueWithoutBatching(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Offer(moodle.BatchFunction, false)
	before := e.f.Requests
	v := e.ok(tools.ToolDue, `{"days":30}`)
	// Site info, courses with the two zone reads (sent at once, no extra
	// round trip), 3 lists, 3 statuses and 1 quiz attempts: 11 single
	// requests.
	if n := e.f.Requests - before; n != 11 || len(list(v["items"])) != 4 {
		t.Errorf("%d requests without batching", n)
	}
}

func TestGradeSummary(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.use(tools.ToolGradeSum, `{}`, 3)
	cs := items(v, "courses")
	if len(cs) != 2 {
		t.Fatalf("courses: %v", cs)
	}
	a := cs[0]
	if a["graded"] != float64(1) || a["items"] != float64(1) || a["points"] != float64(8) || a["maxGraded"] != float64(10) ||
		a["percent"] != float64(80) || a["total"] != "8,00" || a["rank"] != float64(3) || a["lines"] != nil {
		t.Errorf("algo: %v", a)
	}
	if !strings.Contains(cs[1]["error"].(string), "nopermissiontoviewgrades") {
		t.Errorf("db: %v", cs[1])
	}
	v = e.use(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`, 3)
	lines := list(items(v, "courses")[0]["lines"])
	if len(lines) != 1 || obj(lines[0])["feedback"] != "Good work" || obj(lines[0])["gradedAt"] == nil {
		t.Errorf("lines: %v", lines)
	}
	e.pol.Courses = []int64{12}
	if cs := items(e.use(tools.ToolGradeSum, `{}`, 3), "courses"); len(cs) != 1 {
		t.Errorf("scoped: %v", cs)
	}
}

// rulePolicy supplies a saved admission rule like a host app.
type rulePolicy struct {
	recPolicy
	rule *admission.Rule
	err  error
}

func (p *rulePolicy) AdmissionRule(_ context.Context, courseID int64) (*admission.Rule, error) {
	if courseID != testmoodle.CourseAlgo {
		return nil, nil
	}
	return p.rule, p.err
}

type ruleSession struct {
	tools.StaticSession
	rule *admission.Rule
}

func (s *ruleSession) AdmissionRule(context.Context, int64) (*admission.Rule, error) {
	return s.rule, nil
}

func TestAdmissionProgress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.use(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`, 3)
	c := items(v, "courses")[0]
	comb := obj(c["combined"])
	if c["state"] != "no_rule" || c["ruleSource"] != "none" || !strings.Contains(c["note"].(string), "never assume") ||
		comb["achieved"] != float64(8) || comb["total"] != float64(20) || comb["open"] != float64(10) || comb["required"] != nil {
		t.Fatalf("no rule: %v", c)
	}
	if sh := items(c, "sheets"); len(sh) != 2 || sh[0]["title"] != "Sheet 1" || sh[0]["result"] != "open" || sh[1]["achieved"] != float64(8) {
		t.Errorf("sheets in due order: %v", sh)
	}
	v = e.use(tools.ToolAdmission, `{"courseId":12,"rule":{"combined":{"value":50,"unit":"percent"},"perSheet":{"value":5,"unit":"points"},"expectedSheets":4},"detail":"full"}`, 3)
	c = items(v, "courses")[0]
	comb = obj(c["combined"])
	if c["state"] != "reachable" || c["ruleSource"] != "input" || comb["required"] != float64(20) || comb["needed"] != float64(12) ||
		obj(c["perSheet"])["passed"] != float64(1) || len(list(c["sheets"])) != 4 || !strings.Contains(c["summary"].(string), "12 still needed") {
		t.Errorf("with rule: %v", c)
	}
	if sh := items(e.ok(tools.ToolAdmission, `{"courseId":12,"sheets":["sheet 2"],"detail":"full"}`), "courses")[0]; len(list(sh["sheets"])) != 1 {
		t.Errorf("sheet filter: %v", sh["sheets"])
	}
	e.fails(tools.ToolAdmission, `{"rule":{"combined":{"value":50,"unit":"percent"}}}`, "courseId")
	e.fails(tools.ToolAdmission, `{"courseId":12,"rule":{}}`, "at least one minimum")
	e.fails(tools.ToolAdmission, `{"courseId":12,"rule":{"combined":{"value":50,"unit":"percent"},"bonus":1}}`, "invalid arguments")

	// Every course of the term; a course whose grades Moodle refuses shows the error.
	cs := items(e.use(tools.ToolAdmission, `{}`, 3), "courses")
	if len(cs) != 2 || cs[1]["error"] == nil || cs[1]["state"] != "unknown" {
		t.Errorf("term: %v", cs)
	}

	// The host's saved rule, from the Policy or from the Session.
	rp := &rulePolicy{rule: &admission.Rule{Combined: &admission.Min{Value: 8, Unit: admission.Points}}}
	e.pol = &rp.recPolicy
	a, err := e.reg.Call(t.Context(), e.sess, rp, tools.ToolAdmission, json.RawMessage(`{}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatal(err, a.Err)
	}
	var out struct {
		Courses []struct {
			RuleSource, State, Note string
		}
	}
	_ = json.Unmarshal(a.Value, &out)
	if out.Courses[0].RuleSource != "host" || out.Courses[0].State != "reached" || out.Courses[1].RuleSource != "none" {
		t.Errorf("host rule: %+v", out)
	}
	rp.err = errors.New("db down")
	a, _ = e.reg.Call(t.Context(), e.sess, rp, tools.ToolAdmission, json.RawMessage(`{"courseId":12}`), tools.Confirm{})
	if !strings.Contains(string(a.Value), "could not read its saved") || strings.Contains(string(a.Value), "db down") {
		t.Errorf("host error: %s", a.Value)
	}
	rs := &ruleSession{StaticSession: *e.sess, rule: &admission.Rule{PerSheet: &admission.Min{Value: 90, Unit: admission.Percent}}}
	a, _ = e.reg.Call(t.Context(), rs, &recPolicy{}, tools.ToolAdmission, json.RawMessage(`{"courseId":12}`), tools.Confirm{})
	if !strings.Contains(string(a.Value), `"ruleSource":"host"`) || !strings.Contains(string(a.Value), `"state":"missed"`) {
		t.Errorf("session rule: %s", a.Value)
	}
}

func TestWhatsNew(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.use(tools.ToolWhatsNew, `{}`, 4)
	acts := items(v, "activities")
	if len(acts) != 3 || acts[0]["name"] != "Sheet 1" || acts[2]["type"] != "forum" {
		t.Fatalf("activities: %v", acts)
	}
	if ch := list(acts[0]["changes"]); len(ch) != 2 || ch[0] != "settings or description" || ch[1] != "your grade" {
		t.Errorf("changes: %v", ch)
	}
	if acts[2]["discussions"] != nil || list(acts[2]["changes"])[0] != "forum discussions (2)" {
		t.Errorf("concise forum: %v", acts[2])
	}
	c := obj(v["counts"])
	if c["files"] != float64(1) || c["forumDiscussions"] != float64(2) || c["grades"] != float64(1) || c["activities"] != float64(3) {
		t.Errorf("counts: %v", c)
	}
	// Full: the new discussions' subjects in one more batched request.
	v = e.use(tools.ToolWhatsNew, `{"detail":"full","hours":48}`, 5)
	for _, a := range items(v, "activities") {
		if a["type"] == "forum" {
			ds := items(a, "discussions")
			if len(ds) != 1 || ds[0]["subject"] != "Room change" || ds[0]["author"] != "Dr. Tutor" {
				t.Errorf("discussions: %v", ds)
			}
		}
	}
	if p := e.f.Params[moodle.FnUpdatesSince]; p.Get("since") != "1796827200" {
		t.Errorf("since sent: %v", p)
	}
	// Nothing changed in the one course asked: no contents read.
	if acts := items(e.use(tools.ToolWhatsNew, `{"courseId":13,"since":"2026-12-10"}`, 3), "activities"); len(acts) != 0 {
		t.Errorf("db: %v", acts)
	}
	// A date starts at the start of that day in the user's zone (UTC here).
	if p := e.f.Params[moodle.FnUpdatesSince]; p.Get("since") != "1796860800" {
		t.Errorf("since a date: %v", p)
	}
	e.fails(tools.ToolWhatsNew, `{"since":"yesterday"}`, "since")
	e.fails(tools.ToolWhatsNew, `{"since":"2020-01-01"}`, "90 days")
	e.fails(tools.ToolWhatsNew, `{"hours":400}`, "hours")
	e.f.Offer(moodle.FnUpdatesSince, false)
	if errs := list(e.ok(tools.ToolWhatsNew, `{}`)["errors"]); len(errs) != 2 {
		t.Errorf("errors: %v", errs)
	}
}

func TestGradingQueue(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// A student: Moodle's capability filter returns no assignment.
	v := e.use(tools.ToolGradingQ, `{}`, 3)
	if v["teaching"] != false || v["note"] == nil || len(list(v["courses"])) != 0 {
		t.Fatalf("student: %v", v)
	}
	if p := e.f.Params[moodle.FnAssignments]; p.Get("capabilities[0]") != "mod/assign:grade" {
		t.Errorf("no capability filter: %v", p)
	}
	e.f.SeedTeacher()
	v = e.use(tools.ToolGradingQ, `{}`, 4)
	c := obj(v["counts"])
	if v["teaching"] != true || c["needsGrading"] != float64(1) || c["assignments"] != float64(3) || c["courses"] != float64(1) {
		t.Fatalf("teacher: %v", v)
	}
	as := list(items(v, "courses")[0]["assignments"])
	if len(as) != 1 || obj(as[0])["name"] != "Exercise 5" || obj(as[0])["notSubmitted"] != float64(1) {
		t.Errorf("queue: %v", as)
	}
	v = e.use(tools.ToolGradingQ, `{"courseId":14,"groupId":2,"detail":"full"}`, 4)
	as = list(items(v, "courses")[0]["assignments"])
	if len(as) != 3 || obj(as[0])["name"] != "Exercise 5" || obj(as[1])["name"] != "Exercise 6" {
		t.Errorf("participation overview, most urgent first: %v", as)
	}
	if p := e.f.Params[moodle.FnSubmissionStatus]; p.Get("groupid") != "2" {
		t.Errorf("group not sent: %v", p)
	}
	e.fails(tools.ToolGradingQ, `{"groupId":2}`, "courseId")
	if strings.Contains(string(e.call(tools.ToolGradingQ, `{"detail":"full"}`, tools.Confirm{}).Value), "Alex Able") {
		t.Error("the queue shows names")
	}
}

func TestAssignmentSubmissions(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// A student asking about their own course: a note, and Moodle is not
	// asked for the participants.
	if v := e.use(tools.ToolSubmissions, `{"courseId":12,"assignment":"Sheet 1"}`, 3); v["note"] == nil || len(list(v["people"])) != 0 ||
		e.f.Count(moodle.FnListParticipants) != 0 {
		t.Errorf("student: %v", v)
	}
	// Without a readable role Moodle decides, and refuses.
	e.f.Offer(moodle.FnCourseProfiles, false)
	e.fails(tools.ToolSubmissions, `{"courseId":12,"assignment":"Sheet 1"}`, "teacher or tutor role")
	e.f.Offer(moodle.FnCourseProfiles, true)
	e.f.SeedTeacher()
	v := e.use(tools.ToolSubmissions, `{"courseId":14,"assignment":"5","only":"not_submitted"}`, 4)
	c := obj(v["counts"])
	if v["assignment"] != "Exercise 5" || c["participants"] != float64(4) || c["submitted"] != float64(2) || c["drafts"] != float64(1) ||
		c["notSubmitted"] != float64(1) || c["needsGrading"] != float64(1) || c["extensions"] != float64(1) {
		t.Fatalf("counts: %v", v)
	}
	if ps := items(v, "people"); len(ps) != 1 || ps[0]["name"] != "Di Dunn" || ps[0]["group"] != nil {
		t.Errorf("not submitted: %v", ps)
	}
	raw := string(e.call(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"detail":"full"}`, tools.Confirm{}).Value)
	if strings.Contains(raw, "example.org") || strings.Contains(raw, "201") || !strings.Contains(raw, "Tutorial A") {
		t.Errorf("full: ids or addresses leaked, or groups missing: %s", raw)
	}
	if ps := items(e.ok(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"groupId":2}`), "people"); len(ps) != 2 {
		t.Errorf("group: %v", ps)
	}
	for only, n := range map[string]int{"needs_grading": 1, "draft": 1, "submitted": 2, "all": 4} {
		if ps := items(e.ok(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"only":"`+only+`"}`), "people"); len(ps) != n {
			t.Errorf("%s: %v", only, ps)
		}
	}
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignment":"exercise"}`, "several assignments match")
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignment":"sheet 9"}`, "no assignment")
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":1}`, "no assignment with this id")
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"assignment":"x"}`, "not both")
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"only":"late"}`, "only")
	e.pol.Courses = []int64{12}
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81}`, "not part of")
}

// noTeach hides the teacher tools, as a host may.
type noTeach struct{ recPolicy }

func (p *noTeach) ToolAllowed(t *tools.Tool) bool { return t.Group != tools.GroupTeach }

func TestTeacherToolsCanBeHidden(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	p := &noTeach{}
	for _, tl := range e.reg.Allowed(p) {
		if tl.Group == tools.GroupTeach {
			t.Errorf("%s listed", tl.Name)
		}
	}
	if _, err := e.reg.Call(t.Context(), e.sess, p, tools.ToolGradingQ, nil, tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
		t.Errorf("hidden teacher tool: %v", err)
	}
}

// Grade items carry their role by name; the exam is no admission sheet.
func TestGradeRolesAndTheExam(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo],
			map[string]any{"id": 4, "itemname": "Klausur", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 64, "graderaw": 30.0, "grademax": 60},
			map[string]any{"id": 5, "itemname": "Übungsbonus", "itemtype": "manual", "graderaw": 2.0, "grademax": 5},
			map[string]any{"id": 6, "itemname": "Probeklausur", "itemtype": "manual", "graderaw": 1.0, "grademax": 5})
	})
	roles := map[string]any{}
	for _, l := range list(items(e.use(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`, 3), "courses")[0]["lines"]) {
		roles[obj(l)["name"].(string)] = obj(l)["role"]
	}
	if roles["Klausur"] != "exam" || roles["Übungsbonus"] != "bonus" || roles["Probeklausur"] != nil || roles["Sheet 2"] != nil {
		t.Errorf("grade summary roles: %v", roles)
	}
	c := items(e.use(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`, 3), "courses")[0]
	if ex := list(c["excluded"]); len(ex) != 1 || ex[0] != "Klausur" || obj(c["combined"])["total"] != float64(20) {
		t.Errorf("admission with an exam: %v", c)
	}
}
