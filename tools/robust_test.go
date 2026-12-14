// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// refusal is a Moodle error answer for one request of a batch.
func refusal() map[string]any {
	return map[string]any{"exception": "moodle_exception", "errorcode": "nopermission", "message": "No permission"}
}

// incomplete checks that an answer says it is incomplete and names want
// in its errors.
func incomplete(t *testing.T, what string, v map[string]any, want ...string) {
	t.Helper()
	if v["incomplete"] != true {
		t.Errorf("%s: not marked incomplete: %v", what, v)
	}
	var b strings.Builder
	for _, e := range list(v["errors"]) {
		b.WriteString(e.(string) + "\n")
	}
	errs := b.String()
	for _, w := range want {
		if !strings.Contains(errs, w) {
			t.Errorf("%s: errors %q lack %q", what, errs, w)
		}
	}
}

// A failed read is never "nothing there": the answer says what it could
// not read and that it is incomplete.
func TestDueReportsFailedReads(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolDue, `{"days":30}`)
	if v["incomplete"] != nil || v["errors"] != nil {
		t.Fatalf("a full read is marked incomplete: %v", v)
	}
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = true })
	incomplete(t, "assignments", e.ok(tools.ToolDue, `{"days":30}`), "assignments")
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = false; e.f.Missing[moodle.FnQuizzes] = true })
	incomplete(t, "quizzes", e.ok(tools.ToolDue, `{"days":30}`), "quizzes")
	e.f.Lock(func() { e.f.Missing[moodle.FnQuizzes] = false })
	e.f.Offer(moodle.FnActionEvents, false)
	incomplete(t, "timeline", e.ok(tools.ToolDue, `{"days":30}`), "timeline")
	e.f.Offer(moodle.FnActionEvents, true)

	// One status read fails: the sheet stays, unknown, and counts as open.
	e.f.Lock(func() { e.f.Status[61] = refusal() })
	v = e.ok(tools.ToolDue, `{"days":30,"only":"open"}`)
	incomplete(t, "status", v, "Sheet 1")
	var sheet map[string]any
	for _, it := range items(v, "items") {
		if it["name"] == "Sheet 1" {
			sheet = it
		}
	}
	if sheet == nil || sheet["status"] != "unknown" || sheet["needsAction"] != true {
		t.Errorf("an unknown status is hidden from only open: %v", v["items"])
	}
	// Without a quiz attempts function the quizzes are unknown and open.
	e.f.Lock(func() { delete(e.f.Status, 61) })
	e.f.Offer(moodle.FnQuizAttempts, false)
	e.f.Offer(moodle.FnQuizAttemptsOld, false)
	v = e.ok(tools.ToolDue, `{"days":30,"only":"open"}`)
	incomplete(t, "attempts", v, "quiz attempts")
	n := 0
	for _, it := range items(v, "items") {
		if it["kind"] == "quiz" && it["status"] == "unknown" && it["needsAction"] == true {
			n++
		}
	}
	if n != 1 {
		t.Errorf("unknown quizzes: %v", v["items"])
	}
}

func TestOverviewAndGradesReportFailedReads(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Missing[moodle.FnCourseGrades] = true })
	incomplete(t, "overview grades", e.ok(tools.ToolOverview, `{}`), "course grades")
	e.f.Lock(func() { e.f.Missing[moodle.FnCourseGrades] = false; e.f.Missing[moodle.FnAssignments] = true })
	incomplete(t, "overview assignments", e.ok(tools.ToolOverview, `{}`), "assignments")
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = false })

	// The DB course refuses its grades.
	incomplete(t, "grade summary", e.ok(tools.ToolGradeSum, `{}`), "DB")
	incomplete(t, "admission", e.ok(tools.ToolAdmission, `{}`), "DB")
	// The assignments read of the admission fails.
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = true })
	incomplete(t, "admission assignments", e.ok(tools.ToolAdmission, `{"courseId":12}`), "assignments")
}

