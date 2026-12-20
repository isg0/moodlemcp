// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// ruleLabels are the exam rules of a course's practice answer, sorted.
func ruleLabels(t *testing.T, e *env, course int64) []string {
	t.Helper()
	p := obj(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"practice","courseId":`+itoa(course)+`}`)["practice"])
	var got []string
	for _, r := range list(p["rules"]) {
		got = append(got, obj(r)["label"].(string))
	}
	slices.Sort(got)
	return got
}

// The exam rules of a teaching text are its sentences that name the
// exam, each whole: a sentence ends at . ! or ? before a space or the
// end, never at the dot of an ordinal ("3. Woche"), and a sentence that
// names no exam is no rule. A description of only a dot (a placeholder)
// is no sentence.
func TestGraphSyncSplitsRulesIntoSentences(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	e.f.Lock(func() {
		e.f.Contents[testmoodle.CourseAlgo] = []map[string]any{{"id": 70, "name": "Organisatorisches", "section": 1, "modules": []map[string]any{
			{"id": 971, "name": "Hinweise", "instance": 971, "modname": "label",
				"description": "<p>Die Klausur ist in der 3. Woche. Fragen zum Bonus? Im Forum! Hilfsmittel: keine.</p>"},
			{"id": 972, "name": "Forum", "instance": 972, "modname": "forum", "description": "<p>.</p>"},
		}}}
	})
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":`+itoa(testmoodle.CourseAlgo)+`,"outlines":false}`)
	want := []string{"Die Klausur ist in der 3. Woche.", "Fragen zum Bonus?", "Hilfsmittel: keine."}
	if got := ruleLabels(t, e, testmoodle.CourseAlgo); !slices.Equal(got, want) {
		t.Errorf("rules %q, want %q", got, want)
	}
}

// A course keeps at most 20 exam rules, however long its rules text is.
func TestGraphSyncCapsTheRulesOfACourse(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	var text strings.Builder
	for i := range 25 {
		fmt.Fprintf(&text, "<p>Klausurregel %d gilt.</p>", i+1)
	}
	e.f.Lock(func() {
		e.f.Contents[testmoodle.CourseAlgo] = []map[string]any{{"id": 70, "name": "Organisatorisches", "section": 1, "modules": []map[string]any{
			{"id": 971, "name": "Regeln", "instance": 971, "modname": "label", "description": text.String()},
		}}}
	})
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":`+itoa(testmoodle.CourseAlgo)+`,"outlines":false}`)
	if got := ruleLabels(t, e, testmoodle.CourseAlgo); len(got) != 20 {
		t.Errorf("%d rules, want 20: %q", len(got), got)
	}
}

// A sync keeps up to 60 headings of a file: a long script with 45
// chapters has all of them in the graph.
func TestGraphSyncKeepsTheHeadingsOfALongFile(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	before := obj(obj(graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)["stats"])["nodes"])["heading"].(float64)
	var doc strings.Builder
	for i := range 45 {
		fmt.Fprintf(&doc, "# Kapitel %d\n\ntext\n\n", i+1)
	}
	e.f.AddFile(testmoodle.CourseDB, 7100, "skript.md", "text/markdown", []byte(doc.String()))
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if got := obj(obj(v["stats"])["nodes"])["heading"].(float64); got != before+45 {
		t.Errorf("%v headings, want %v", got, before+45)
	}
}

// A file of exactly the size cap is read for its outline; only a larger
// one fails.
func TestGraphSyncReadsAFileAtTheSizeCap(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	e.f.AddFile(testmoodle.CourseDB, 7100, "skript.md", "text/markdown", []byte("# Kapitel\n\ntext\n"))
	e.f.Lock(func() {
		secs := e.f.Contents[testmoodle.CourseDB]
		mods := secs[0]["modules"].([]map[string]any)
		mods[len(mods)-1]["contents"].([]map[string]any)[0]["filesize"] = 10 << 20 // the cap of a file read
	})
	o := obj(graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)["outlines"])
	if o["read"] != float64(3) || o["failed"] != float64(0) {
		t.Errorf("outlines %v", o)
	}
}

// An assignment without a due date and a quiz without a closing time
// get no deadline in the graph.
func TestGraphSyncSkipsUndatedDeadlines(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	e.f.Lock(func() {
		e.f.Assignments[testmoodle.CourseDB][0]["duedate"] = 0
		e.f.Contents[testmoodle.CourseAlgo][1]["modules"].([]map[string]any)[1]["uservisible"] = true
		for _, q := range e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] {
			if q["coursemodule"] == 505 {
				q["timeclose"] = 0
			}
		}
	})
	graphCall(t, e, tools.ToolGraphSync, `{"term":"all","outlines":false}`)
	for _, id := range []string{"deadline:assign:601", "deadline:quiz:505"} {
		if a := e.call(tools.ToolGraphQuery, `{"ask":"node","id":"`+id+`"}`, tools.Confirm{}); !strings.Contains(a.Err, "no node") {
			t.Errorf("%s: %s %s", id, a.Value, a.Err)
		}
	}
}

