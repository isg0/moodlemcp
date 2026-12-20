// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// seedTasks is seed with an old exam in course 2 (an activity with a
// file), for tasks of two semesters.
func seedTasks(t *testing.T, s *graph.Store, now int64) {
	t.Helper()
	seed(t, s, now, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "cm:200", Kind: graph.KindActivity, Label: "Altklausur 2025", CourseID: 2})
		y.Edge("section:20", "cm:200", graph.EdgeContains)
	})
}

// Task types are nodes of their own: sheet → task (contains) → type
// (of_type) → topic (covers). The agent writes them; a sync keeps them;
// the names go through the topics' noise filter.
func TestTaskTypes(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedTasks(t, s, 1000)
	for _, name := range []string{"Woche 3", "Aufgabe 2", "Beweis", "Was ist zu zeigen?", ""} {
		if _, _, err := s.AddTaskType(ctx, name, 1); !errors.Is(err, graph.ErrTaskType) {
			t.Errorf("AddTaskType(%q) = %v, want ErrTaskType", name, err)
		}
	}
	ty, created, err := s.AddTaskType(ctx, "Eigenwerte berechnen", 1)
	if err != nil || !created || ty != "task_type:eigenwerte berechnen" {
		t.Fatalf("AddTaskType = %q %v %v", ty, created, err)
	}
	if again, created, _ := s.AddTaskType(ctx, "Eigenwerte  Berechnen", 2); again != ty || created {
		t.Errorf("the same type twice: %q %v", again, created)
	}
	w, err := s.AddTask(ctx, "file:100/blatt2.pdf", "Blatt 2, Aufgabe 1", graph.TaskInfo{Points: 4}, 1)
	t1 := w.ID
	if err != nil || !w.Created || !strings.HasPrefix(t1, "task:") {
		t.Fatalf("AddTask = %+v %v", w, err)
	}
	if again, _ := s.AddTask(ctx, "file:100/blatt2.pdf", "blatt 2,  aufgabe 1", graph.TaskInfo{Points: 5}, 2); again.ID != t1 || again.Created {
		t.Errorf("the same task twice: %+v", again)
	}
	w, err = s.AddTask(ctx, "cm:200", "Altklausur 2025, Aufgabe 3", graph.TaskInfo{Points: 10, Doc: graph.DocExam}, 1)
	if err != nil {
		t.Fatal(err)
	}
	t2 := w.ID
	for _, tc := range []struct {
		sheet, label string
		want         error
	}{
		{"nope", "Aufgabe 1", graph.ErrNoNode},
		{"topic:eigenwerte", "Aufgabe 1", graph.ErrSheet},
		{"course:1", "Aufgabe 1", graph.ErrSheet},
		{"cm:100", "  ", graph.ErrTask},
	} {
		if _, err := s.AddTask(ctx, tc.sheet, tc.label, graph.TaskInfo{}, 1); !errors.Is(err, tc.want) {
			t.Errorf("AddTask(%s, %q) = %v, want %v", tc.sheet, tc.label, err, tc.want)
		}
	}
	for _, tc := range []struct {
		src, dst, kind string
		want           error
	}{
		{t1, ty, graph.EdgeOfType, nil},
		{t2, ty, graph.EdgeOfType, nil},
		{ty, "topic:eigenwerte", graph.EdgeCovers, nil},
		{"section:10", ty, graph.EdgeOfType, graph.ErrKind},
		{t1, "topic:eigenwerte", graph.EdgeOfType, graph.ErrKind},
		{ty, t1, graph.EdgeOfType, graph.ErrKind},
		{ty, "topic:eigenwerte", graph.EdgePrereq, graph.ErrKind},
	} {
		if _, err := s.Link(ctx, tc.src, tc.dst, tc.kind, 1, "", 1); !errors.Is(err, tc.want) {
			t.Errorf("Link(%s %s %s) = %v, want %v", tc.src, tc.kind, tc.dst, err, tc.want)
		}
	}
	tt, err := s.TaskTypes(ctx, []int64{1, 2}, 10, true)
	if err != nil || len(tt.Courses) != 2 || tt.Combined == nil {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	sheet, exam := tt.Courses[0].Types, tt.Courses[1].Types
	if len(sheet) != 1 || sheet[0].ID != ty || sheet[0].Label != "Eigenwerte berechnen" || sheet[0].Tasks != 1 ||
		sheet[0].Sheet != (graph.Figures{Tasks: 1, Docs: 1, Points: 5, Share: 1}) || sheet[0].Exam != (graph.Figures{}) ||
		len(sheet[0].Topics) != 1 || sheet[0].Topics[0].ID != "topic:eigenwerte" || len(sheet[0].Examples) != 1 {
		t.Errorf("course 1: %+v", tt.Courses[0])
	}
	if len(exam) != 1 || exam[0].Exam != (graph.Figures{Tasks: 1, Docs: 1, Points: 10, Share: 1}) || len(exam[0].Examples) != 1 {
		t.Errorf("course 2: %+v", tt.Courses[1])
	}
	for _, ex := range append(sheet[0].Examples, exam[0].Examples...) {
		if ex.In == "" || ex.Points == 0 {
			t.Errorf("an example lacks its sheet or points: %+v", ex)
		}
	}
	// Sheets in one course, exams in the other: no course has both.
	if c := tt.Combined.Types; len(c) != 1 || c[0].Tasks != 2 || !slices.Equal(c[0].Courses, []int64{1, 2}) || c[0].SheetShare != nil ||
		c[0].ExamShare != nil || tt.Combined.Note == "" {
		t.Errorf("combined: %+v", tt.Combined)
	}
	one, _ := s.TaskTypes(ctx, []int64{1}, 10, false)
	if len(one.Courses) != 1 || one.Combined != nil || one.Courses[0].Types[0].Topics != nil || one.Courses[0].Types[0].Examples != nil {
		t.Errorf("course 1 only, concise: %+v", one)
	}
	if none, err := s.TaskTypes(ctx, []int64{9}, 10, false); err != nil || len(none.Courses) != 1 || len(none.Courses[0].Types) != 0 {
		t.Errorf("a course without tasks: %+v %v", none, err)
	}
	// A sync keeps the agent's tasks, types and links.
	seedTasks(t, s, 2000)
	for _, id := range []string{t1, t2, ty} {
		if it, err := s.Get(ctx, id); err != nil || it.Stale || it.Source != graph.SourceAgent {
			t.Errorf("after a sync %s: %+v %v", id, it, err)
		}
	}
	if again, _ := s.TaskTypes(ctx, []int64{1, 2}, 10, false); again.Combined == nil || len(again.Combined.Types) != 1 ||
		again.Combined.Types[0].Tasks != 2 {
		t.Errorf("after a sync: %+v", again)
	}
	st, _ := s.Stats(ctx)
	if st.Nodes[graph.KindTask] != 2 || st.Nodes[graph.KindTaskType] != 1 || st.Edges[graph.EdgeOfType] != 2 {
		t.Errorf("stats: %+v", st)
	}
}

// Gaps name the task types a course's exams weigh at least twice as much
// as its sheets, the heaviest in the exam first: the order is what tells
// a student where practice falls short. A type the sheets carry is none.
func TestTaskTypeGapsHeaviestFirst(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "cm:200", Kind: graph.KindActivity, Label: "Altklausur 2025", CourseID: 2})
		y.Edge("section:20", "cm:200", graph.EdgeContains)
		y.Node(graph.Node{ID: "cm:201", Kind: graph.KindActivity, Label: "Exercise sheet 1", CourseID: 2})
		y.Edge("section:20", "cm:201", graph.EdgeContains)
	})
	for _, tc := range []struct {
		anchor, task, typ string
		info              graph.TaskInfo
	}{
		{"cm:201", "Sheet 1, task 1", "Matrizen multiplizieren", graph.TaskInfo{Points: 5}},
		{"cm:200", "Exam, task 1", "Eigenwerte berechnen", graph.TaskInfo{Points: 4, Doc: graph.DocExam}},
		{"cm:200", "Exam, task 2", "Basis bestimmen", graph.TaskInfo{Points: 6, Doc: graph.DocExam}},
	} {
		ty, _, err := s.AddTaskType(ctx, tc.typ, 1)
		if err != nil {
			t.Fatal(err)
		}
		w, err := s.AddTask(ctx, tc.anchor, tc.task, tc.info, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetType(ctx, w.ID, ty, "", 1); err != nil {
			t.Fatal(err)
		}
	}
	tt, err := s.TaskTypes(ctx, []int64{2}, 10, false)
	if err != nil || len(tt.Courses) != 1 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	var got []string
	for _, g := range tt.Courses[0].Gaps {
		got = append(got, fmt.Sprintf("%s %.1f/%.1f", g.Label, g.ExamShare, g.SheetShare))
	}
	if want := "Basis bestimmen 0.6/0.0, Eigenwerte berechnen 0.4/0.0"; strings.Join(got, ", ") != want {
		t.Errorf("gaps %q, want %q", strings.Join(got, ", "), want)
	}
}

