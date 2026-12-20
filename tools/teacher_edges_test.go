// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// queueAssignment finds an assignment of a grading queue by name.
func queueAssignment(v map[string]any, name string) map[string]any {
	for _, c := range items(v, "courses") {
		for _, a := range items(c, "assignments") {
			if a["name"] == name {
				return a
			}
		}
	}
	return nil
}

// A queue of exactly 60 assignments is whole.
func TestGradingQueueAtTheCap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		for i := range 57 {
			id := int64(8100 + i)
			e.f.Assignments[testmoodle.CourseTeach] = append(e.f.Assignments[testmoodle.CourseTeach], map[string]any{"id": id, "cmid": id,
				"course": testmoodle.CourseTeach, "name": "Extra " + strconv.Itoa(i), "duedate": testmoodle.Now + 86400, "grade": 1})
			e.f.Status[id] = e.f.Status[82]
		}
	})
	if v := e.ok(tools.ToolGradingQ, `{"courseId":14}`); v["truncated"] != nil || v["omitted"] != nil {
		t.Errorf("60 assignments: truncated %v, omitted %v", v["truncated"], v["omitted"])
	}
}

// One assignment over the cap: the queue keeps the most urgent ones (a
// past due date first, then the nearest), drops the one due last and says
// how many it left out, so a teacher never takes a cut list for all.
func TestGradingQueueOverTheCapKeepsTheUrgent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		for i := range 58 {
			id := int64(8100 + i)
			e.f.Assignments[testmoodle.CourseTeach] = append(e.f.Assignments[testmoodle.CourseTeach], map[string]any{"id": id, "cmid": id,
				"course": testmoodle.CourseTeach, "name": "Extra " + strconv.Itoa(i), "duedate": testmoodle.Now + 86400, "grade": 1})
			e.f.Status[id] = e.f.Status[82]
		}
	})
	v := e.ok(tools.ToolGradingQ, `{"courseId":14,"detail":"full"}`)
	if v["truncated"] != true || v["omitted"] != float64(1) {
		t.Errorf("61 assignments: truncated %v, omitted %v", v["truncated"], v["omitted"])
	}
	if queueAssignment(v, "Exercise 5") == nil {
		t.Error("the overdue assignment was cut")
	}
	if queueAssignment(v, "Exercise 15") != nil {
		t.Error("the assignment due last was kept over the cap")
	}
	if got := e.f.Count(moodle.FnSubmissionStatus); got != 60 {
		t.Errorf("status reads: %d, want 60", got)
	}
}

// The queue's notes: a student in every course, a course that lists
// nothing to grade, and courses without any grading summary.
func TestGradingQueueNotes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if note, _ := e.ok(tools.ToolGradingQ, `{}`)["note"].(string); !strings.Contains(note, "student in every course") {
		t.Errorf("student everywhere: %q", note)
	}
	e.f.Lock(func() { e.f.Roles[testmoodle.CourseAlgo] = []string{"teacher"} })
	if note, _ := e.ok(tools.ToolGradingQ, `{}`)["note"].(string); !strings.Contains(note, "lists no assignment the user may grade") {
		t.Errorf("nothing to grade: %q", note)
	}
	e = newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		for _, id := range []int64{81, 82, 83} {
			e.f.Status[id] = map[string]any{"lastattempt": map[string]any{"gradingstatus": "notgraded"}, "warnings": []any{}}
		}
	})
	v := e.ok(tools.ToolGradingQ, `{"courseId":14}`)
	if note, _ := v["note"].(string); v["teaching"] != false || !strings.Contains(note, "no grading summary") {
		t.Errorf("no summaries: teaching %v, note %q", v["teaching"], note)
	}
}

// Past deadlines come first (latest first, one due exactly now among
// them), then upcoming ones by date, then those without a date.
func TestGradingQueueOrder(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		var as []map[string]any
		for _, d := range []struct {
			name string
			due  int64
		}{{"Later", testmoodle.Now + 200}, {"Undated", 0}, {"Sooner", testmoodle.Now + 100}, {"Past", testmoodle.Now - 50},
			{"Now", testmoodle.Now}, {"Older", testmoodle.Now - 100}} {
			id := int64(8200 + len(as))
			as = append(as, map[string]any{"id": id, "cmid": id, "course": testmoodle.CourseTeach, "name": d.name, "duedate": d.due, "grade": 1})
			e.f.Status[id] = e.f.Status[82]
		}
		e.f.Assignments[testmoodle.CourseTeach] = as
	})
	var got []string
	for _, a := range items(items(e.ok(tools.ToolGradingQ, `{"courseId":14,"detail":"full"}`), "courses")[0], "assignments") {
		got = append(got, a["name"].(string))
	}
	if strings.Join(got, ",") != "Now,Past,Older,Sooner,Later,Undated" {
		t.Errorf("order %v", got)
	}
}

// By group name the queue counts drafts and missing submissions of the
// group's members and is not cut for a small group.
func TestGradingQueueGroupCounts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		e.f.AssignParticipants[82] = []map[string]any{}
		e.f.AssignParticipants[83] = []map[string]any{}
	})
	v := e.ok(tools.ToolGradingQ, `{"courseId":14,"group":"Tutorial B","detail":"full"}`)
	a := queueAssignment(v, "Exercise 5")
	if a == nil || a["drafts"] != float64(1) || a["notSubmitted"] != float64(1) || v["truncated"] != nil {
		t.Errorf("group counts %v, truncated %v", a, v["truncated"])
	}
}

// The concise submissions list names at most 100 people.
func TestSubmissionsConciseNameCap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		var ps []map[string]any
		for i := range 101 {
			ps = append(ps, map[string]any{"id": 3000 + i, "fullname": "P " + strconv.Itoa(i), "submitted": false,
				"requiregrading": false, "submissionstatus": "new", "groupid": 1})
		}
		e.f.AssignParticipants[81] = ps
	})
	v := e.ok(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81}`)
	if n := len(list(v["people"])); n != 100 || v["truncated"] != true {
		t.Errorf("101 people: %d listed, truncated %v", n, v["truncated"])
	}
}
