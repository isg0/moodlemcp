// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_graph_write records task types (sheet → task → type → topic),
// moodle_graph_query counts them per course, and the Obsidian export has
// a folder of task types.
func TestGraphTaskTypes(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"task_type","label":"Selektion auswerten"},
		{"op":"task","from":"file:902/blatt1.md","label":"Blatt 1, Aufgabe 1","points":4},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 2","points":6,"doc":"exam"},
		{"op":"task_type","label":"Übung"},
		{"op":"task","from":"topic:selektion","label":"Aufgabe 9"}]}`)
	res := list(w["results"])
	if len(res) != 5 || obj(res[0])["id"] != "task_type:selektion auswerten" || obj(res[1])["ok"] != true ||
		obj(res[2])["ok"] != true || obj(res[3])["ok"] != false || obj(res[4])["ok"] != false {
		t.Fatalf("write: %v", w)
	}
	t1, t2 := obj(res[1])["id"].(string), obj(res[2])["id"].(string)
	w = graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"link","from":"`+t1+`","to":"task_type:selektion auswerten","kind":"of_type"},
		{"op":"link","from":"`+t2+`","to":"task_type:selektion auswerten","kind":"of_type"},
		{"op":"link","from":"task_type:selektion auswerten","to":"topic:selektion","kind":"covers","reason":"Folien 2"},
		{"op":"link","from":"cm:902","to":"task_type:selektion auswerten","kind":"of_type"}]}`)
	if w["applied"].(float64) != 3 {
		t.Fatalf("links: %v", w)
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseId":13,"detail":"full"}`)
	types := courseTypes(q, 0)
	if len(types) != 1 {
		t.Fatalf("task types: %v", q)
	}
	ty := obj(types[0])
	if ty["label"] != "Selektion auswerten" || ty["tasks"].(float64) != 2 || obj(ty["sheet"])["points"].(float64) != 4 ||
		obj(ty["exam"])["tasks"].(float64) != 1 || obj(ty["exam"])["points"].(float64) != 6 || len(list(ty["topics"])) != 1 ||
		len(list(ty["examples"])) != 2 {
		t.Errorf("task type: %v", ty)
	}
	// One sheet and one exam with points: shares, no note.
	if q["note"] != nil {
		t.Errorf("note with points recorded: %v", q["note"])
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseIds":[`+itoa(testmoodle.CourseAlgo)+`]}`)
	if note, _ := q["note"].(string); len(courseTypes(q, 0)) != 0 || !strings.Contains(note, "No task types") {
		t.Errorf("a course without tasks: %v", q)
	}
	e.fails(tools.ToolGraphQuery, `{"ask":"task_types"}`, "courseId")
	// A policy without the course refuses it.
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	e.fails(tools.ToolGraphQuery, `{"ask":"task_types","courseId":13}`, "")
	e.pol.Courses = nil
	graphCall(t, e, tools.ToolGraphExport, `{"formats":["obsidian"]}`)
	if _, err := os.Stat(filepath.Join(root, "graph", "export", "obsidian", "task_type", "Selektion auswerten.md")); err != nil {
		t.Errorf("the task type's note: %v", err)
	}
}

// One moodle_graph_write change records a task with its type and the
// type's topics: names create the type or topic, ids must exist, and
// nothing is written when a part is refused.
func TestGraphTaskWithTypeAndTopics(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"task","from":"file:902/blatt1.md","label":"Blatt 1, Aufgabe 1","points":4,
			"type":"Selektion auswerten","topics":["topic:selektion","Relationale Algebra"]},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 2","points":6,"type":"task_type:selektion auswerten"},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 3","topics":["topic:selektion"]},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 4","type":"task_type:nope"},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 5","type":"topic:selektion"},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 6","type":"Übung"},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 7","type":"Selektion auswerten","topics":["topic:nope"]},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 8","type":"Selektion auswerten","topics":["Aufgabe"]},
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 9","type":"Selektion auswerten","topics":["cm:902"]},
		{"op":"task","from":"topic:selektion","label":"Aufgabe 10","type":"Selektion auswerten"},
		{"op":"task","from":"file:nope","label":"Aufgabe 11","type":"Selektion auswerten"}]}`)
	res := list(w["results"])
	if len(res) != 11 || w["applied"].(float64) != 2 {
		t.Fatalf("write: %v", w)
	}
	first := obj(res[0])
	if first["type"] != "task_type:selektion auswerten" || len(list(first["topics"])) != 2 || first["created"] != true {
		t.Errorf("the first task: %v", first)
	}
	for i, want := range []string{"", "", "type", "no node", "does not fit", "task type name", "no node", "topic name", "does not fit", "sheet", "no node"} {
		if i < 2 {
			continue
		}
		if r := obj(res[i]); r["ok"] != false || !strings.Contains(r["error"].(string), want) {
			t.Errorf("change %d: %v, want an error with %q", i+1, r, want)
		}
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseId":13,"detail":"full"}`)
	types := courseTypes(q, 0)
	if len(types) != 1 {
		t.Fatalf("task types: %v", q)
	}
	if ty := obj(types[0]); ty["tasks"].(float64) != 2 || obj(ty["sheet"])["docs"].(float64) != 2 || len(list(ty["topics"])) != 2 {
		t.Errorf("task type: %v", ty)
	}
}