// The exports carry task types: an Obsidian folder and tag of their own
// with links both ways, Mermaid draws them in the course's diagram, and a
// course's snapshot holds the types of its tasks and their topics.
func TestTaskTypesExport(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedTasks(t, s, 1000)
	ty, _, _ := s.AddTaskType(ctx, "Eigenwerte berechnen", 1)
	w, _ := s.AddTask(ctx, "file:100/blatt2.pdf", "Blatt 2, Aufgabe 1", graph.TaskInfo{Points: 4}, 1)
	task := w.ID
	other, _, _ := s.AddTopic(ctx, "Charakteristisches Polynom", 1)
	for _, l := range [][3]string{{task, ty, graph.EdgeOfType}, {ty, other, graph.EdgeCovers}} {
		if _, err := s.Link(ctx, l[0], l[1], l[2], 1, "", 1); err != nil {
			t.Fatal(err)
		}
	}
	nodes, edges, err := s.Snapshot(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	has := func(id string) bool { return slices.ContainsFunc(nodes, func(n graph.Node) bool { return n.ID == id }) }
	if !has(task) || !has(ty) || !has(other) {
		t.Fatalf("course snapshot lacks the task, its type or the type's topic: %+v", nodes)
	}
	var typeNote, taskNote string
	for _, n := range graph.AsObsidian(nodes, edges, nil) {
		switch {
		case strings.HasPrefix(n.Path, "task_type/"):
			typeNote = string(n.Data)
		case strings.HasPrefix(n.Path, "task/"):
			taskNote = string(n.Data)
		}
	}
	if !strings.Contains(typeNote, "tags: [moodlemcp/task_type]") || !strings.Contains(typeNote, "## Tasks") ||
		!strings.Contains(typeNote, "## Covers") || !strings.Contains(typeNote, "[[task/") {
		t.Errorf("task type note:\n%s", typeNote)
	}
	if !strings.Contains(taskNote, "## Task type") || !strings.Contains(taskNote, "[[task_type/") ||
		!strings.Contains(taskNote, "points: 4") || !strings.Contains(taskNote, "## Part of") {
		t.Errorf("task note:\n%s", taskNote)
	}
	md := string(graph.AsMermaid(nodes, edges))
	if !strings.Contains(md, `{{"Eigenwerte berechnen"}}`) || !strings.Contains(md, "-->|of type|") ||
		!strings.Contains(md, "Charakteristisches Polynom") {
		t.Errorf("Mermaid lacks the task type:\n%s", md)
	}
}

// Tasks anchored on headings count by their file: two headings of one
// sheet are one sheet, and an example names the file, not the heading.
func TestTaskTypesSheetIsTheFile(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		for _, h := range []struct{ id, parent, label string }{
			{"heading:file:100/blatt2.pdf#2", "file:100/blatt2.pdf", "Aufgabe 2 (4 Punkte)"},
			{"heading:file:100/blatt2.pdf#3", "heading:file:100/blatt2.pdf#2", "(b) Zeigen Sie"},
		} {
			y.Node(graph.Node{ID: h.id, Kind: graph.KindHeading, Label: h.label, CourseID: 1})
			y.Edge(h.parent, h.id, graph.EdgeContains)
		}
	})
	ty, _, err := s.AddTaskType(ctx, "Eigenwerte berechnen", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"heading:file:100/blatt2.pdf#1", "heading:file:100/blatt2.pdf#2", "heading:file:100/blatt2.pdf#3", "cm:100"} {
		w, err := s.AddTask(ctx, from, "Aufgabe von "+from, graph.TaskInfo{Points: 2}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Link(ctx, w.ID, ty, graph.EdgeOfType, 1, "", 1); err != nil {
			t.Fatal(err)
		}
	}
	tt, err := s.TaskTypes(ctx, []int64{1}, 10, true)
	if err != nil || len(tt.Courses[0].Types) != 1 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	got := tt.Courses[0].Types
	// The three heading tasks are on blatt2.pdf, the fourth on its activity.
	if got[0].Tasks != 4 || got[0].Sheet.Docs != 2 {
		t.Errorf("tasks %d sheets %d, want 4 and 2", got[0].Tasks, got[0].Sheet.Docs)
	}
	for _, ex := range got[0].Examples {
		if want := map[bool]string{true: "Übungsblatt 2", false: "blatt2.pdf"}[strings.HasSuffix(ex.Label, "cm:100")]; ex.In != want {
			t.Errorf("example %q in %q, want %q", ex.Label, ex.In, want)
		}
	}
}

