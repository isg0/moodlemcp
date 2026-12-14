// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"slices"
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// seedSecondCourse gives the DB course what the ALGO course has, so an
// answer that lands on the wrong course shows: a graded sheet, grade
// items, changes, a forum with a new discussion, a group, a lecture room
// with a recording and a graded quiz.
func seedSecondCourse(f *testmoodle.Fake) {
	const db = testmoodle.CourseDB
	f.Lock(func() {
		f.Status[63] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "submitted"},
			"gradingstatus": "graded"}, "feedback": map[string]any{"gradefordisplay": "12,00 / 20,00"}, "warnings": []any{}}
		f.NoGrades[db] = false
		f.GradeItems[db] = []map[string]any{
			{"id": 20, "itemname": "DB sheet", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 63, "graderaw": 12.0, "grademax": 20},
			{"id": 21, "itemname": "", "itemtype": "course", "gradeformatted": "12,00"},
		}
		f.Contents[db] = []map[string]any{{"id": 3, "name": "General", "section": 0, "modules": []map[string]any{
			{"id": 601, "name": "DB sheet", "instance": 63, "modname": "assign"},
			{"id": 602, "name": "DB forum", "instance": 33, "modname": "forum"},
		}}}
		f.Updates[db] = []map[string]any{
			{"contextlevel": "module", "id": 601, "updates": []map[string]any{{"name": "gradeitems", "timeupdated": testmoodle.Now - 300}}},
			{"contextlevel": "module", "id": 602, "updates": []map[string]any{{"name": "discussions", "timeupdated": testmoodle.Now - 900, "itemids": []int64{301}}}},
		}
		f.Discussions[33] = []map[string]any{{"id": 3011, "discussion": 301, "name": "Normal forms", "subject": "Normal forms",
			"userfullname": "Dee Bee", "created": testmoodle.Now - 900, "timemodified": testmoodle.Now - 900, "numreplies": 0}}
		f.Groups[db] = []map[string]any{{"id": 4, "name": "Tutorial DB", "description": ""}}
		bbb := "mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses"
		f.ByCourses[bbb] = append(f.ByCourses[bbb], map[string]any{"id": 92, "coursemodule": 603, "course": db, "name": "DB room"})
		f.Recordings[92] = []map[string]any{{"playback": `<a href="https://bbb.example.org/playback/db">Play</a>`, "recording": "DB lecture 1",
			"date": float64(testmoodle.LastWeek)}}
		f.BestGrades[72] = 4
		f.QuizAttempts[72] = []map[string]any{{"state": "inprogress", "timestart": testmoodle.Now - 600}}
		f.ByCourses["mod_quiz_get_quizzes_by_courses"][1]["timeclose"] = testmoodle.Now + 2*86400
	})
}

// lexical answers a batch in the order of its keys sorted as text
// ("requests[10]" before "requests[2]"), the mistake the host app made.
func lexical(r []map[string]any) []map[string]any {
	idx := make([]string, len(r))
	for i := range r {
		idx[i] = strconv.Itoa(i)
	}
	slices.Sort(idx)
	out := make([]map[string]any, len(r))
	for j, k := range idx {
		i, _ := strconv.Atoi(k)
		out[j] = r[i]
	}
	return out
}

// Whatever order Moodle answers a batch in, every tool answers as with
// answers in step: no status, grade, change, group or recording lands on
// another assignment, course, quiz or room.
func TestSwappedBatchAnswersLandOnTheirEntity(t *testing.T) {
	t.Parallel()
	calls := []struct{ name, args string }{
		{tools.ToolOverview, `{"days":30,"detail":"full"}`},
		{tools.ToolDue, `{"days":30,"detail":"full"}`},
		{tools.ToolGradeSum, `{"detail":"full"}`},
		{tools.ToolAdmission, `{"detail":"full"}`},
		{tools.ToolWhatsNew, `{"detail":"full"}`},
		{tools.ToolGradingQ, `{"detail":"full"}`},
		{tools.ToolAssignments, `{}`},
		{tools.ToolQuizzes, `{}`},
		{tools.ToolGroups, `{}`},
		{tools.ToolRecordings, `{}`},
		{tools.ToolResources, `{}`},
	}
	for _, c := range []struct {
		name    string
		reorder func([]map[string]any) []map[string]any
	}{
		{"reversed", func(r []map[string]any) []map[string]any { slices.Reverse(r); return r }},
		{"rotated", func(r []map[string]any) []map[string]any { return append(r[1:], r[0]) }},
		{"text order", lexical},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			seedSecondCourse(e.f)
			e.f.SeedTeacher()
			e.f.Lock(func() {
				// Twelve quizzes: a batch long enough for the text order to differ.
				for i := range 10 {
					id := int64(700 + i)
					e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = append(e.f.ByCourses["mod_quiz_get_quizzes_by_courses"],
						map[string]any{"id": id, "coursemodule": 900 + id, "course": testmoodle.CourseAlgo, "name": "Quiz " + strconv.Itoa(i+2)})
					e.f.BestGrades[id] = float64(i)
				}
			})
			want := make([][]byte, len(calls))
			for i, cl := range calls {
				want[i] = e.call(cl.name, cl.args, tools.Confirm{}).Value
			}
			e.f.Lock(func() { e.f.Reorder = c.reorder })
			for i, cl := range calls {
				got := e.call(cl.name, cl.args, tools.Confirm{}).Value
				if !bytes.Equal(got, want[i]) {
					t.Errorf("%s %s with answers out of step:\n got %s\nwant %s", cl.name, cl.args, got, want[i])
				}
			}
			if e.f.Reordered == 0 {
				t.Error("no batch was answered out of step")
			}
		})
	}
}