// A task has one type: writing it again with another type moves it there
// (the answer names the type it left), and the old type counts it no
// more. op remove takes back what the agent wrote, with its links: by id
// or by a task type's or topic's name, again without harm, never a node
// a sync read from Moodle.
func TestGraphTaskRetypeAndRemove(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 1","type":"Induktionsbeweis","topics":["Vollständige Induktion"]},
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 1","type":"Induction proof"},
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 1","type":"Induction proof"}]}`)
	res := list(w["results"])
	task := obj(res[0])["id"].(string)
	if r := obj(res[1]); r["id"] != task || len(list(r["replaced"])) != 1 || list(r["replaced"])[0] != "task_type:induktionsbeweis" {
		t.Fatalf("retype: %v", r)
	}
	// The first type and the same type again replace nothing.
	for _, i := range []int{0, 2} {
		if _, has := obj(res[i])["replaced"]; has {
			t.Errorf("change %d replaced a type: %v", i+1, res[i])
		}
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseId":13}`)
	if types := courseTypes(q, 0); len(types) != 1 || obj(types[0])["id"] != "task_type:induction proof" {
		t.Fatalf("types after the retype: %v", q)
	}
	w = graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"remove","label":"Induktionsbeweis"},
		{"op":"remove","from":"`+task+`"},
		{"op":"remove","from":"`+task+`"},
		{"op":"remove","from":"file:902/blatt1.md"},
		{"op":"remove","label":"Kein solcher Typ"},
		{"op":"remove"}]}`)
	res = list(w["results"])
	for i, want := range []struct {
		ok, removed bool
	}{{true, true}, {true, true}, {true, false}, {false, false}, {true, false}, {false, false}} {
		r := obj(res[i])
		if r["ok"] != want.ok || (r["removed"] == true) != want.removed {
			t.Errorf("remove %d: %v", i, r)
		}
	}
	if obj(res[1])["links"] != float64(2) {
		t.Errorf("links of the removed task: %v", res[1])
	}
	n := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"file:902/blatt1.md"}`)
	for _, g := range list(n["links"]) {
		if obj(g)["nodeKind"] == "task" {
			t.Errorf("the sheet still links the task: %v", g)
		}
		for _, l := range list(obj(g)["links"]) {
			if strings.HasPrefix(obj(obj(l)["node"])["id"].(string), "task:") {
				t.Errorf("the sheet still links the task: %v", l)
			}
		}
	}
	if h := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"Aufgabe"}`); len(list(h["hits"])) == 0 {
		t.Errorf("search after a remove: %v", h)
	}
	// A policy without the course hides its nodes from remove too.
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	w = graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"remove","from":"file:902/blatt1.md"}]}`)
	if obj(list(w["results"])[0])["ok"] != false {
		t.Errorf("remove outside the policy: %v", w)
	}
}