// Search finds a node by any of the words; nodes with all of them come
// first.
func TestSearchAnyWord(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "file:100/ha_1_l.pdf", Kind: graph.KindFile, Label: "ha_1_l.pdf", CourseID: 1})
		y.Node(graph.Node{ID: "file:100/ha_2_l.pdf", Kind: graph.KindFile, Label: "ha_2_l.pdf", CourseID: 1})
		y.Node(graph.Node{ID: "file:100/ha_1_l_2.pdf", Kind: graph.KindFile, Label: "ha_1_l ha_2_l.pdf", CourseID: 1})
		for _, id := range []string{"file:100/ha_1_l.pdf", "file:100/ha_2_l.pdf", "file:100/ha_1_l_2.pdf"} {
			y.Edge("cm:100", id, graph.EdgeContains)
		}
	})
	got, err := s.Search(ctx, "ha_1_l ha_2_l", 10)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, it := range got {
		ids = append(ids, it.ID)
	}
	if len(ids) != 3 || ids[0] != "file:100/ha_1_l_2.pdf" {
		t.Errorf("Search = %v, want the file with both words first, then the other two", ids)
	}
	if got, err := s.Search(ctx, "vektorräume nichtda", 10); err != nil || len(got) == 0 {
		t.Errorf("one word of two: %v %v", got, err)
	}
	// Only lone letters and digits: all of them are needed.
	if got, err := s.Search(ctx, "1 l", 10); err != nil || len(got) != 2 {
		t.Errorf("lone letters and digits: %v %v", got, err)
	}
}