// A graph file another program left readable to others is made the
// owner's only when the graph tools open it.
func TestGraphFileIsMadePrivate(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("file modes do not hold on Windows")
	}
	e, root := graphEnv(t, testmoodle.DefaultLine())
	path := filepath.Join(root, "graph", "moodle.db")
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // the readable file under test
		t.Fatal(err)
	}
	graphCall(t, e, tools.ToolGraphQuery, `{"ask":"stats"}`)
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("graph file mode %v (%v)", st.Mode().Perm(), err)
	}
}

// A sync answers the graph's counts and keeps the user's Moodle zone, so
// a later query writes its times in that zone without a note.
func TestGraphSyncKeepsStatsAndZone(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	e.f.Lock(func() { e.f.Zone.User = "Europe/Berlin" })
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13,"outlines":false}`)
	if n := obj(obj(v["stats"])["nodes"]); n["course"] != float64(1) || n["section"] != float64(3) {
		t.Errorf("stats %v", v["stats"])
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"practice","courseId":13}`)
	if q["timezone"] != "Europe/Berlin" || q["timezoneNote"] != nil {
		t.Errorf("zone %v, note %v", q["timezone"], q["timezoneNote"])
	}
}

// A sync of a term with no course reads nothing more from Moodle and
// writes nothing into the graph, not even the zone.
func TestGraphSyncOfAnEmptyTerm(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	e.f.Lock(func() { e.f.Zone.User = "Europe/Berlin" })
	v := graphCall(t, e, tools.ToolGraphSync, `{"termFrom":"2001-01-01","termTo":"2001-06-30"}`)
	if len(list(v["courses"])) != 0 || v["errors"] != nil {
		t.Fatalf("sync: %v", v)
	}
	if n := e.f.Count(moodle.FnAssignments) + e.f.Count(moodle.FnQuizzes); n != 0 {
		t.Errorf("%d reads of assignments and quizzes without a course", n)
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"stats"}`)
	if q["timezone"] != "UTC" || q["timezoneNote"] == nil {
		t.Errorf("zone %v, note %v", q["timezone"], q["timezoneNote"])
	}
}

// A sync of every course under a policy that allows only some marks no
// other course gone: the policy hides it, the user did not leave it.
func TestGraphSyncUnderAPolicyMarksNoOtherCourseGone(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"term":"all","outlines":false}`)
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	v := graphCall(t, e, tools.ToolGraphSync, `{"term":"all","outlines":false}`)
	for _, c := range list(v["courses"]) {
		if obj(c)["gone"] == true {
			t.Errorf("a course marked gone: %v", c)
		}
	}
	e.pol.Courses = nil
	if n := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"course:13"}`); obj(n["node"])["stale"] == true {
		t.Errorf("the course out of the policy went stale: %v", n)
	}
}

// What to practice weighs exercises three times: the headings of the
// sheet and an activity that is a sheet count as practice, the slides'
// headings and a slides activity do not.
func TestGraphPracticeWeighsExercises(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"topic","label":"Relationenmodell"},{"op":"topic","label":"Anfrageoptimierung"},
		{"op":"link","from":"cm:901","to":"topic:relationenmodell","kind":"covers"},
		{"op":"link","from":"cm:902","to":"topic:anfrageoptimierung","kind":"covers"}]}`)
	p := obj(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"practice","courseId":13}`)["practice"])
	score := map[string]any{}
	for _, tp := range list(p["topics"]) {
		top := obj(obj(tp)["topic"])
		score[top["id"].(string)] = top["score"]
	}
	for id, want := range map[string]float64{"topic:verbund": 1, "topic:normalformen": 3, "topic:relationenmodell": 1, "topic:anfrageoptimierung": 3} {
		if score[id] != want {
			t.Errorf("%s: score %v, want %v (all %v)", id, score[id], want, score)
		}
	}
}

// A file whose outline was read stays unchanged on every later sync
// while Moodle and the rules do not change it: its stamp is kept.
func TestGraphSyncKeepsTheOutlineStamp(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	for i := range 2 {
		o := obj(graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)["outlines"])
		if o["unchanged"] != float64(2) || o["read"] != float64(0) {
			t.Errorf("sync %d: outlines %v", i+2, o)
		}
	}
}
