// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// writeDocs syncs a course node per course and the files of docs (file
// id to course), for tasks to be anchored on.
func writeDocs(t *testing.T, s *graph.Store, docs map[string]int64) {
	t.Helper()
	if _, err := s.Write(t.Context(), 1000, func(y *graph.Sync) {
		for id, c := range docs {
			course := "course:" + strconv.FormatInt(c, 10)
			y.Node(graph.Node{ID: course, Kind: graph.KindCourse, Label: "Course " + strconv.FormatInt(c, 10), CourseID: c})
			y.Node(graph.Node{ID: id, Kind: graph.KindFile, Label: id[strings.LastIndex(id, "/")+1:], CourseID: c})
			y.Edge(course, id, graph.EdgeContains)
		}
	}); err != nil {
		t.Fatal(err)
	}
}

// addTyped adds a task on doc and, unless typ is "", gives it that task
// type; it returns the task's id.
func addTyped(t *testing.T, s *graph.Store, doc, label, typ string, info graph.TaskInfo) string {
	t.Helper()
	ctx := t.Context()
	w, err := s.AddTask(ctx, doc, label, info, 1001)
	if err != nil {
		t.Fatal(err)
	}
	if typ != "" {
		ty, _, err := s.AddTaskType(ctx, typ, 1001)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetType(ctx, w.ID, ty, "", 1001); err != nil {
			t.Fatal(err)
		}
	}
	return w.ID
}

// labels are the labels of a course's types in answer order.
func labels(ct graph.CourseTypes) []string {
	var out []string
	for _, tt := range ct.Types {
		out = append(out, tt.Label)
	}
	return out
}

// TestTaskTypesEqualCountsRankByPoints pins the second sort key of a
// course's types: with as many tasks each, the type worth more points
// comes first, since it is what an exam rewards most. The tasks are
// written so that the stored order (by task id) is 8, 12, 4 points:
// neither the stored order nor its reverse is the answer.
func TestTaskTypesEqualCountsRankByPoints(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	const exam = "file:1/exam.pdf"
	writeDocs(t, s, map[string]int64{exam: 1})
	types := []string{"Induktionsbeweis", "Schubfachprinzip", "Rekursion auflösen"}
	ids := make([]string, len(types))
	for i, typ := range types {
		ids[i] = addTyped(t, s, exam, "Exam, task "+strconv.Itoa(i+1), typ, graph.TaskInfo{Doc: graph.DocExam})
	}
	order := slices.Clone(ids)
	slices.Sort(order)
	// Written again, a task keeps its id and takes the new points.
	typeOf := map[float64]string{}
	for rank, points := range []float64{8, 12, 4} {
		i := slices.Index(ids, order[rank])
		if _, err := s.AddTask(ctx, exam, "Exam, task "+strconv.Itoa(i+1), graph.TaskInfo{Points: points, Doc: graph.DocExam}, 1002); err != nil {
			t.Fatal(err)
		}
		typeOf[points] = types[i]
	}
	want := []string{typeOf[12], typeOf[8], typeOf[4]}
	tt, err := s.TaskTypes(ctx, []int64{1}, 10, false)
	if err != nil || len(tt.Courses) != 1 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	if got := labels(tt.Courses[0]); !slices.Equal(got, want) {
		t.Errorf("types %q, want %q (12, 8, 4 points)", got, want)
	}
}