func TestWhatsNewReportsFailedReads(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// The contents read fails: the changes stay, named by their cmid.
	e.f.Lock(func() { e.f.Missing[moodle.FnContents] = true })
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12}`)
	incomplete(t, "contents", v, "ALGO")
	acts := items(v, "activities")
	names := map[string]bool{}
	for _, a := range acts {
		names[a["name"].(string)] = true
	}
	if len(acts) != 4 || !names["activity 504 changed"] {
		t.Errorf("changed activities without names: %v", acts)
	}
	// The discussions read fails.
	e.f.Lock(func() { e.f.Missing[moodle.FnContents] = false; e.f.Missing[moodle.FnDiscussions] = true })
	incomplete(t, "discussions", e.ok(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`), "Announcements")
}

// manyAssignments gives the ALGO course n more assignments due far ahead,
// so the closer DB sheet comes after them in course order.
func manyAssignments(e *env, n int) {
	e.f.Lock(func() {
		for i := range n {
			id := 1000 + i
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{
				"id": id, "cmid": 5000 + i, "course": testmoodle.CourseAlgo, "name": "Far " + strconv.Itoa(i),
				"duedate": testmoodle.Now + int64(50+i%5)*86400, "grade": 1})
		}
	})
}

// A cap keeps what is due closest to now and says what it left out.
func TestCapsKeepTheClosestAndSayTruncated(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	manyAssignments(e, 62)
	v := e.ok(tools.ToolDue, `{"days":60}`)
	found := false
	for _, it := range items(v, "items") {
		found = found || it["name"] == "DB sheet"
	}
	if !found || v["truncated"] != true || v["omitted"] != float64(5) {
		t.Errorf("due cap: DB sheet kept %v, truncated %v, omitted %v", found, v["truncated"], v["omitted"])
	}
	if v := e.ok(tools.ToolOverview, `{"days":60}`); v["truncated"] != true {
		t.Errorf("overview cap: %v", v["truncated"])
	}

	v = e.ok(tools.ToolAssignments, `{}`)
	for _, a := range items(v, "assignments") {
		if a["name"] == "DB sheet" && a["status"] == nil {
			t.Error("the closest assignments do not get their status first")
		}
	}
	if v["statusTruncated"] != true || v["statusOmitted"] != float64(5) {
		t.Errorf("status cap: %v %v", v["statusTruncated"], v["statusOmitted"])
	}

	// The timeline answers at most 50 events.
	e.f.Lock(func() {
		for i := range 50 {
			e.f.ActionEvents = append(e.f.ActionEvents, map[string]any{"id": 2000 + i, "name": "Task", "modulename": "workshop",
				"timestart": testmoodle.Now + 86400, "course": map[string]any{"id": testmoodle.CourseAlgo}})
		}
	})
	if v := e.ok(tools.ToolDue, `{}`); v["truncated"] != true {
		t.Errorf("timeline cap: %v", v["truncated"])
	}
}

func TestAssignmentsTerm(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Courses = append(e.f.Courses, map[string]any{"id": 20, "shortname": "LAST", "startdate": testmoodle.Now - 400*86400,
			"enddate": testmoodle.Now - 100*86400})
		e.f.Assignments[20] = []map[string]any{{"id": 90, "cmid": 900, "course": 20, "name": "Old sheet", "duedate": testmoodle.Now - 200*86400}}
	})
	names := func(args string) []string {
		var out []string
		for _, a := range items(e.ok(tools.ToolAssignments, args), "assignments") {
			out = append(out, a["name"].(string))
		}
		return out
	}
	if n := names(`{"withStatus":false}`); slices.Contains(n, "Old sheet") || len(n) != 3 {
		t.Errorf("current term: %v", n)
	}
	if n := names(`{"withStatus":false,"term":"all"}`); !slices.Contains(n, "Old sheet") {
		t.Errorf("all terms: %v", n)
	}
	if n := names(`{"withStatus":false,"courseId":20}`); len(n) != 1 {
		t.Errorf("a course bypasses the term: %v", n)
	}
}

