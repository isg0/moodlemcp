// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Tasks that are assignments of their own ("Blatt 3, Aufgabe 1") count as
// one sheet with the tasks' points; a partly graded one keeps its open
// tasks open.
func TestAdmissionGroupsTasksIntoSheets(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for _, a := range []struct {
			id    int64
			name  string
			grade any
		}{{91, "Blatt 3, Aufgabe 1", 6.0}, {92, "Blatt 3, Aufgabe 2", nil}} {
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{
				"id": a.id, "cmid": 600 + a.id, "course": testmoodle.CourseAlgo, "name": a.name,
				"duedate": testmoodle.DueLater, "grade": 10})
			item := map[string]any{"id": 200 + a.id, "itemname": a.name, "itemtype": "mod", "itemmodule": "assign",
				"iteminstance": a.id, "grademin": 0, "grademax": 10}
			if a.grade != nil {
				item["graderaw"] = a.grade
			}
			e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo], item)
		}
	})
	v := e.use(tools.ToolAdmission, `{"courseId":12,"detail":"full","rule":{"perSheet":{"value":50,"unit":"percent"}}}`, 3)
	c := items(v, "courses")[0]
	var sheet map[string]any
	for _, s := range items(c, "sheets") {
		if s["title"] == "Sheet 3" {
			sheet = s
		}
		if s["title"] == "Blatt 3, Aufgabe 1" {
			t.Errorf("a task counted as a sheet: %v", s)
		}
	}
	if sheet == nil || sheet["partial"] != true || sheet["achieved"] != float64(6) || sheet["max"] != float64(20) ||
		sheet["result"] != "open" || len(list(sheet["tasks"])) != 2 {
		t.Errorf("sheet 3: %v", sheet)
	}
}

// A sheet whose tasks are all graded counts their sum, its due date is
// its earliest task's, and a lone task stays a sheet of its own.
func TestAdmissionGradedTasksAndLoneTask(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for _, a := range []struct {
			id    int64
			name  string
			due   int64
			grade float64
		}{{93, "Blatt 4, Aufgabe 1", testmoodle.DueLater, 4}, {94, "Blatt 4, Aufgabe 2", testmoodle.DueLater - 3600, 5}, {95, "Blatt 5, Aufgabe 1", testmoodle.DueLater, 7}} {
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{
				"id": a.id, "cmid": 600 + a.id, "course": testmoodle.CourseAlgo, "name": a.name,
				"duedate": a.due, "grade": 10})
			e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo], map[string]any{
				"id": 200 + a.id, "itemname": a.name, "itemtype": "mod", "itemmodule": "assign",
				"iteminstance": a.id, "grademin": 0, "grademax": 10, "graderaw": a.grade})
		}
	})
	v := e.use(tools.ToolAdmission, `{"courseId":12,"detail":"full","rule":{"perSheet":{"value":50,"unit":"percent"}}}`, 3)
	byTitle := map[string]map[string]any{}
	for _, s := range items(items(v, "courses")[0], "sheets") {
		byTitle[s["title"].(string)] = s
	}
	if s := byTitle["Sheet 4"]; s == nil || s["partial"] == true || s["achieved"] != float64(9) || s["max"] != float64(20) ||
		s["result"] != "fail" {
		t.Errorf("sheet 4: %v", s)
	}
	if s := byTitle["Blatt 5, Aufgabe 1"]; s == nil || s["achieved"] != float64(7) {
		t.Errorf("lone task: %v (sheets %v)", s, byTitle)
	}
}