// A task records its document (a mock exam is no sheet), whether it is
// graded and where its points come from; task_types answers sheet and
// exam figures apart and the gaps, from recorded points only, and a
// document or points source outside the lists is refused.
func TestGraphTaskDocumentsAndGaps(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 1","type":"Selektion auswerten","points":0,"pointsSource":"assignment"},
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 2","type":"Selektion auswerten","graded":false},
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 3","type":"Selektion auswerten","points":10},
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 4","type":"Selektion auswerten"},
		{"op":"task","from":"file:901/folien.md","label":"Probeklausur 1","type":"Verbund bilden","points":12,"doc":"mock"},
		{"op":"task","from":"file:901/folien.md","label":"Probeklausur 2","type":"Selektion auswerten","points":4,"doc":"mock"}]}`)
	if w["applied"] != float64(6) {
		t.Fatalf("write: %v", w)
	}
	e.fails(tools.ToolGraphWrite, `{"changes":[{"op":"task","from":"cm:902","label":"Aufgabe 3","doc":"quiz"}]}`, "doc")
	e.fails(tools.ToolGraphWrite, `{"changes":[{"op":"task","from":"cm:902","label":"Aufgabe 3","pointsSource":"guess"}]}`, "pointsSource")
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseId":13}`)
	by := map[string]map[string]any{}
	for _, ty := range courseTypes(q, 0) {
		by[obj(ty)["label"].(string)] = obj(ty)
	}
	sel, join := by["Selektion auswerten"], by["Verbund bilden"]
	if obj(sel["sheet"])["tasks"] != float64(4) || obj(sel["sheet"])["docs"] != float64(1) || obj(sel["sheet"])["share"] != 1.0 ||
		obj(sel["exam"])["share"] != 0.25 || sel["ungraded"] != float64(1) || sel["unknownPoints"] != float64(1) || sel["topics"] != nil {
		t.Errorf("Selektion auswerten: %v", sel)
	}
	if obj(join["sheet"])["tasks"] != float64(0) || obj(join["exam"])["share"] != 0.75 {
		t.Errorf("Verbund bilden: %v", join)
	}
	gaps := list(obj(list(obj(q["taskTypes"])["courses"])[0])["gaps"])
	if len(gaps) != 1 || obj(gaps[0])["label"] != "Verbund bilden" {
		t.Errorf("gaps: %v", q["taskTypes"])
	}
}

// courseTypes are the task types of the i-th course of a task_types
// answer.
func courseTypes(q map[string]any, i int) []any {
	return list(obj(list(obj(q["taskTypes"])["courses"])[i])["types"])
}

