// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// addAssignment gives the ALGO course one more assignment.
func addAssignment(e *env, a map[string]any) {
	e.f.Lock(func() {
		a["course"] = testmoodle.CourseAlgo
		e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], a)
	})
}

// notSubmitted is a submission status without a submission.
func notSubmitted() map[string]any {
	return map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"}, "cansubmit": true}, "warnings": []any{}}
}

// The counts of moodle_due add up the items by kind and state.
func TestDueCountsMatchTheItems(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	addAssignment(e, map[string]any{"id": 90, "cmid": 590, "name": "Overdue sheet", "duedate": testmoodle.Now - 86400, "grade": 5})
	e.f.Lock(func() {
		e.f.Status[90] = notSubmitted()
		e.f.ActionEvents = append(e.f.ActionEvents, map[string]any{"id": 905, "name": "Lab slot", "modulename": "scheduler",
			"instance": 1, "eventtype": "due", "timestart": testmoodle.Now + 3600, "course": map[string]any{"id": testmoodle.CourseAlgo}})
	})
	v := e.ok(tools.ToolDue, `{"days":7}`)
	want := map[string]int{}
	for _, it := range items(v, "items") {
		want["total"]++
		switch it["kind"] {
		case "assignment":
			want["assignments"]++
		case "quiz":
			want["quizzes"]++
		default:
			want["other"]++
		}
		if it["overdue"] == true {
			want["overdue"]++
		}
		if it["status"] == "teaching" {
			want["teaching"]++
		}
		if it["needsAction"] == true {
			want["needsAction"]++
		}
	}
	c := obj(v["counts"])
	for _, k := range []string{"total", "assignments", "other", "overdue", "teaching", "needsAction"} {
		if want[k] == 0 || c[k] != float64(want[k]) {
			t.Errorf("counts.%s = %v, items show %d", k, c[k], want[k])
		}
	}
}

// An overdue sheet without a cut-off can still be handed in: it stays
// not_submitted, overdue and needs action.
func TestDueOverdueWithoutCutoff(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	addAssignment(e, map[string]any{"id": 90, "cmid": 590, "name": "Overdue sheet", "duedate": testmoodle.Now - 86400, "cutoffdate": 0, "grade": 5})
	e.f.Lock(func() { e.f.Status[90] = notSubmitted() })
	for _, it := range items(e.ok(tools.ToolDue, `{}`), "items") {
		if it["name"] == "Overdue sheet" {
			if it["status"] != "not_submitted" || it["overdue"] != true || it["needsAction"] != true {
				t.Errorf("overdue sheet %v", it)
			}
			return
		}
	}
	t.Error("the overdue sheet is not listed")
}

// A term without courses answers without errors and without truncated;
// a full first timeline page with a good second page has no errors.
func TestDueCleanAnswers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolDue, `{"term":"future"}`)
	if v["errors"] != nil || v["incomplete"] != nil || v["truncated"] != nil {
		t.Errorf("no courses: %v", v)
	}
	if v := e.ok(tools.ToolDue, `{}`); v["truncated"] != nil || v["omitted"] != nil {
		t.Errorf("a small answer is truncated: %v", v)
	}
	seedTimeline(e.f, 60)
	if v := e.ok(tools.ToolDue, `{"days":30}`); v["errors"] != nil || v["incomplete"] != nil {
		t.Errorf("two good timeline pages: %v", v["errors"])
	}
}

// Assignments due exactly at the window's first and last second are in
// it; an undated one costs no status read.
func TestDueWindowEdges(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	from := time.Date(2026, time.December, 11, 0, 0, 0, 0, time.UTC).Unix()
	to := time.Date(2026, time.December, 18, 23, 59, 59, 0, time.UTC).Unix()
	addAssignment(e, map[string]any{"id": 91, "cmid": 591, "name": "At start", "duedate": from, "grade": 5})
	addAssignment(e, map[string]any{"id": 92, "cmid": 592, "name": "At end", "duedate": to, "grade": 5})
	addAssignment(e, map[string]any{"id": 93, "cmid": 593, "name": "Undated", "duedate": 0, "grade": 5})
	v := e.ok(tools.ToolDue, `{"days":7,"overdueDays":0}`)
	got := map[string]bool{}
	for _, it := range items(v, "items") {
		got[it["name"].(string)] = true
	}
	if !got["At start"] || !got["At end"] || got["Undated"] {
		t.Errorf("items %v", got)
	}
	if n := e.f.Count(moodle.FnSubmissionStatus); n != 3 {
		t.Errorf("%d status reads, want 3 (Sheet 1, At start, At end)", n)
	}
}

// A late assignment whose cut-off is still ahead and whose extension
// reaches into the window is listed; one whose cut-off passed is not
// read.
func TestDueLateWithCutoffAhead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ext := notSubmitted()
	ext["lastattempt"].(map[string]any)["extensionduedate"] = testmoodle.Now + 2*86400
	addAssignment(e, map[string]any{"id": 94, "cmid": 594, "name": "Extended", "duedate": testmoodle.Now - 30*86400,
		"cutoffdate": testmoodle.Now + 5*86400, "grade": 5})
	addAssignment(e, map[string]any{"id": 95, "cmid": 595, "name": "Closed", "duedate": testmoodle.Now - 30*86400,
		"cutoffdate": testmoodle.Now - 20*86400, "grade": 5})
	e.f.Lock(func() { e.f.Status[94], e.f.Status[95] = ext, ext })
	v := e.ok(tools.ToolDue, `{}`)
	got := map[string]bool{}
	for _, it := range items(v, "items") {
		got[it["name"].(string)] = true
	}
	if !got["Extended"] || got["Closed"] {
		t.Errorf("items %v", got)
	}
	if n := e.f.Count(moodle.FnSubmissionStatus); n != 2 {
		t.Errorf("%d status reads, want 2 (Sheet 1, Extended)", n)
	}
}