func TestCourseCap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for i := range 60 {
			e.f.Courses = append(e.f.Courses, map[string]any{"id": 300 + i, "shortname": "C" + strconv.Itoa(i),
				"startdate": testmoodle.Now - 10*86400})
		}
	})
	v := e.ok(tools.ToolGradeSum, `{}`)
	term := obj(v["term"])
	if len(list(v["courses"])) != 60 || term["truncated"] != true || term["omitted"] != float64(2) {
		t.Errorf("course cap: %d courses, term %v", len(list(v["courses"])), term)
	}
	if v := e.ok(tools.ToolGroups, `{}`); v["truncated"] != true {
		t.Errorf("groups course cap: %v", v["truncated"])
	}
}

func TestSubmissionsAtTheLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		var ps []map[string]any
		for i := range moodle.MaxListedParticipants {
			ps = append(ps, map[string]any{"id": 3000 + i, "fullname": "P " + strconv.Itoa(i), "submitted": true, "submissionstatus": "submitted"})
		}
		e.f.AssignParticipants[81] = ps
	})
	v := e.ok(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"only":"draft"}`)
	if v["truncated"] != true {
		t.Errorf("Moodle's limit reached, not truncated: %v", v["truncated"])
	}
}

// The term says which enrolled courses it left out, and an empty current
// term says how to see the others.
func TestTermSaysWhatItLeftOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	term := obj(e.ok(tools.ToolOverview, `{}`)["term"])
	if term["excluded"] != float64(1) || term["excludedNames"] != nil || term["note"] != nil {
		t.Errorf("concise: %v", term)
	}
	term = obj(e.ok(tools.ToolDue, `{"detail":"full"}`)["term"])
	if n := list(term["excludedNames"]); len(n) != 1 || n[0] != "OLD" {
		t.Errorf("full: %v", term)
	}
	if term := obj(e.ok(tools.ToolDue, `{"courseId":12}`)["term"]); term["excluded"] != nil {
		t.Errorf("a course has no term: %v", term)
	}
	// A year-long course started 300 days ago is not current.
	e.f.Lock(func() {
		e.f.Courses = []map[string]any{{"id": 12, "shortname": "ALGO", "startdate": testmoodle.Now - 300*86400,
			"enddate": testmoodle.Now + 60*86400}}
	})
	term = obj(e.ok(tools.ToolGradeSum, `{}`)["term"])
	if note, _ := term["note"].(string); term["excluded"] != float64(1) || !strings.Contains(note, `"all"`) || !strings.Contains(note, "termFrom") {
		t.Errorf("empty current term: %v", term)
	}
}

// A grade without a maximum does not inflate the points, and a hidden
// grade is hidden, not open.
func TestGradesWithoutMaximumOrHidden(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo],
			map[string]any{"id": 7, "itemname": "Extra", "itemtype": "manual", "graderaw": 5.0},
			map[string]any{"id": 8, "itemname": "Sheet 1", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 61,
				"gradeishidden": 1, "grademax": 10})
	})
	c := items(e.ok(tools.ToolGradeSum, `{"courseId":12}`), "courses")[0]
	if c["points"] != float64(8) || c["percent"] != float64(80) || c["hidden"] != float64(2) {
		t.Errorf("grade summary: %v", c)
	}
	if lo := list(c["leftOut"]); len(lo) != 1 || lo[0] != "Extra" {
		t.Errorf("left out: %v", c["leftOut"])
	}
	c = items(e.ok(tools.ToolAdmission, `{"courseId":12}`), "courses")[0]
	for _, s := range items(c, "sheets") {
		if s["title"] == "Sheet 1" && s["result"] != "hidden" {
			t.Errorf("hidden sheet: %v", s)
		}
	}
	if obj(c["combined"])["open"] != float64(0) {
		t.Errorf("a hidden grade counts as open: %v", c["combined"])
	}
}

var minuteTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\dZ$`)

