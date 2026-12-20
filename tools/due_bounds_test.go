// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// dueWindowOf is the window of a moodle_due answer in Unix seconds: from
// is a day start, to the last second of a day (the stamps have minutes).
func dueWindowOf(t *testing.T, v map[string]any) (from, to int64) {
	t.Helper()
	w := obj(v["window"])
	parse := func(k string) int64 {
		s, _ := w[k].(string)
		at, err := time.Parse("2006-01-02T15:04Z07:00", s)
		if err != nil {
			t.Fatalf("window %s %q: %v", k, s, err)
		}
		return at.Unix()
	}
	return parse("from"), parse("to") + 59
}

// dueByName are the items of a moodle_due answer by name.
func dueByName(v map[string]any) map[string]map[string]any {
	got := map[string]map[string]any{}
	for _, it := range items(v, "items") {
		got[it["name"].(string)] = it
	}
	return got
}

// addQuiz gives the ALGO course one more quiz.
func addQuiz(e *env, q map[string]any) {
	e.f.Lock(func() {
		q["course"] = testmoodle.CourseAlgo
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = append(e.f.ByCourses["mod_quiz_get_quizzes_by_courses"], q)
	})
}

// The window holds both of its ends: an extension of an old sheet to the
// first or the last second of the window brings the sheet into it.
func TestDueExtensionAtTheWindowEnds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const args = `{"days":7,"overdueDays":0}`
	from, to := dueWindowOf(t, e.ok(tools.ToolDue, args))
	sheets := []struct {
		id        int64
		name      string
		extension int64
	}{{66, "Old sheet A", from}, {67, "Old sheet B", to}}
	for _, s := range sheets {
		addAssignment(e, map[string]any{"id": s.id, "cmid": 500 + s.id, "name": s.name, "duedate": testmoodle.Now - 30*86400, "grade": 10})
		e.f.Lock(func() {
			e.f.Status[s.id] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"},
				"cansubmit": true, "extensionduedate": s.extension}, "warnings": []any{}}
		})
	}
	got := dueByName(e.ok(tools.ToolDue, args))
	for _, s := range sheets {
		if got[s.name] == nil {
			t.Errorf("%s (extension to a window end) is not listed", s.name)
		}
	}
}

// A quiz that closed at the first second of the window, with an attempt
// still in its grace period, is due in it; one that closes at its last
// second is due in it too, not after it.
func TestDueQuizClosingAtTheWindowEnds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const args = `{"days":7,"overdueDays":0}`
	from, to := dueWindowOf(t, e.ok(tools.ToolDue, args))
	addQuiz(e, map[string]any{"id": 81, "coursemodule": 581, "name": "Closed at midnight", "timeopen": from - 7*86400, "timeclose": from, "grade": 5})
	e.f.Lock(func() { e.f.QuizAttempts[81] = []map[string]any{{"state": "overdue", "timestart": from - 600}} })
	addQuiz(e, map[string]any{"id": 82, "coursemodule": 582, "name": "Closing at the end", "timeopen": testmoodle.Now - 86400, "timeclose": to, "grade": 5})
	got := dueByName(e.ok(tools.ToolDue, args))
	if q := got["Closed at midnight"]; q == nil || q["afterWindow"] != nil {
		t.Errorf("a quiz closing at the window's start: %v", q)
	}
	if q := got["Closing at the end"]; q == nil || q["afterWindow"] != nil {
		t.Errorf("a quiz closing at the window's end: %v", q)
	}
}

// A quiz opening this very second is open: without a close date it has
// no deadline, and with a close date after the window it is listed as
// open now.
func TestDueQuizOpeningNow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	addQuiz(e, map[string]any{"id": 83, "coursemodule": 583, "name": "Open-ended", "timeopen": testmoodle.Now, "grade": 5})
	addQuiz(e, map[string]any{"id": 84, "coursemodule": 584, "name": "Long", "timeopen": testmoodle.Now, "timeclose": testmoodle.Now + 40*86400, "grade": 5})
	got := dueByName(e.ok(tools.ToolDue, `{"days":7}`))
	if q := got["Open-ended"]; q == nil || q["due"] != nil || q["opens"] == nil {
		t.Errorf("a quiz without a close date opening now: %v", q)
	}
	if q := got["Long"]; q == nil || q["afterWindow"] != true {
		t.Errorf("a quiz opening now and closing after the window: %v", q)
	}
}

// A sheet handed in and due this very second is not past yet: it stays.
func TestDueHandedInAndDueNowStays(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	addAssignment(e, map[string]any{"id": 91, "cmid": 591, "name": "Due now", "duedate": testmoodle.Now, "grade": 5})
	e.f.Lock(func() {
		e.f.Status[91] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "submitted"}}, "warnings": []any{}}
	})
	if it := dueByName(e.ok(tools.ToolDue, `{}`))["Due now"]; it == nil || it["status"] != "submitted" {
		t.Errorf("a handed-in sheet due now: %v", it)
	}
}

// A timeline whose two pages end exactly at now is not cut before now:
// the note asks for a shorter window, not for fewer overdue days.
func TestTimelineCutAtNow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for i := range 110 {
			e.f.ActionEvents = append(e.f.ActionEvents, map[string]any{"id": 9500 + i, "name": "Lab", "modulename": "scheduler",
				"instance": 1, "eventtype": "due", "timestart": testmoodle.Now - 99*600 + int64(i)*600,
				"course": map[string]any{"id": testmoodle.CourseAlgo}})
		}
	})
	v := e.ok(tools.ToolDue, `{}`)
	if want := time.Unix(testmoodle.Now, 0).UTC().Format("2006-01-02T15:04Z"); v["completeUntil"] != want {
		t.Fatalf("completeUntil %v, want %s", v["completeUntil"], want)
	}
	if note, _ := v["note"].(string); !strings.Contains(note, "shorter days window") {
		t.Errorf("note %q", note)
	}
}
