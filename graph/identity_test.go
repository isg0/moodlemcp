// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// seedSheets is seed with a second heading in course 1's sheet and an
// English sheet with a heading in course 2.
func seedSheets(t *testing.T, s *graph.Store, now int64) {
	t.Helper()
	seed(t, s, now, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "heading:file:100/blatt2.pdf#2", Kind: graph.KindHeading, Label: "Aufgabe 2", CourseID: 1})
		y.Edge("file:100/blatt2.pdf", "heading:file:100/blatt2.pdf#2", graph.EdgeContains)
		y.Node(graph.Node{ID: "cm:300", Kind: graph.KindActivity, Label: "Problem sheet 8", CourseID: 2})
		y.Edge("section:20", "cm:300", graph.EdgeContains)
		y.Node(graph.Node{ID: "file:300/sheet8.pdf", Kind: graph.KindFile, Label: "sheet8.pdf", CourseID: 2})
		y.Edge("cm:300", "file:300/sheet8.pdf", graph.EdgeContains)
		y.Node(graph.Node{ID: "heading:file:300/sheet8.pdf#1", Kind: graph.KindHeading, Label: "Problem 1", CourseID: 2})
		y.Edge("file:300/sheet8.pdf", "heading:file:300/sheet8.pdf#1", graph.EdgeContains)
	})
}

// anchorOf is the node a task is on.
func anchorOf(t *testing.T, s *graph.Store, task string) string {
	t.Helper()
	_, groups, err := s.Neighbors(t.Context(), task, 20, nil)
	if err != nil {
		t.Fatal(err)
	}
	var in []string
	for _, l := range flatLinks(groups) {
		if l.Dir == "in" && l.Kind == graph.EdgeContains {
			in = append(in, l.Node.ID)
		}
	}
	if len(in) != 1 {
		t.Fatalf("task %s is on %v, want one anchor", task, in)
	}
	return in[0]
}

// A task is its file's task of that name, whatever it is anchored on:
// written once on a heading and once on the file (or another heading of
// it), it is one task that moves to the anchor written, and its type is
// replaced. Another file, the file's activity, another name or another
// course is another task.
func TestTaskIdentityFollowsTheFile(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedSheets(t, s, 1000)
	a, _, _ := s.AddTaskType(ctx, "Eigenwerte berechnen", 1)
	b, _, _ := s.AddTaskType(ctx, "Diagonalisieren", 1)
	first, err := s.AddTask(ctx, "heading:file:100/blatt2.pdf#1", "Blatt 2, Aufgabe 1", graph.TaskInfo{Points: 10}, 1)
	if err != nil || !first.Created || first.Moved {
		t.Fatalf("first write = %+v %v", first, err)
	}
	if first.ID != graph.TaskID("file:100/blatt2.pdf", fold("Blatt 2, Aufgabe 1")) {
		t.Errorf("id %s does not follow the file", first.ID)
	}
	if _, err := s.SetType(ctx, first.ID, a, "", 1); err != nil {
		t.Fatal(err)
	}
	for i, anchor := range []string{"file:100/blatt2.pdf", "heading:file:100/blatt2.pdf#2", "heading:file:100/blatt2.pdf#2"} {
		w, err := s.AddTask(ctx, anchor, "blatt 2,  Aufgabe 1", graph.TaskInfo{Points: 12}, int64(2+i))
		if err != nil || w.ID != first.ID || w.Created || w.Moved != (i < 2) || w.Merged != 0 {
			t.Errorf("write on %s = %+v %v, want the same task, moved %v", anchor, w, err, i < 2)
		}
		if got := anchorOf(t, s, first.ID); got != anchor {
			t.Errorf("anchor after the write on %s: %s", anchor, got)
		}
	}
	if r, err := s.SetType(ctx, first.ID, b, "", 5); err != nil || !slices.Equal(r, []string{a}) {
		t.Errorf("retype = %v %v, want %s replaced", r, err, a)
	}
	if it, _ := s.Get(ctx, first.ID); it.Points != 12 || it.Label != "blatt 2, Aufgabe 1" {
		t.Errorf("properties not replaced: %+v", it)
	}
	for _, tc := range []struct{ anchor, label string }{
		{"cm:100", "Blatt 2, Aufgabe 1"},
		{"file:100/blatt2.pdf", "Blatt 2, Aufgabe 2"},
		{"heading:file:300/sheet8.pdf#1", "Blatt 2, Aufgabe 1"},
		{"file:300/sheet8.pdf", "Sheet 8, Problem 1"},
	} {
		w, err := s.AddTask(ctx, tc.anchor, tc.label, graph.TaskInfo{}, 6)
		if err != nil || !w.Created || w.ID == first.ID {
			t.Errorf("%s on %s = %+v %v, want a task of its own", tc.label, tc.anchor, w, err)
		}
	}
	// The same English task on the heading and the file of course 2.
	w, err := s.AddTask(ctx, "heading:file:300/sheet8.pdf#1", "Sheet 8, Problem 1", graph.TaskInfo{}, 7)
	if err != nil || w.Created || !w.Moved {
		t.Errorf("course 2 on the heading = %+v %v", w, err)
	}
	st, _ := s.Stats(ctx)
	if st.Nodes[graph.KindTask] != 5 {
		t.Errorf("tasks: %d, want 5", st.Nodes[graph.KindTask])
	}
}