// Concise answers name each course once and keep only the ids a
// follow-up call needs.
func TestConciseAnswersAreLean(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolDue, `{"days":30}`)
	for _, it := range items(v, "items") {
		if it["id"] != nil || it["course"] != nil || it["courseId"] == nil {
			t.Errorf("concise item: %v", it)
		}
		if d, _ := it["due"].(string); !minuteTime.MatchString(d) {
			t.Errorf("due with seconds: %v", it["due"])
		}
	}
	if names := obj(v["courseNames"]); names["12"] != "ALGO" || names["13"] != "DB" {
		t.Errorf("course names: %v", v["courseNames"])
	}
	v = e.ok(tools.ToolDue, `{"days":30,"detail":"full"}`)
	if it := items(v, "items")[0]; it["id"] == nil || it["course"] == nil || v["courseNames"] != nil {
		t.Errorf("full item: %v", it)
	}
	for _, it := range items(e.ok(tools.ToolOverview, `{}`), "next") {
		if it["id"] != nil || it["course"] != nil {
			t.Errorf("overview next: %v", it)
		}
	}

	rule := `"rule":{"combined":{"value":50,"unit":"percent"},"perSheet":{"value":5,"unit":"points"},"expectedSheets":4}`
	c := items(e.ok(tools.ToolAdmission, `{"courseId":12,`+rule+`}`), "courses")[0]
	if c["rule"] != nil || c["perSheet"] != nil || c["summary"] == "" || c["combined"] == nil || c["state"] == nil {
		t.Errorf("concise admission: %v", c)
	}
	for _, s := range items(c, "sheets") {
		if s["result"] != "open" && s["result"] != "fail" {
			t.Errorf("concise admission lists a %v sheet", s["result"])
		}
	}
	c = items(e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full",`+rule+`}`), "courses")[0]
	if c["rule"] == nil || c["perSheet"] == nil || len(list(c["sheets"])) != 4 {
		t.Errorf("full admission: %v", c)
	}
}

// Tool texts stay short: the shared sentences (live, nothing stored, what
// a term is) live in the server instructions, not in every description.
func TestToolTextsLeaveSharedSentencesOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, tl := range e.reg.Tools() {
		if tl.Group != tools.GroupRead && tl.Group != tools.GroupTeach {
			continue
		}
		if strings.Contains(tl.Description, "nothing is stored") {
			t.Errorf("%s repeats the live note", tl.Name)
		}
		props := obj(tl.InputSchema["properties"])
		if term := obj(props["term"]); term != nil {
			d, _ := term["description"].(string)
			if strings.Contains(d, "210") || len(d) > 80 {
				t.Errorf("%s: long term text %q", tl.Name, d)
			}
			if tl.Name == tools.ToolOverview && strings.Contains(d, "courseId") {
				t.Errorf("%s has no courseId: %q", tl.Name, d)
			}
		}
	}
	adm, _ := e.reg.Lookup(tools.ToolAdmission)
	raw, _ := json.Marshal(adm.InputSchema)
	if len(raw) > 2600 {
		t.Errorf("admission input schema: %d bytes", len(raw))
	}
}

// The grade summary with a course and detail full gives everything a
// grade item list gave.
func TestGradeSummaryFullHasEveryGradeItemField(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if _, ok := e.reg.Lookup("moodle_grade_items"); ok {
		t.Error("moodle_grade_items is still a tool of its own")
	}
	c := items(e.ok(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`), "courses")[0]
	l := items(c, "lines")[0]
	want := map[string]any{"name": "Sheet 2", "type": "mod", "module": "assign", "cmid": float64(506), "grade": "8,00",
		"points": float64(8), "min": float64(0), "max": float64(10), "range": "0–10", "percentage": "80,00 %", "letter": "B",
		"weight": 0.5, "average": "6,50", "rank": float64(3), "users": float64(120), "feedback": "Good work"}
	for k, v := range want {
		if l[k] != v {
			t.Errorf("line %s = %v, want %v", k, l[k], v)
		}
	}
	if l["gradedAt"] == nil || c["rank"] != float64(3) || c["users"] != float64(120) {
		t.Errorf("graded date or course rank: %v", c)
	}
	// Items not graded yet are listed too.
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo],
			map[string]any{"id": 9, "itemname": "Sheet 1", "itemtype": "mod", "itemmodule": "assign", "grademax": 10})
	})
	c = items(e.ok(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`), "courses")[0]
	if len(list(c["lines"])) != 2 {
		t.Errorf("ungraded item missing: %v", c["lines"])
	}
}

