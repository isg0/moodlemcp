// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// shareTask is one task of the shares fixture.
type shareTask struct {
	doc, label, typ string
	info            graph.TaskInfo
}

// seedShares writes three courses on different point scales: course 1
// (German, 10 points a task, sheets and an exam), course 2 (English, 100
// points a sheet, sheets only, an in-class task with points that earns no
// grade) and course 3 (an old exam of 20 points and an in-class sheet
// without points, no graded sheets).
func seedShares(t *testing.T, s *graph.Store) {
	t.Helper()
	ctx := t.Context()
	docs := map[string]int64{"file:1/blatt1.pdf": 1, "file:1/blatt2.pdf": 1, "file:1/klausur.pdf": 1, "file:2/sheet1.pdf": 2,
		"file:2/sheet2.pdf": 2, "file:3/altklausur.pdf": 3, "file:3/tutorium.pdf": 3}
	if _, err := s.Write(ctx, 1000, func(y *graph.Sync) {
		for _, c := range []int64{1, 2, 3} {
			y.Node(graph.Node{ID: "course:" + strconv.FormatInt(c, 10), Kind: graph.KindCourse, Label: "Course", CourseID: c})
		}
		for id, c := range docs {
			y.Node(graph.Node{ID: id, Kind: graph.KindFile, Label: id[7:], CourseID: c})
			y.Edge("course:"+strconv.FormatInt(c, 10), id, graph.EdgeContains)
		}
	}); err != nil {
		t.Fatal(err)
	}
	no := false
	doc := graph.PointsDocument
	for _, tc := range []shareTask{
		{"file:1/blatt1.pdf", "Blatt 1, Aufgabe 1", "Induktionsbeweis", graph.TaskInfo{Points: 10, PointsSource: doc}},
		{"file:1/blatt1.pdf", "Blatt 1, Aufgabe 2", "Schubfachprinzip", graph.TaskInfo{Points: 10, PointsSource: doc}},
		{"file:1/blatt2.pdf", "Blatt 2, Aufgabe 1", "Induktionsbeweis", graph.TaskInfo{Points: 10, PointsSource: doc}},
		{"file:1/blatt2.pdf", "Blatt 2, Aufgabe 2", "Schubfachprinzip", graph.TaskInfo{Points: 20, PointsSource: graph.PointsAssignment}},
		{"file:1/klausur.pdf", "Klausur, Aufgabe 1", "Induktionsbeweis", graph.TaskInfo{Points: 20, Doc: graph.DocExam}},
		{"file:1/klausur.pdf", "Klausur, Aufgabe 2", "Rekursion auflösen", graph.TaskInfo{Points: 40, Doc: graph.DocExam}},
		{"file:2/sheet1.pdf", "Sheet 1, Problem 1", "Induktionsbeweis", graph.TaskInfo{Points: 40}},
		{"file:2/sheet1.pdf", "Sheet 1, Problem 2", "Solving recurrences", graph.TaskInfo{Points: 60}},
		{"file:2/sheet2.pdf", "Sheet 2, Problem 1", "Solving recurrences", graph.TaskInfo{Points: 100}},
		{"file:2/sheet2.pdf", "Sheet 2, Warm-up", "Solving recurrences", graph.TaskInfo{Points: 50, Graded: &no}},
		{"file:3/altklausur.pdf", "Altklausur, Aufgabe 1", "Rekursion auflösen", graph.TaskInfo{Points: 4, Doc: graph.DocExam}},
		{"file:3/altklausur.pdf", "Altklausur, Aufgabe 2", "Solving recurrences", graph.TaskInfo{Points: 16, Doc: graph.DocExam}},
		{"file:3/tutorium.pdf", "Tutorium, Aufgabe 1", "Erwartungswert berechnen", graph.TaskInfo{Doc: graph.DocPractice, Graded: &no}},
	} {
		w, err := s.AddTask(ctx, tc.doc, tc.label, tc.info, 1001)
		if err != nil {
			t.Fatal(err)
		}
		ty, _, err := s.AddTaskType(ctx, tc.typ, 1001)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetType(ctx, w.ID, ty, "", 1001); err != nil {
			t.Fatal(err)
		}
	}
}