// TestTaskTypesCombineByMeanShare pins the combined answer over two
// courses: a type's shares are the mean of the courses' shares (with one
// course a wrong operator still gives the right number), and among types
// with as many tasks the one the documents weigh more in total (sheet
// share plus exam share) comes first, even when its name sorts later.
func TestTaskTypesCombineByMeanShare(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	writeDocs(t, s, map[string]int64{"file:1/sheet.pdf": 1, "file:1/exam.pdf": 1, "file:2/sheet.pdf": 2, "file:2/exam.pdf": 2})
	// Every document has 10 points. Course 1: on the sheet Schubfachprinzip
	// 1, Induktionsbeweis 3; course 2 the other way round. On both exams
	// Schubfachprinzip 5, Induktionsbeweis 1. Untyped tasks fill up.
	for _, c := range []struct {
		course       string
		heavy, light float64
	}{{"1", 1, 3}, {"2", 3, 1}} {
		sheet, exam := "file:"+c.course+"/sheet.pdf", "file:"+c.course+"/exam.pdf"
		addTyped(t, s, sheet, "Sheet, task 1", "Schubfachprinzip", graph.TaskInfo{Points: c.heavy})
		addTyped(t, s, sheet, "Sheet, task 2", "Induktionsbeweis", graph.TaskInfo{Points: c.light})
		addTyped(t, s, sheet, "Sheet, task 3", "", graph.TaskInfo{Points: 6})
		addTyped(t, s, exam, "Exam, task 1", "Schubfachprinzip", graph.TaskInfo{Points: 5, Doc: graph.DocExam})
		addTyped(t, s, exam, "Exam, task 2", "Induktionsbeweis", graph.TaskInfo{Points: 1, Doc: graph.DocExam})
		addTyped(t, s, exam, "Exam, task 3", "", graph.TaskInfo{Points: 4, Doc: graph.DocExam})
	}
	tt, err := s.TaskTypes(ctx, []int64{1, 2}, 10, false)
	if err != nil || tt.Combined == nil {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	if !slices.Equal(tt.Combined.AveragedOver, []int64{1, 2}) || len(tt.Combined.Types) != 2 {
		t.Fatalf("combined %+v", tt.Combined)
	}
	var got []string
	for _, ct := range tt.Combined.Types {
		if ct.SheetShare == nil || ct.ExamShare == nil {
			t.Fatalf("%s has no shares", ct.Label)
		}
		got = append(got, ct.Label+" "+strconv.Itoa(ct.Tasks)+" "+strconv.FormatFloat(*ct.SheetShare, 'f', -1, 64)+
			"/"+strconv.FormatFloat(*ct.ExamShare, 'f', -1, 64))
	}
	if want := "Schubfachprinzip 4 0.2/0.5, Induktionsbeweis 4 0.2/0.1"; strings.Join(got, ", ") != want {
		t.Errorf("combined %q, want %q", strings.Join(got, ", "), want)
	}
}

// TestTaskTypesZeroPointSheet pins a sheet whose only task is a known 0
// points: the sheet has no points to share, so the type's share is 0. A
// share of 0/0 would be NaN, which encoding/json refuses: the whole
// task_types answer would fail.
func TestTaskTypesZeroPointSheet(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	writeDocs(t, s, map[string]int64{"file:1/sheet.pdf": 1})
	addTyped(t, s, "file:1/sheet.pdf", "Sheet, task 1", "Induktionsbeweis", graph.TaskInfo{PointsSource: graph.PointsDocument})
	tt, err := s.TaskTypes(t.Context(), []int64{1}, 10, false)
	if err != nil || len(tt.Courses) != 1 || len(tt.Courses[0].Types) != 1 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	if ct := tt.Courses[0]; ct.NoPoints != 1 || ct.Sheets != 0 {
		t.Errorf("documents: %+v", ct)
	}
	if share := tt.Courses[0].Types[0].Sheet.Share; share != 0 || math.IsNaN(share) {
		t.Errorf("sheet share %v, want 0", share)
	}
	if _, err := json.Marshal(tt); err != nil {
		t.Errorf("the answer does not encode: %v", err)
	}
}

// TestTaskTypeGapBoundaries pins when a type is a gap: the exams weigh it
// at least twice as much as the sheets, so a sheet share of exactly
// half the exam share is one (0.25 and 0.5). A type with no share
// anywhere (its points unknown) is no gap: nothing says the exams weigh
// it at all.
func TestTaskTypeGapBoundaries(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	sheet, exam := "file:1/sheet.pdf", "file:1/exam.pdf"
	writeDocs(t, s, map[string]int64{sheet: 1, exam: 1})
	addTyped(t, s, sheet, "Sheet, task 1", "Induktionsbeweis", graph.TaskInfo{Points: 1})
	addTyped(t, s, sheet, "Sheet, task 2", "", graph.TaskInfo{Points: 3})
	addTyped(t, s, sheet, "Sheet, task 3", "Schubfachprinzip", graph.TaskInfo{})
	addTyped(t, s, exam, "Exam, task 1", "Induktionsbeweis", graph.TaskInfo{Points: 2, Doc: graph.DocExam})
	addTyped(t, s, exam, "Exam, task 2", "", graph.TaskInfo{Points: 2, Doc: graph.DocExam})
	tt, err := s.TaskTypes(t.Context(), []int64{1}, 10, false)
	if err != nil || len(tt.Courses) != 1 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	if ty := typeIn(tt.Courses[0], "Schubfachprinzip"); ty.UnknownPoints != 1 {
		t.Fatalf("the type of unknown points: %+v", ty)
	}
	want := []graph.Gap{{Type: "task_type:induktionsbeweis", Label: "Induktionsbeweis", ExamShare: 0.5, SheetShare: 0.25}}
	if got := tt.Courses[0].Gaps; !slices.Equal(got, want) {
		t.Errorf("gaps %+v, want %+v", got, want)
	}
}

// TestTaskTypesLegacyExamFlag pins tasks written before the doc property:
// {"exam": true} without a doc is on an exam, so its document counts
// among the exams, not the sheets, and its type gets exam figures.
func TestTaskTypesLegacyExamFlag(t *testing.T) {
	t.Parallel()
	s, path := open(t)
	ctx := t.Context()
	writeDocs(t, s, map[string]int64{"file:1/old-exam.pdf": 1})
	ty, _, err := s.AddTaskType(ctx, "Induktionsbeweis", 1001)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	rawTask(t, db, "task:legacy", "file:1/old-exam.pdf", "Exam, task 1", 1, 1002, `{"exam":true,"points":4}`, ty, "")
	_ = db.Close()
	s, err = graph.Open(ctx, path, fold)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	tt, err := s.TaskTypes(ctx, []int64{1}, 10, false)
	if err != nil || len(tt.Courses) != 1 || len(tt.Courses[0].Types) != 1 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	ct := tt.Courses[0]
	if ct.Exams != 1 || ct.Sheets != 0 || ct.Types[0].Exam.Tasks != 1 || ct.Types[0].Exam.Points != 4 {
		t.Errorf("a legacy exam task: %+v", ct)
	}
}
