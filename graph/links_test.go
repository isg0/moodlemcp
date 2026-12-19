// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"fmt"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// flatLinks are the links of all groups of a node.
func flatLinks(groups []graph.LinkGroup) []graph.Link {
	var out []graph.Link
	for _, g := range groups {
		out = append(out, g.Links...)
	}
	return out
}

// A node's links come in groups by direction, edge and node kind, each
// capped on its own with its total and the rest in more, so a file's
// few tasks show beside its many headings; links to the courses keep
// leaves out are not counted.
func TestNeighborsGroupsLinks(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	if _, err := s.Write(ctx, 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "course:1", Kind: graph.KindCourse, Label: "Course", CourseID: 1})
		y.Node(graph.Node{ID: "file:1/skript.pdf", Kind: graph.KindFile, Label: "skript.pdf", CourseID: 1})
		y.Edge("course:1", "file:1/skript.pdf", graph.EdgeContains)
		for i := range 40 {
			id := fmt.Sprintf("heading:file:1/skript.pdf#%02d", i)
			y.Node(graph.Node{ID: id, Kind: graph.KindHeading, Label: fmt.Sprintf("Kapitel %d", i), CourseID: 1})
			y.Edge("file:1/skript.pdf", id, graph.EdgeContains)
		}
		y.Node(graph.Node{ID: "file:2/other.pdf", Kind: graph.KindFile, Label: "other.pdf", CourseID: 2})
		y.Edge("file:1/skript.pdf", "file:2/other.pdf", graph.EdgeContains)
	}); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Aufgabe 1", "Aufgabe 2"} {
		if _, err := s.AddTask(ctx, "file:1/skript.pdf", label, graph.TaskInfo{}, 1001); err != nil {
			t.Fatal(err)
		}
	}
	_, groups, err := s.Neighbors(ctx, "file:1/skript.pdf", 10, func(c int64) bool { return c == 1 })
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]graph.LinkGroup{}
	for _, g := range groups {
		got[g.Dir+" "+g.Kind+" "+g.NodeKind] = g
	}
	if len(groups) != 3 {
		t.Errorf("groups: %+v", groups)
	}
	if h := got["out contains heading"]; h.Total != 40 || h.More != 30 || len(h.Links) != 10 ||
		h.Links[0].Node.ID != "heading:file:1/skript.pdf#00" {
		t.Errorf("headings: total %d more %d links %d", h.Total, h.More, len(h.Links))
	}
	if tk := got["out contains task"]; tk.Total != 2 || tk.More != 0 || len(tk.Links) != 2 || tk.Links[0].Node.Kind != graph.KindTask {
		t.Errorf("tasks: %+v", tk)
	}
	if c := got["in contains course"]; c.Total != 1 || c.Links[0].Node.ID != "course:1" {
		t.Errorf("course: %+v", c)
	}
	if _, hidden := got["out contains file"]; hidden {
		t.Error("a file of a course left out is counted")
	}
	if _, all, _ := s.Neighbors(ctx, "file:1/skript.pdf", 10, nil); len(all) != 4 {
		t.Errorf("without keep: %d groups", len(all))
	}
}

// A group's links follow the document: headings by their first page and
// outline index ("#2" before "#10", a string sort cut "#2" to "#9"),
// figures by page, tasks by their label with numbers by value; live
// links come before stale ones.
func TestNeighborsDocumentOrder(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	const file = "file:1/blatt.pdf"
	if _, err := s.Write(ctx, 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "course:1", Kind: graph.KindCourse, Label: "Course", CourseID: 1})
		y.Node(graph.Node{ID: file, Kind: graph.KindFile, Label: "blatt.pdf", CourseID: 1})
		y.Edge("course:1", file, graph.EdgeContains)
		for i := 1; i <= 18; i++ {
			id := fmt.Sprintf("heading:%s#%d", file, i)
			// Labels that sort against the document: z before a.
			y.Node(graph.Node{ID: id, Kind: graph.KindHeading, Label: string(rune('z' - i)), CourseID: 1,
				Props: map[string]any{"from": 1 + i/4}})
			y.Edge(file, id, graph.EdgeContains)
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Aufgabe 10", "Aufgabe 2", "Aufgabe 1", "Aufgabe 9"} {
		if _, err := s.AddTask(ctx, file, label, graph.TaskInfo{}, 1001); err != nil {
			t.Fatal(err)
		}
	}
	for _, page := range []int{12, 3, 1} {
		if _, _, err := s.AddFigure(ctx, file, graph.FigureInfo{Page: page, Kind: graph.FigureGraph, Text: "x"}, 1001); err != nil {
			t.Fatal(err)
		}
	}
	_, groups, err := s.Neighbors(ctx, file, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, g := range groups {
		for _, l := range g.Links {
			v := l.Node.ID
			switch l.Node.Kind {
			case graph.KindTask:
				v = l.Node.Label
			case graph.KindFigure:
				v = l.Node.Label[len("Figure (graph), page "):]
			}
			got[g.NodeKind] = append(got[g.NodeKind], v)
		}
	}
	var heads []string
	for i := 1; i <= 10; i++ {
		heads = append(heads, fmt.Sprintf("heading:%s#%d", file, i))
	}
	for kind, want := range map[string][]string{
		graph.KindHeading: heads,
		graph.KindTask:    {"Aufgabe 1", "Aufgabe 2", "Aufgabe 9", "Aufgabe 10"},
		graph.KindFigure:  {"1: x", "3: x", "12: x"},
	} {
		if fmt.Sprint(got[kind]) != fmt.Sprint(want) {
			t.Errorf("%s: %v, want %v", kind, got[kind], want)
		}
	}
}

func TestNaturalCompare(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"#2", "#10", -1}, {"#10", "#2", 1}, {"#02", "#2", 0}, {"a2b", "a2c", -1}, {"a", "a1", -1}, {"Aufgabe 9", "Aufgabe 10", -1},
		{"x", "x", 0}, {"b", "a10", 1}, {"ä1", "ä01", 0},
	} {
		if got := graph.NaturalCompare(c.a, c.b); got != c.want {
			t.Errorf("%q vs %q: %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