// SetType keeps one type per task; Remove takes back the agent's nodes
// with their links, keeps a topic a sync derives too as the sync's, drops
// the agent's aliases of a removed topic and refuses what a sync read.
func TestSetTypeAndRemove(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedTasks(t, s, 1000)
	w, err := s.AddTask(ctx, "file:100/blatt2.pdf", "Aufgabe 1", graph.TaskInfo{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	task := w.ID
	a, _, _ := s.AddTaskType(ctx, "Eigenwerte berechnen", 1)
	b, _, _ := s.AddTaskType(ctx, "Diagonalisieren", 1)
	if r, err := s.SetType(ctx, task, a, "", 1); err != nil || len(r) != 0 {
		t.Fatalf("SetType = %v %v", r, err)
	}
	if r, err := s.SetType(ctx, task, b, "", 2); err != nil || !slices.Equal(r, []string{a}) {
		t.Fatalf("retype = %v %v", r, err)
	}
	if _, err := s.SetType(ctx, task, "topic:eigenwerte", "", 2); !errors.Is(err, graph.ErrKind) {
		t.Errorf("SetType to a topic: %v", err)
	}
	if _, err := s.Link(ctx, b, "topic:eigenwerte", graph.EdgeCovers, 1, "", 3); err != nil {
		t.Fatal(err)
	}
	own, _, _ := s.AddTopic(ctx, "Jordan-Normalform", 3)
	if err := s.AddAlias(ctx, "Jordan normal form", own, "en"); err != nil {
		t.Fatal(err)
	}
	// A topic the agent added that a sync derives as well.
	shared, _, _ := s.AddTopic(ctx, "Basiswechsel", 3)
	if _, err := s.Write(ctx, 4, func(y *graph.Sync) { y.Edge("section:10", y.Topic("Basiswechsel"), graph.EdgeCovers) }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id      string
		removed bool
		links   int
		err     error
	}{
		{task, true, 2, nil},
		{task, false, 0, nil},
		{b, true, 1, nil},
		{own, true, 0, nil},
		{"file:100/blatt2.pdf", false, 0, graph.ErrNotOwn},
		{"topic:eigenwerte", false, 0, graph.ErrNotOwn},
		{shared, true, 0, nil},
	} {
		removed, links, err := s.Remove(ctx, tc.id)
		if removed != tc.removed || links != tc.links || !errors.Is(err, tc.err) {
			t.Errorf("Remove(%q) = %v %d %v, want %v %d %v", tc.id, removed, links, err, tc.removed, tc.links, tc.err)
		}
	}
	if _, err := s.Get(ctx, own); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("removed topic: %v", err)
	}
	if found, _ := s.Resolve(ctx, "Jordan normal form"); len(found) != 0 {
		t.Errorf("alias of a removed topic: %v", found)
	}
	if it, err := s.Get(ctx, shared); err != nil || it.Source != graph.SourceDerived {
		t.Errorf("shared topic after remove: %+v %v", it, err)
	}
	if hits, err := s.Search(ctx, "Jordan Aufgabe", 10); err != nil || len(hits) != 0 {
		t.Errorf("search after remove: %v %v", hits, err)
	}
}

// task_types splits sheet and exam figures: a mock exam counts as an
// exam, practice material as a sheet; a share is the mean part of a
// document's points, from graded tasks with recorded points only, so
// documents of different scales compare; types that exams weigh at least
// twice as much as the sheets are gaps. 0 points with a source is known,
// without one unknown; an ungraded task or one of unknown points has no
// share, and a document without points none either (no task count
// stands in for points).
func TestTaskTypesSheetsAndExams(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		for _, f := range []string{"file:1/blatt1.pdf", "file:1/blatt2.pdf", "file:1/praesenz.pdf", "file:1/probe.pdf", "file:1/alt.pdf"} {
			y.Node(graph.Node{ID: f, Kind: graph.KindFile, Label: f[7:], CourseID: 1})
			y.Edge("cm:100", f, graph.EdgeContains)
		}
	})
	no := false
	for _, tc := range []struct {
		sheet, label, typ string
		info              graph.TaskInfo
	}{
		{"file:1/blatt1.pdf", "1", "Induktionsbeweis", graph.TaskInfo{Points: 6, PointsSource: graph.PointsAssignment}},
		{"file:1/blatt1.pdf", "2", "Schubfachprinzip", graph.TaskInfo{Points: 4, PointsSource: graph.PointsAssignment}},
		{"file:1/blatt2.pdf", "1", "Induktionsbeweis", graph.TaskInfo{Points: 10, PointsSource: graph.PointsDocument}},
		{"file:1/blatt2.pdf", "2", "Induktionsbeweis", graph.TaskInfo{}},
		{"file:1/praesenz.pdf", "1", "Induktionsbeweis", graph.TaskInfo{Doc: graph.DocPractice, Graded: &no}},
		{"file:1/praesenz.pdf", "2", "Schubfachprinzip", graph.TaskInfo{Doc: graph.DocPractice, Graded: &no, PointsSource: graph.PointsDocument}},
		{"file:1/probe.pdf", "1a", "Schubfachprinzip", graph.TaskInfo{Points: 30, Doc: graph.DocMock}},
		{"file:1/probe.pdf", "1b", "Rekursion auflösen", graph.TaskInfo{Points: 10, Doc: graph.DocMock}},
		{"file:1/alt.pdf", "2", "Rekursion auflösen", graph.TaskInfo{Points: 20, Doc: graph.DocExam}},
		{"file:1/alt.pdf", "3", "Induktionsbeweis", graph.TaskInfo{Points: 20, Doc: graph.DocExam}},
		{"file:1/alt.pdf", "4", "", graph.TaskInfo{Points: 10, Doc: graph.DocExam}},
	} {
		w, err := s.AddTask(ctx, tc.sheet, tc.label, tc.info, 1)
		if err != nil {
			t.Fatal(err)
		}
		id := w.ID
		if tc.typ == "" {
			continue
		}
		ty, _, err := s.AddTaskType(ctx, tc.typ, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetType(ctx, id, ty, "", 1); err != nil {
			t.Fatal(err)
		}
	}
	tt, err := s.TaskTypes(ctx, []int64{1}, 10, false)
	if err != nil || len(tt.Courses) != 1 || len(tt.Courses[0].Types) != 3 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
	ct := tt.Courses[0]
	types, gaps := ct.Types, ct.Gaps
	// Sheets with points: blatt1 (10), blatt2 (10); praesenz has none.
	// Exams: probe (40), alt (50).
	if ct.Sheets != 2 || ct.Exams != 2 || ct.NoPoints != 1 {
		t.Errorf("documents: %d sheets %d exams %d without points", ct.Sheets, ct.Exams, ct.NoPoints)
	}
	by := map[string]graph.TaskType{}
	for _, ty := range types {
		by[ty.Label] = ty
	}
	for _, tc := range []struct {
		name              string
		sheet, exam       graph.Figures
		ungraded, unknown int
	}{
		{"Induktionsbeweis", graph.Figures{Tasks: 4, Docs: 3, Points: 16, Share: 0.8}, graph.Figures{Tasks: 1, Docs: 1, Points: 20, Share: 0.2}, 1, 1},
		{"Schubfachprinzip", graph.Figures{Tasks: 2, Docs: 2, Points: 4, Share: 0.2}, graph.Figures{Tasks: 1, Docs: 1, Points: 30, Share: 0.38}, 1, 0},
		{"Rekursion auflösen", graph.Figures{}, graph.Figures{Tasks: 2, Docs: 2, Points: 30, Share: 0.33}, 0, 0},
	} {
		got := by[tc.name]
		if got.Sheet != tc.sheet || got.Exam != tc.exam || got.Ungraded != tc.ungraded || got.UnknownPoints != tc.unknown {
			t.Errorf("%s: sheet %+v exam %+v ungraded %d unknown %d", tc.name, got.Sheet, got.Exam, got.Ungraded, got.UnknownPoints)
		}
	}
	if len(gaps) != 1 || gaps[0].Label != "Rekursion auflösen" || gaps[0].ExamShare != 0.33 || gaps[0].SheetShare != 0 {
		t.Errorf("gaps: %+v", gaps)
	}
	if types[0].Label != "Induktionsbeweis" {
		t.Errorf("order: %+v", types)
	}
	if top, _ := s.TaskTypes(ctx, []int64{1}, 1, false); len(top.Courses[0].Types) != 1 || len(top.Courses[0].Gaps) != 1 {
		t.Errorf("limit (the gaps still from every type): %+v", top)
	}
}

