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
