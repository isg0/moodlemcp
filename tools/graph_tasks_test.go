// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"os"
	"path/filepath"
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