// The caps: more than 60 quizzes in the window are cut and counted; late
// assignments only fill what 60 in-window ones leave free.
func TestDueCapsCountQuizzesAndLimitLateReads(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		qs := e.f.ByCourses["mod_quiz_get_quizzes_by_courses"]
		for i := range 63 {
			qs = append(qs, map[string]any{"id": 3000 + i, "coursemodule": 3000 + i, "course": testmoodle.CourseAlgo,
				"name": "Q" + strconv.Itoa(i), "timeopen": testmoodle.Now - 86400, "timeclose": testmoodle.Now + int64(i+1)*3600, "grade": 1})
		}
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = qs
	})
	v := e.ok(tools.ToolDue, `{"days":7}`)
	if v["truncated"] != true || v["omitted"] != float64(3) {
		t.Errorf("63 quizzes: truncated %v, omitted %v", v["truncated"], v["omitted"])
	}

	e = newEnv(t)
	manyAssignments(e, 0)
	e.f.Lock(func() {
		for i := range 60 {
			id := 4000 + i
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{"id": id, "cmid": id,
				"course": testmoodle.CourseAlgo, "name": "In " + strconv.Itoa(i), "duedate": testmoodle.Now + int64(i+1)*600, "grade": 1})
		}
		for i := range 10 {
			id := 4500 + i
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{"id": id, "cmid": id,
				"course": testmoodle.CourseAlgo, "name": "Late " + strconv.Itoa(i), "duedate": testmoodle.Now - 30*86400, "grade": 1})
		}
	})
	e.ok(tools.ToolDue, `{"days":7}`)
	if n := e.f.Count(moodle.FnSubmissionStatus); n > 60 {
		t.Errorf("%d status reads, the cap is 60", n)
	}
}

// Of more than 60 assignments the cap keeps those closest to now, on
// both sides of it.
func TestDueCapKeepsTheClosest(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Assignments[testmoodle.CourseAlgo] = nil
		e.f.Assignments[testmoodle.CourseDB] = nil
		add := func(id int, due int64) {
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{"id": id, "cmid": id,
				"course": testmoodle.CourseAlgo, "name": "A" + strconv.Itoa(id), "duedate": due, "grade": 1})
			e.f.Status[int64(id)] = notSubmitted()
		}
		for i := range 35 {
			add(5000+i, testmoodle.Now-int64(i+1)*3600)         // past, 1 to 35 hours ago
			add(5100+i, testmoodle.Now+int64(i+1)*3600)         // ahead, 1 to 35 hours
			add(5200+i, testmoodle.Now+int64(i+1)*3600+5*86400) // far ahead
		}
	})
	v := e.ok(tools.ToolDue, `{"days":14,"overdueDays":14,"detail":"full"}`)
	near := 0
	for _, it := range items(v, "items") {
		if id := int(it["id"].(float64)); it["kind"] == "assignment" && id < 5200 {
			near++
		}
	}
	if near != 60 {
		t.Errorf("%d of the 60 closest assignments kept", near)
	}
}

// Quizzes: the maximum points show; an open quiz without a deadline
// shows when it opened, a dated one does not.
func TestDueQuizPointsAndOpens(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = append(e.f.ByCourses["mod_quiz_get_quizzes_by_courses"],
			map[string]any{"id": 73, "coursemodule": 510, "course": testmoodle.CourseAlgo, "name": "Open quiz", "timeopen": testmoodle.Now - 86400, "grade": 4})
	})
	v := e.ok(tools.ToolDue, `{"days":30}`)
	seen := 0
	for _, it := range items(v, "items") {
		switch it["name"] {
		case "Quiz 1":
			seen++
			if it["maxPoints"] != float64(10) || it["opens"] != nil {
				t.Errorf("dated quiz %v", it)
			}
		case "Open quiz":
			seen++
			if it["opens"] == nil || it["due"] != nil {
				t.Errorf("open quiz %v", it)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d of 2 quizzes listed", seen)
	}
}

// The arguments: overdueDays 0 to 60 (both ends included) and only open
// or all.
func TestDueArguments(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, args := range []string{`{"overdueDays":0}`, `{"overdueDays":14}`, `{"overdueDays":60}`, `{"only":"all"}`, `{"only":"open"}`} {
		e.ok(tools.ToolDue, args)
	}
	for _, args := range []string{`{"overdueDays":-1}`, `{"overdueDays":61}`} {
		e.fails(tools.ToolDue, args, "between 0 and 60")
	}
	e.fails(tools.ToolDue, `{"only":"foo"}`, "one of: open, all")
}

// An assignment or quiz without points shows no maximum.
func TestDueZeroPointsHaveNoMaximum(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	addAssignment(e, map[string]any{"id": 96, "cmid": 596, "name": "No points", "duedate": testmoodle.Now + 3600, "grade": 0})
	e.f.Lock(func() {
		e.f.Status[96] = notSubmitted()
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = append(e.f.ByCourses["mod_quiz_get_quizzes_by_courses"],
			map[string]any{"id": 74, "coursemodule": 511, "course": testmoodle.CourseAlgo, "name": "Survey quiz",
				"timeopen": testmoodle.Now - 86400, "timeclose": testmoodle.Now + 3600, "grade": 0})
	})
	seen := 0
	for _, it := range items(e.ok(tools.ToolDue, `{}`), "items") {
		if it["name"] == "No points" || it["name"] == "Survey quiz" {
			seen++
			if _, ok := it["maxPoints"]; ok {
				t.Errorf("%v has a maximum", it)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d of 2 items listed", seen)
	}
}