// A task on a heading that a re-read drops moves to its file, and a task
// written on a heading that is stale already lands on the file: the same
// task either way.
func TestTaskOnADroppedHeadingMovesToItsFile(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedSheets(t, s, 1000)
	w, err := s.AddTask(ctx, "heading:file:100/blatt2.pdf#2", "Aufgabe 2", graph.TaskInfo{Points: 6}, 1001)
	if err != nil {
		t.Fatal(err)
	}
	// The re-read keeps heading #1 and drops #2.
	seed(t, s, 2000, nil)
	if it, err := s.Get(ctx, "heading:file:100/blatt2.pdf#2"); err != nil || !it.Stale {
		t.Fatalf("heading #2 after the re-read: %+v %v", it, err)
	}
	if got := anchorOf(t, s, w.ID); got != "file:100/blatt2.pdf" {
		t.Errorf("anchor after the re-read: %s, want the file", got)
	}
	again, err := s.AddTask(ctx, "heading:file:100/blatt2.pdf#2", "Aufgabe 2", graph.TaskInfo{Points: 6}, 2001)
	if err != nil || again.ID != w.ID || again.Created || again.Moved {
		t.Errorf("write on the stale heading = %+v %v", again, err)
	}
	if got := anchorOf(t, s, w.ID); got != "file:100/blatt2.pdf" {
		t.Errorf("anchor after a write on the stale heading: %s, want the file", got)
	}
	tt, err := s.TaskTypes(ctx, []int64{1}, 10, false)
	if err != nil || len(tt.Courses) != 1 {
		t.Fatalf("TaskTypes = %+v %v", tt, err)
	}
}

// rawTask writes a task as versions before ids followed the file did:
// its id from the anchor, with a type and optional covers link.
func rawTask(t *testing.T, db *sql.DB, id, anchor, label string, course, at int64, props, typ, topic string) {
	t.Helper()
	stmts := [][]any{{`INSERT INTO node(id, kind, label, norm, course_id, props, source, first_seen, last_seen)
		VALUES (?, 'task', ?, ?, ?, ?, 'agent', ?, ?)`, id, label, fold(label), course, props, at, at}}
	if anchor != "" {
		stmts = append(stmts, []any{`INSERT INTO edge(src, dst, kind, source, first_seen, last_seen) VALUES (?, ?, 'contains', 'agent', ?, ?)`,
			anchor, id, at, at})
	}
	if typ != "" {
		stmts = append(stmts, []any{`INSERT INTO edge(src, dst, kind, source, first_seen, last_seen) VALUES (?, ?, 'of_type', 'agent', ?, ?)`,
			id, typ, at, at})
	}
	if topic != "" {
		stmts = append(stmts, []any{`INSERT INTO edge(src, dst, kind, source, first_seen, last_seen) VALUES (?, ?, 'covers', 'agent', ?, ?)`,
			id, topic, at, at})
	}
	for _, st := range stmts {
		if _, err := db.ExecContext(t.Context(), st[0].(string), st[1:]...); err != nil {
			t.Fatal(err)
		}
	}
}

