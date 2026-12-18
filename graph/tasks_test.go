// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"errors"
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
	t1, created, err := s.AddTask(ctx, "file:100/blatt2.pdf", "Blatt 2, Aufgabe 1", 4, false, 1)
	if err != nil || !created || !strings.HasPrefix(t1, "task:") {
		t.Fatalf("AddTask = %q %v %v", t1, created, err)
	}
	if again, created, _ := s.AddTask(ctx, "file:100/blatt2.pdf", "blatt 2,  aufgabe 1", 5, false, 2); again != t1 || created {
		t.Errorf("the same task twice: %q %v", again, created)
	}
	t2, _, err := s.AddTask(ctx, "cm:200", "Altklausur 2025, Aufgabe 3", 10, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		sheet, label string
		want         error
	}{
		{"nope", "Aufgabe 1", graph.ErrNoNode},
		{"topic:eigenwerte", "Aufgabe 1", graph.ErrSheet},
		{"course:1", "Aufgabe 1", graph.ErrSheet},
		{"cm:100", "  ", graph.ErrTask},
	} {
		if _, _, err := s.AddTask(ctx, tc.sheet, tc.label, 0, false, 1); !errors.Is(err, tc.want) {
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
	types, err := s.TaskTypes(ctx, []int64{1, 2}, 10)
	if err != nil || len(types) != 1 {
		t.Fatalf("TaskTypes = %+v %v", types, err)
	}
	got := types[0]
	if got.Type.ID != ty || got.Tasks != 2 || got.Sheets != 2 || got.Points != 15 || got.ExamTasks != 1 ||
		!slices.Equal(got.Courses, []int64{1, 2}) || len(got.Topics) != 1 || got.Topics[0].ID != "topic:eigenwerte" ||
		len(got.Examples) != 2 {
		t.Errorf("task type: %+v", got)
	}
	for _, ex := range got.Examples {
		if ex.In == "" || ex.Points == 0 {
			t.Errorf("an example lacks its sheet or points: %+v", ex)
		}
	}
	one, _ := s.TaskTypes(ctx, []int64{1}, 10)
	if len(one) != 1 || one[0].Tasks != 1 || one[0].ExamTasks != 0 || one[0].Points != 5 {
		t.Errorf("course 1 only: %+v", one)
	}
	if none, err := s.TaskTypes(ctx, []int64{9}, 10); err != nil || len(none) != 0 {
		t.Errorf("a course without tasks: %+v %v", none, err)
	}
	// A sync keeps the agent's tasks, types and links.
	seedTasks(t, s, 2000)
	for _, id := range []string{t1, t2, ty} {
		if it, err := s.Get(ctx, id); err != nil || it.Stale || it.Source != graph.SourceAgent {
			t.Errorf("after a sync %s: %+v %v", id, it, err)
		}
	}
	if again, _ := s.TaskTypes(ctx, []int64{1, 2}, 10); len(again) != 1 || again[0].Tasks != 2 {
		t.Errorf("after a sync: %+v", again)
	}
	st, _ := s.Stats(ctx)
	if st.Nodes[graph.KindTask] != 2 || st.Nodes[graph.KindTaskType] != 1 || st.Edges[graph.EdgeOfType] != 2 {
		t.Errorf("stats: %+v", st)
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
	task, _, _ := s.AddTask(ctx, "file:100/blatt2.pdf", "Blatt 2, Aufgabe 1", 4, false, 1)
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
