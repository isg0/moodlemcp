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
		{"op":"task","from":"cm:902","label":"Blatt 1, Aufgabe 2","points":6,"exam":true},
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
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseId":13}`)
	types := list(q["taskTypes"])
	if len(types) != 1 {
		t.Fatalf("task types: %v", q)
	}
	ty := obj(types[0])
	if obj(ty["type"])["label"] != "Selektion auswerten" || ty["tasks"].(float64) != 2 || ty["points"].(float64) != 10 ||
		ty["examTasks"].(float64) != 1 || len(list(ty["topics"])) != 1 || len(list(ty["examples"])) != 2 {
		t.Errorf("task type: %v", ty)
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseIds":[`+itoa(testmoodle.CourseAlgo)+`]}`)
	if len(list(q["taskTypes"])) != 0 || q["note"] == nil {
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
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"task_types","courseId":13}`)
	types := list(q["taskTypes"])
	if len(types) != 1 {
		t.Fatalf("task types: %v", q)
	}
	if ty := obj(types[0]); ty["tasks"].(float64) != 2 || ty["sheets"].(float64) != 2 || len(list(ty["topics"])) != 2 {
		t.Errorf("task type: %v", ty)
	}
}