// Copies of one task from older versions (the same name in one file,
// anchored on a heading once and on the file once) are merged when the
// file opens: the oldest id stays, the links move to it, the newest
// properties, anchor and type win. Tasks of other files, other names and
// tasks without an anchor stay apart. A copy that turns up later merges
// on the next write.
func TestTaskCopiesMerge(t *testing.T) {
	t.Parallel()
	s, path := open(t)
	ctx := t.Context()
	seedSheets(t, s, 1000)
	a, _, _ := s.AddTaskType(ctx, "Eigenwerte berechnen", 1)
	b, _, _ := s.AddTaskType(ctx, "Diagonalisieren", 1)
	_ = s.Close()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	const label = "Blatt 2, Aufgabe 1"
	rawTask(t, db, "task:old1", "heading:file:100/blatt2.pdf#1", label, 1, 1010, `{"doc":"sheet","points":4}`, a, "")
	rawTask(t, db, "task:old2", "file:100/blatt2.pdf", "blatt 2, aufgabe 1", 1, 1020, `{"doc":"sheet","points":6}`, b, "topic:eigenwerte")
	rawTask(t, db, "task:old3", "heading:file:100/blatt2.pdf#2", label, 1, 1015, `{"doc":"sheet"}`, a, "")
	rawTask(t, db, "task:other", "file:300/sheet8.pdf", label, 2, 1005, `{"doc":"sheet"}`, a, "")
	rawTask(t, db, "task:name", "file:100/blatt2.pdf", "Blatt 2, Aufgabe 2", 1, 1005, `{"doc":"sheet"}`, "", "")
	rawTask(t, db, "task:loose1", "", label, 1, 1001, `{"doc":"sheet"}`, "", "")
	rawTask(t, db, "task:loose2", "", label, 2, 1002, `{"doc":"sheet"}`, "", "")
	if _, err := db.ExecContext(ctx, `DELETE FROM meta WHERE key = 'tasks'`); err != nil {
		t.Fatal(err)
	}
	s, err = graph.Open(ctx, path, fold)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for _, gone := range []string{"task:old2", "task:old3"} {
		if _, err := s.Get(ctx, gone); !errors.Is(err, graph.ErrNoNode) {
			t.Errorf("%s after the merge: %v", gone, err)
		}
	}
	for _, kept := range []string{"task:old1", "task:other", "task:name", "task:loose1", "task:loose2"} {
		if _, err := s.Get(ctx, kept); err != nil {
			t.Errorf("%s after the merge: %v", kept, err)
		}
	}
	it, groups, err := s.Neighbors(ctx, "task:old1", 20, nil)
	if err != nil {
		t.Fatal(err)
	}
	if it.Points != 6 || it.Label != "blatt 2, aufgabe 1" {
		t.Errorf("the merged task keeps the newest properties: %+v", it)
	}
	var got []string
	for _, l := range flatLinks(groups) {
		got = append(got, l.Dir+" "+l.Kind+" "+l.Node.ID)
	}
	slices.Sort(got)
	want := []string{"in contains file:100/blatt2.pdf", "out covers topic:eigenwerte", "out of_type " + b}
	if !slices.Equal(got, want) {
		t.Errorf("links after the merge: %v, want %v", got, want)
	}
	// Opening again changes nothing.
	_ = s.Close()
	if s, err = graph.Open(ctx, path, fold); err != nil {
		t.Fatal(err)
	}
	// A copy written by an older binary after the merge.
	rawTask(t, db, "task:old4", "heading:file:100/blatt2.pdf#2", label, 1, 1030, `{"doc":"sheet"}`, a, "")
	w, err := s.AddTask(ctx, "file:100/blatt2.pdf", label, graph.TaskInfo{Points: 8}, 1040)
	if err != nil || w.ID != "task:old1" || w.Created || w.Merged != 1 || !w.Moved {
		t.Errorf("write with a later copy = %+v %v", w, err)
	}
	if _, err := s.Get(ctx, "task:old4"); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("the later copy stayed: %v", err)
	}
	if got := anchorOf(t, s, "task:old1"); got != "file:100/blatt2.pdf" {
		t.Errorf("anchor: %s", got)
	}
}

// A refusal says whether a sync read the node or link from Moodle or
// derived it.
func TestRemoveRefusalNamesTheSource(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	_, _, err := s.Remove(ctx, "topic:eigenwerte")
	if !errors.Is(err, graph.ErrDerived) || !errors.Is(err, graph.ErrNotOwn) || err.Error() == graph.ErrNotOwn.Error() {
		t.Errorf("derived topic: %v", err)
	}
	_, _, err = s.Remove(ctx, "file:100/blatt2.pdf")
	if !errors.Is(err, graph.ErrNotOwn) || errors.Is(err, graph.ErrDerived) {
		t.Errorf("Moodle file: %v", err)
	}
	if _, err := s.Unlink(ctx, "section:10", "topic:vektorraeume", graph.EdgeCovers); !errors.Is(err, graph.ErrDerived) {
		t.Errorf("derived link: %v", err)
	}
	if _, err := s.Unlink(ctx, "course:1", "section:10", graph.EdgeContains); !errors.Is(err, graph.ErrNotOwn) || errors.Is(err, graph.ErrDerived) {
		t.Errorf("Moodle link: %v", err)
	}
}
