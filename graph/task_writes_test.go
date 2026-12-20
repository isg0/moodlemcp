// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// TestTaskExamFlagInNotes pins which tasks an Obsidian note marks
// exam: true: those on an exam or a mock exam, never those on a sheet or
// practice material. A student filtering the vault by exam would
// otherwise revise sheet tasks as exam tasks, or miss mock exam ones.
func TestTaskExamFlagInNotes(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	exam := map[string]bool{}
	for _, c := range []struct {
		doc  string
		exam bool
	}{{graph.DocSheet, false}, {graph.DocPractice, false}, {graph.DocExam, true}, {graph.DocMock, true}} {
		w, err := s.AddTask(ctx, "file:100/blatt2.pdf", "Task on a "+c.doc, graph.TaskInfo{Points: 2, Doc: c.doc}, 1100)
		if err != nil {
			t.Fatal(err)
		}
		exam[w.ID] = c.exam
	}
	nodes, edges, err := s.Snapshot(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	notes := graph.AsObsidian(nodes, edges, nil)
	seen := 0
	for _, n := range notes {
		data := string(n.Data)
		for id, want := range exam {
			if !strings.Contains(data, "id: \""+id+"\"\n") {
				continue
			}
			seen++
			if got := strings.Contains(data, "\nexam: true\n"); got != want {
				t.Errorf("%s: exam: true %v, want %v:\n%s", n.Path, got, want, data)
			}
		}
	}
	if seen != len(exam) {
		t.Errorf("%d of %d task notes found", seen, len(exam))
	}
}

// TestRemoveDropsTheTopicsAlias pins that removing the agent's own topic
// takes its agent alias with it: the name is free again for another
// topic. A leftover alias would refuse it (ErrAliasTaken) for a topic
// that no longer exists.
func TestRemoveDropsTheTopicsAlias(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	a, _, err := s.AddTopic(ctx, "Jordan-Normalform", 1100)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.AddTopic(ctx, "Spektralsatz", 1100)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddAlias(ctx, "Jordan normal form", a, "en"); err != nil {
		t.Fatal(err)
	}
	if removed, _, err := s.Remove(ctx, a); !removed || err != nil {
		t.Fatalf("Remove(%s) = %v %v", a, removed, err)
	}
	if err := s.AddAlias(ctx, "Jordan normal form", b, "en"); err != nil {
		t.Errorf("the alias of a removed topic for another one: %v", err)
	}
}