// typeIn is the task type of a label in a course's answer.
func typeIn(ct graph.CourseTypes, label string) graph.TaskType {
	for _, tt := range ct.Types {
		if tt.Label == label {
			return tt
		}
	}
	return graph.TaskType{}
}

// Shares and gaps are each course's own: adding courses of other point
// scales to the question changes neither. Several courses combine by
// averaging the shares of the courses with both sheets and exams with
// points, never by pooling points, and gaps stay per course. A course
// without graded sheets has no gaps of its own.
func TestTaskTypesPerCourse(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedShares(t, s)
	alone, err := s.TaskTypes(ctx, []int64{1}, 10, false)
	if err != nil || len(alone.Courses) != 1 || alone.Combined != nil {
		t.Fatalf("course 1 = %+v %v", alone, err)
	}
	c1 := alone.Courses[0]
	if c1.Sheets != 2 || c1.Exams != 1 || c1.NoPoints != 0 {
		t.Errorf("course 1 documents: %+v", c1)
	}
	// blatt1: 10 of 20, blatt2: 10 of 30; klausur: 20 and 40 of 60.
	for _, tc := range []struct {
		label       string
		sheet, exam float64
		tasks, docs int
		sheetPoints float64
		examFigures graph.Figures
	}{
		{"Induktionsbeweis", 0.42, 0.33, 3, 2, 20, graph.Figures{Tasks: 1, Docs: 1, Points: 20, Share: 0.33}},
		{"Schubfachprinzip", 0.58, 0, 2, 2, 30, graph.Figures{}},
		{"Rekursion auflösen", 0, 0.67, 1, 0, 0, graph.Figures{Tasks: 1, Docs: 1, Points: 40, Share: 0.67}},
	} {
		got := typeIn(c1, tc.label)
		if got.Sheet.Share != tc.sheet || got.Exam != tc.examFigures || got.Tasks != tc.tasks || got.Sheet.Docs != tc.docs ||
			got.Sheet.Points != tc.sheetPoints {
			t.Errorf("course 1 %s: %+v", tc.label, got)
		}
	}
	if len(c1.Gaps) != 1 || c1.Gaps[0].Label != "Rekursion auflösen" || c1.Gaps[0].ExamShare != 0.67 {
		t.Errorf("course 1 gaps: %+v", c1.Gaps)
	}
	three, err := s.TaskTypes(ctx, []int64{1, 2, 3, 2}, 10, false)
	if err != nil || len(three.Courses) != 3 {
		t.Fatalf("three courses = %+v %v", three, err)
	}
	if !reflect.DeepEqual(three.Courses[0], c1) {
		t.Errorf("course 1 changed with other courses asked:\n%+v\nwant\n%+v", three.Courses[0], c1)
	}
	c2, c3 := three.Courses[1], three.Courses[2]
	if c2.CourseID != 2 || c2.Sheets != 2 || c2.Exams != 0 || len(c2.Gaps) != 0 {
		t.Errorf("course 2: %+v", c2)
	}
	// The warm-up earns no grade: its 50 points count neither in sheet 2's
	// points nor in the share.
	if got := typeIn(c2, "Solving recurrences"); got.Sheet != (graph.Figures{Tasks: 3, Docs: 2, Points: 160, Share: 0.8}) || got.Ungraded != 1 ||
		got.UnknownPoints != 0 {
		t.Errorf("course 2 Solving recurrences: %+v", got)
	}
	if c3.Sheets != 0 || c3.Exams != 1 || c3.NoPoints != 1 || len(c3.Gaps) != 0 {
		t.Errorf("course 3 (exams only: no gaps of its own): %+v", c3)
	}
	// No points, no grade: no share, and no task count stands in.
	if got := typeIn(c3, "Erwartungswert berechnen"); got.Sheet != (graph.Figures{Tasks: 1, Docs: 1}) || got.Ungraded != 1 ||
		got.UnknownPoints != 0 {
		t.Errorf("course 3 ungraded in-class task: %+v", got)
	}
	// Combined: only course 1 has both sheets and exams with points, so
	// the shares are its own; course 2's sheets and course 3's exam make
	// up no gaps. Tasks and courses still count every course asked. A type
	// of no averaged course has no shares at all (not a made-up 0); a
	// type the averaged course lacks has a real 0 there.
	cb := three.Combined
	if cb == nil || !slices.Equal(cb.AveragedOver, []int64{1}) || cb.Note != "" {
		t.Fatalf("combined: %+v", cb)
	}
	byLabel := map[string]graph.CombinedType{}
	for _, ty := range cb.Types {
		byLabel[ty.Label] = ty
	}
	for _, tc := range []struct {
		label       string
		shares      bool
		sheet, exam float64
		tasks       int
		courses     []int64
	}{
		{"Induktionsbeweis", true, 0.42, 0.33, 4, []int64{1, 2}},
		{"Schubfachprinzip", true, 0.58, 0, 2, []int64{1}},
		{"Rekursion auflösen", true, 0, 0.67, 2, []int64{1, 3}},
		{"Solving recurrences", false, 0, 0, 4, []int64{2, 3}},
		{"Erwartungswert berechnen", false, 0, 0, 1, []int64{3}},
	} {
		got := byLabel[tc.label]
		if got.Tasks != tc.tasks || !slices.Equal(got.Courses, tc.courses) {
			t.Errorf("combined %s: %+v", tc.label, got)
		}
		if !tc.shares {
			if got.SheetShare != nil || got.ExamShare != nil {
				t.Errorf("combined %s of no averaged course has shares: %+v", tc.label, got)
			}
			continue
		}
		if got.SheetShare == nil || got.ExamShare == nil || *got.SheetShare != tc.sheet || *got.ExamShare != tc.exam {
			t.Errorf("combined %s: %+v", tc.label, got)
		}
	}
	// A sheet-only and an exam-only course: no course has both, so no
	// combined shares, and a note says why.
	apart, err := s.TaskTypes(ctx, []int64{2, 3}, 10, false)
	if err != nil || apart.Combined == nil || apart.Combined.Note == "" || len(apart.Combined.AveragedOver) != 0 ||
		len(apart.Combined.Types) != 4 {
		t.Fatalf("courses 2 and 3: %+v %v", apart.Combined, err)
	}
	for _, ty := range apart.Combined.Types {
		if ty.SheetShare != nil || ty.ExamShare != nil {
			t.Errorf("courses 2 and 3 share %+v", ty)
		}
	}
	if lim, _ := s.TaskTypes(ctx, []int64{1, 2, 3}, 2, false); len(lim.Combined.Types) != 2 || lim.Combined.Types[0].Label != "Induktionsbeweis" {
		t.Errorf("combined with limit 2: %+v", lim.Combined.Types)
	}
	// Exams without any graded sheet in the courses asked: no gaps.
	if only, _ := s.TaskTypes(ctx, []int64{3}, 10, false); len(only.Courses[0].Gaps) != 0 {
		t.Errorf("course 3 alone: %+v", only)
	}
	if two, _ := s.TaskTypes(ctx, []int64{3, 3}, 10, false); two.Combined != nil || len(two.Courses) != 1 {
		t.Errorf("one course asked twice: %+v", two)
	}
}

// At full detail a task type lists its topics and examples, each example
// with its points and where they were read.
func TestTaskTypesFullShowsPointsSource(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedShares(t, s)
	full, err := s.TaskTypes(ctx, []int64{1}, 10, true)
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	for _, ex := range typeIn(full.Courses[0], "Schubfachprinzip").Examples {
		sources[ex.Label] = ex.PointsSource
	}
	if sources["Blatt 1, Aufgabe 2"] != graph.PointsDocument || sources["Blatt 2, Aufgabe 2"] != graph.PointsAssignment {
		t.Errorf("examples' points sources: %v", sources)
	}
	if ex := typeIn(full.Courses[0], "Rekursion auflösen").Examples; len(ex) != 1 || ex[0].PointsSource != "" || ex[0].Points != 40 {
		t.Errorf("an example without a source: %+v", ex)
	}
}