// Search with courses keeps the nodes of those courses and the nodes of
// no course they link to; without courses it searches everything.
func TestSearchInCourses(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "course:3", Kind: graph.KindCourse, Label: "Rechnernetze", CourseID: 3})
		for _, n := range []graph.Node{
			{ID: "file:1/quokka-a.pdf", Kind: graph.KindFile, Label: "quokka a.pdf", CourseID: 1},
			{ID: "file:2/quokka-b.pdf", Kind: graph.KindFile, Label: "quokka b.pdf", CourseID: 2},
			{ID: "file:3/quokka-c.pdf", Kind: graph.KindFile, Label: "quokka c.pdf", CourseID: 3},
			{ID: graph.TopicID("quokka linked"), Kind: graph.KindTopic, Label: "quokka linked"},
			{ID: graph.TopicID("quokka alone"), Kind: graph.KindTopic, Label: "quokka alone"},
		} {
			y.Node(n)
		}
		y.Edge("cm:100", "file:1/quokka-a.pdf", graph.EdgeContains)
		y.Edge("course:2", "file:2/quokka-b.pdf", graph.EdgeContains)
		y.Edge("course:3", "file:3/quokka-c.pdf", graph.EdgeContains)
		y.Edge("file:1/quokka-a.pdf", graph.TopicID("quokka linked"), graph.EdgeCovers)
	})
	ids := func(courses ...int64) []string {
		t.Helper()
		got, err := s.Search(ctx, "quokka", 20, courses...)
		if err != nil {
			t.Fatal(err)
		}
		var l []string
		for _, it := range got {
			l = append(l, it.ID)
		}
		slices.Sort(l)
		return l
	}
	for _, c := range []struct {
		courses []int64
		want    []string
	}{
		{nil, []string{"file:1/quokka-a.pdf", "file:2/quokka-b.pdf", "file:3/quokka-c.pdf", "topic:quokka alone", "topic:quokka linked"}},
		{[]int64{1}, []string{"file:1/quokka-a.pdf", "topic:quokka linked"}},
		{[]int64{2}, []string{"file:2/quokka-b.pdf"}},
		{[]int64{2, 3}, []string{"file:2/quokka-b.pdf", "file:3/quokka-c.pdf"}},
		{[]int64{99}, nil},
	} {
		if got := ids(c.courses...); !slices.Equal(got, c.want) {
			t.Errorf("courses %v: %v, want %v", c.courses, got, c.want)
		}
	}
}
