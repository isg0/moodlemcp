// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// mermaidRoom is what a diagram keeps free of MermaidMaxChars for the
// next link and the nodes it declares.
const mermaidRoom = 400

// mermaidStar draws a course with n activities, one link each. The labels
// are 60 two-byte letters; narrow of these letters take one byte instead.
func mermaidStar(n, narrow int) string {
	nodes := []graph.Node{{ID: "c", Kind: graph.KindCourse, Label: "Course", CourseID: 1}}
	var edges []graph.Edge
	for i := range n {
		k := min(narrow, 60)
		narrow -= k
		id := fmt.Sprintf("a%d", i)
		nodes = append(nodes, graph.Node{ID: id, Kind: graph.KindActivity, Label: strings.Repeat("a", k) + strings.Repeat("ä", 60-k), CourseID: 1})
		edges = append(edges, graph.Edge{Src: "c", Dst: id, Kind: graph.EdgeContains})
	}
	return string(graph.AsMermaid(nodes, edges))
}

// mermaidSize is the size of the diagram's nodes and links in bytes.
func mermaidSize(t *testing.T, md string) int {
	t.Helper()
	_, body, ok := strings.Cut(md, "flowchart LR\n")
	body, _, closed := strings.Cut(body, "```")
	if !ok || !closed {
		t.Fatalf("no diagram in %q", md)
	}
	return len(body)
}

// A diagram that leaves exactly the room of one more link takes it; one
// byte more, and the link is left out and counted.
func TestMermaidTakesALinkThatJustFits(t *testing.T) {
	t.Parallel()
	const full = graph.MermaidMaxChars - mermaidRoom
	n := 1
	for mermaidSize(t, mermaidStar(n, 0)) < full {
		n++
	}
	narrow := mermaidSize(t, mermaidStar(n, 0)) - full
	if size := mermaidSize(t, mermaidStar(n, narrow)); size != full || n >= graph.MermaidMaxEdges {
		t.Fatalf("%d links of %d bytes, want %d bytes below the cap of links", n, size, full)
	}
	if md := mermaidStar(n+1, narrow); strings.Count(md, "-->") != n+1 || strings.Contains(md, "left out") {
		t.Errorf("%d links drawn, want all %d", strings.Count(md, "-->"), n+1)
	}
	if narrow == 0 {
		t.Fatal("no letter to widen")
	}
	if md := mermaidStar(n+1, narrow-1); strings.Count(md, "-->") != n || !strings.Contains(md, "\n1 more links left out") {
		t.Errorf("%d links drawn, want %d and one counted as left out", strings.Count(md, "-->"), n)
	}
}