// conforms checks an answer against the tool's output schema.
func (e *env) conforms(name, args string) {
	e.t.Helper()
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
	a := e.call(name, args, tools.Confirm{})
	if a.Err != "" {
		e.t.Fatalf("%s %s: %s", name, args, a.Err)
	}
	var inst any
	_ = json.Unmarshal(a.Value, &inst)
	if err := rs.Validate(inst); err != nil {
		e.t.Errorf("%s %s: answer does not match the output schema: %v\n%s", name, args, err, a.Value)
	}
}

// Every read tool declares an output schema, takes detail, and answers
// both ways as its schema says.
func TestEveryReadToolHasAnOutputSchemaAndDetail(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedSecondCourse(e.f)
	e.f.SeedTeacher()
	calls := map[string]string{
		tools.ToolOverview: `{"days":30}`, tools.ToolDue: `{"days":30}`, tools.ToolGradeSum: `{}`, tools.ToolAdmission: `{}`,
		tools.ToolWhatsNew: `{}`, tools.ToolMyCourses: `{}`, tools.ToolCourseContents: `{"courseId":12}`,
		tools.ToolAssignments: `{}`, tools.ToolCalendar: `{}`, tools.ToolForums: `{"courseId":12,"forumId":32}`,
		tools.ToolForumPosts: `{"discussionId":101}`, tools.ToolParticipants: `{"courseId":12}`, tools.ToolQuizzes: `{}`,
		tools.ToolResources: `{}`, tools.ToolGroups: `{}`, tools.ToolRecordings: `{}`, tools.ToolGradingQ: `{}`,
		tools.ToolSubmissions: `{"courseId":14,"assignmentId":81}`,
	}
	for _, tl := range e.reg.Tools() {
		if tl.Group != tools.GroupRead && tl.Group != tools.GroupTeach {
			continue
		}
		args, ok := calls[tl.Name]
		if !ok {
			t.Errorf("%s: no conformance call", tl.Name)
			continue
		}
		if _, ok := obj(tl.InputSchema["properties"])["detail"]; !ok {
			t.Errorf("%s takes no detail", tl.Name)
		}
		e.conforms(tl.Name, args)
		e.conforms(tl.Name, strings.TrimSuffix(args, "}")+map[bool]string{true: "", false: ","}[args == "{}"]+`"detail":"full"}`)
	}
	// Concise leaves out what full adds.
	short := e.call(tools.ToolCalendar, `{}`, tools.Confirm{}).Value
	long := e.call(tools.ToolCalendar, `{"detail":"full"}`, tools.Confirm{}).Value
	if len(short) >= len(long) || strings.Contains(string(short), "Room 1.101</p>") {
		t.Errorf("calendar concise %d bytes, full %d", len(short), len(long))
	}
}

// A lecturer in no group filters by the group's name.
func TestTeacherToolsFilterByGroupName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		e.f.AssignParticipants[82] = []map[string]any{}
		e.f.AssignParticipants[83] = []map[string]any{}
	})
	v := e.ok(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"group":"tutorial b"}`)
	if ps := items(v, "people"); len(ps) != 2 || obj(v["counts"])["participants"] != float64(2) {
		t.Errorf("submissions of a group by name: %v", v)
	}
	v = e.ok(tools.ToolGradingQ, `{"courseId":14,"group":"Tutorial A","detail":"full"}`)
	var a81 map[string]any
	for _, a := range items(items(v, "courses")[0], "assignments") {
		if a["name"] == "Exercise 5" {
			a81 = a
		}
	}
	if a81 == nil || a81["participants"] != float64(2) || a81["submitted"] != float64(2) || a81["needsGrading"] != float64(1) || v["teaching"] != true {
		t.Errorf("queue of a group by name: %v", v)
	}
	if strings.Contains(string(e.call(tools.ToolGradingQ, `{"courseId":14,"group":"Tutorial A","detail":"full"}`, tools.Confirm{}).Value), "Alex") {
		t.Error("the queue shows names")
	}
	e.fails(tools.ToolGradingQ, `{"group":"Tutorial A"}`, "courseId")
	e.fails(tools.ToolGradingQ, `{"courseId":14,"group":"A","groupId":2}`, "not both")
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"group":"A","groupId":2}`, "not both")
}