// task_types answers each course apart and, for several, the shares of
// the courses with sheets and exams averaged; concise (the default) leaves out the topics and examples,
// which full adds with each example's points source. The same task
// written on its file and on a heading of it is one task that moves. A
// derived node's refusal says it was derived, and a course without
// recorded points gets a note that shares need points.
func TestGraphTaskTypesPerCourseAndDetail(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	seedGraphEdges(e.f)
	algo := itoa(testmoodle.CourseAlgo)
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":`+algo+`}`)
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 1","type":"Selektion auswerten","topics":["topic:selektion"],
			"points":10,"pointsSource":"assignment"},
		{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 2","type":"Verbund bilden","points":10},
		{"op":"task","from":"file:901/folien.md","label":"Altklausur 1","type":"Verbund bilden","points":30,"doc":"exam"},
		{"op":"task","from":"file:931/notes.md","label":"Sheet 1, Problem 1","type":"Selektion auswerten","points":100},
		{"op":"task","from":"heading:file:931/notes.md#1","label":"sheet 1, problem 1","type":"Verbund bilden","points":100}]}`)
	res := list(w["results"])
	if w["applied"] != float64(5) || obj(res[4])["id"] != obj(res[3])["id"] || obj(res[4])["moved"] != true ||
		obj(res[4])["created"] != nil || len(list(obj(res[4])["replaced"])) != 1 {
		t.Fatalf("write: %v", w)
	}
	concise := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseIds":[13,`+algo+`]}`)
	courses := list(obj(concise["taskTypes"])["courses"])
	if len(courses) != 2 || obj(courses[0])["courseId"] != float64(13) || obj(courses[0])["sheets"] != float64(1) ||
		obj(courses[0])["exams"] != float64(1) || len(list(obj(courses[0])["gaps"])) != 1 || obj(courses[1])["exams"] != float64(0) {
		t.Fatalf("courses: %v", concise)
	}
	for i := range courses {
		for _, ty := range courseTypes(concise, i) {
			if obj(ty)["topics"] != nil || obj(ty)["examples"] != nil {
				t.Errorf("concise lists topics or examples: %v", ty)
			}
		}
	}
	// Only course 13 has sheets and exams with points, so the combined
	// shares are its own (Selektion 0.5 of the sheet); the other course's
	// only task, a Verbund task now, counts in tasks but not in the
	// shares, and gaps stay per course.
	combined := obj(obj(concise["taskTypes"])["combined"])
	if over := list(combined["averagedOver"]); len(over) != 1 || over[0] != float64(13) || combined["gaps"] != nil {
		t.Errorf("combined: %v", combined)
	}
	comb := map[string]map[string]any{}
	for _, ty := range list(combined["types"]) {
		comb[obj(ty)["label"].(string)] = obj(ty)
	}
	if sel := comb["Selektion auswerten"]; sel["sheetShare"] != 0.5 || len(list(sel["courses"])) != 1 {
		t.Errorf("combined Selektion: %v", sel)
	}
	if join := comb["Verbund bilden"]; join["sheetShare"] != 0.5 || join["examShare"] != 1.0 || join["tasks"] != float64(3) {
		t.Errorf("combined Verbund: %v", join)
	}
	full := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseIds":[13,`+algo+`],"detail":"full"}`)
	var sources []string
	for _, ty := range courseTypes(full, 0) {
		for _, ex := range list(obj(ty)["examples"]) {
			if s, ok := obj(ex)["pointsSource"].(string); ok {
				sources = append(sources, s)
			}
		}
	}
	if len(sources) != 1 || sources[0] != "assignment" {
		t.Errorf("full: points sources %v", sources)
	}
	if a, b := len(mustJSON(t, concise)), len(mustJSON(t, full)); a >= b {
		t.Errorf("concise answer %d bytes, full %d", a, b)
	}
	// The sheet's links by kind: its two tasks are one group, capped by
	// limit with the rest counted in more.
	sheet := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"file:902/blatt1.md","limit":1}`)
	tasks := 0
	for _, g := range list(sheet["links"]) {
		if g := obj(g); g["nodeKind"] == "task" {
			tasks++
			if g["dir"] != "out" || g["kind"] != "contains" || g["total"] != float64(2) || g["more"] != float64(1) || len(list(g["links"])) != 1 {
				t.Errorf("the sheet's tasks: %v", g)
			}
		} else if len(list(g["links"])) > 1 {
			t.Errorf("a group over the limit: %v", g)
		}
	}
	if tasks != 1 {
		t.Errorf("the sheet's links: %v", sheet["links"])
	}
	n := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+obj(res[0])["id"].(string)+`"}`)
	if obj(n["node"])["pointsSource"] != "assignment" || obj(n["node"])["points"] != float64(10) {
		t.Errorf("node: %v", n["node"])
	}
	w = graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"remove","from":"topic:selektion"},{"op":"remove","from":"file:902/blatt1.md"}]}`)
	if r := list(w["results"]); !strings.Contains(obj(r[0])["error"].(string), "derived") ||
		!strings.Contains(obj(r[1])["error"].(string), "read from Moodle") {
		t.Errorf("refusals: %v", w)
	}
	// Tasks without points: no shares, and a note says why.
	e2, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e2, tools.ToolGraphSync, `{"courseId":13}`)
	graphCall(t, e2, tools.ToolGraphWrite, `{"changes":[{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 1","type":"Verbund bilden"}]}`)
	q := graphCall(t, e2, tools.ToolGraphQuery, `{"ask":"task_types","courseId":13}`)
	if note, _ := q["note"].(string); !strings.Contains(note, "points only") || obj(courseTypes(q, 0)[0])["unknownPoints"] != float64(1) {
		t.Errorf("without points: %v", q)
	}
}
