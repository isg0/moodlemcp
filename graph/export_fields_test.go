// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/graph"
)

// exportFixture is a course node with a link and a due time, a task type
// that belongs to no course (CourseID 0) and has neither, and one edge of
// confidence 0.85 between them.
func exportFixture() ([]graph.Node, []graph.Edge) {
	nodes := []graph.Node{
		{ID: "section:1", Kind: graph.KindSection, Label: "Week one", CourseID: 1, URL: "https://m.example/course/view.php?id=1#section-1",
			Props: map[string]any{"due": int64(86400)}},
		{ID: "task_type:proof", Kind: graph.KindTaskType, Label: "Proof"},
	}
	edges := []graph.Edge{{Src: "section:1", Dst: "task_type:proof", Kind: graph.EdgeCovers, Source: "agent", Confidence: 0.85}}
	return nodes, edges
}

// TestGraphMLOptionalFields pins which node data GraphML writes: course,
// url and due only when the node has them. A task type with a "course 0"
// or a 1970 due date would mislead Gephi or yEd filters. The first edge
// is e1 and a confidence keeps its digits, as NetworkX reads them back.
func TestGraphMLOptionalFields(t *testing.T) {
	t.Parallel()
	nodes, edges := exportFixture()
	x := string(graph.AsGraphML(nodes, edges, time.UTC))
	section, rest, _ := strings.Cut(x, `<node id="task_type:proof">`)
	taskType, edgePart, _ := strings.Cut(rest, "</node>")
	for _, want := range []string{
		`<data key="course">1</data>`,
		`<data key="url">https://m.example/course/view.php?id=1#section-1</data>`,
		`<data key="due">1970-01-02T00:00Z</data>`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the section lacks %s:\n%s", want, section)
		}
	}
	for _, unwanted := range []string{`key="course"`, `key="url"`, `key="due"`} {
		if strings.Contains(taskType, unwanted) {
			t.Errorf("the task type has %s:\n%s", unwanted, taskType)
		}
	}
	if !strings.Contains(edgePart, `<edge id="e1" source="section:1" target="task_type:proof">`) {
		t.Errorf("the first edge is not e1:\n%s", edgePart)
	}
	if !strings.Contains(edgePart, `<data key="confidence">0.85</data>`) {
		t.Errorf("the confidence is not 0.85:\n%s", edgePart)
	}
}

// TestCytoscapeOptionalFields pins the same rules for Cytoscape.js JSON:
// course, url and due keys only when the node has them, edge ids from
// e1.
func TestCytoscapeOptionalFields(t *testing.T) {
	t.Parallel()
	nodes, edges := exportFixture()
	var out struct {
		Elements struct {
			Nodes []struct{ Data map[string]any }
			Edges []struct{ Data map[string]any }
		}
	}
	if err := json.Unmarshal(graph.AsCytoscape(nodes, edges, time.UTC), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Elements.Nodes) != 2 || len(out.Elements.Edges) != 1 {
		t.Fatalf("%d nodes, %d edges", len(out.Elements.Nodes), len(out.Elements.Edges))
	}
	section, taskType := out.Elements.Nodes[0].Data, out.Elements.Nodes[1].Data
	if section["course"] != 1.0 || section["url"] != nodes[0].URL || section["due"] != "1970-01-02T00:00Z" {
		t.Errorf("section data %v", section)
	}
	for _, k := range []string{"course", "url", "due"} {
		if _, ok := taskType[k]; ok {
			t.Errorf("the task type has %q: %v", k, taskType)
		}
	}
	if e := out.Elements.Edges[0].Data; e["id"] != "e1" || e["confidence"] != 0.85 {
		t.Errorf("edge data %v", e)
	}
}

// TestObsidianFrontmatterFields pins a note's frontmatter: the course by
// name and id, the Moodle link, due, points without a trailing ".0" and
// exam: true, each only on the node that has it. A note with none of
// them has no empty "## Figures" or link section either: Obsidian's
// properties view and outline would show them as clutter.
func TestObsidianFrontmatterFields(t *testing.T) {
	t.Parallel()
	nodes := []graph.Node{
		{ID: "course:1", Kind: graph.KindCourse, Label: "Course A", CourseID: 1},
		{ID: "section:1", Kind: graph.KindSection, Label: "Week one", CourseID: 1, URL: "https://m.example/s/1",
			Props: map[string]any{"due": int64(86400), "points": 10.0, "exam": true}},
		{ID: "task_type:proof", Kind: graph.KindTaskType, Label: "Proof", Props: map[string]any{"points": 0.0, "exam": false}},
	}
	notes := graph.AsObsidian(nodes, nil, time.UTC)
	if len(notes) != 3 {
		t.Fatalf("%d notes", len(notes))
	}
	section, taskType := string(notes[1].Data), string(notes[2].Data)
	for _, want := range []string{"course: \"Course A\"\ncourseId: 1\n", "moodle: \"https://m.example/s/1\"\n",
		"due: \"1970-01-02T00:00Z\"\n", "points: 10\n", "exam: true\n"} {
		if !strings.Contains(section, want) {
			t.Errorf("the section note lacks %q:\n%s", want, section)
		}
	}
	for _, unwanted := range []string{"course:", "courseId:", "moodle:", "due:", "points:", "exam:", "\n## "} {
		if strings.Contains(taskType, unwanted) {
			t.Errorf("the task type note has %q:\n%s", unwanted, taskType)
		}
	}
}

// TestMermaidSmallDiagram pins a diagram that fits: node names start at
// n1, the links are drawn, and it does not claim to have left links
// out.
func TestMermaidSmallDiagram(t *testing.T) {
	t.Parallel()
	nodes := []graph.Node{
		{ID: "course:1", Kind: graph.KindCourse, Label: "Course A", CourseID: 1},
		{ID: "section:1", Kind: graph.KindSection, Label: "Week one", CourseID: 1},
		{ID: "section:2", Kind: graph.KindSection, Label: "Week two", CourseID: 1},
	}
	edges := []graph.Edge{
		{Src: "course:1", Dst: "section:1", Kind: graph.EdgeContains},
		{Src: "course:1", Dst: "section:2", Kind: graph.EdgeContains},
	}
	md := string(graph.AsMermaid(nodes, edges))
	for _, want := range []string{"  n1[\"Course A\"]\n", "  n1 -->|contains| n2\n", "  n1 -->|contains| n3\n"} {
		if !strings.Contains(md, want) {
			t.Errorf("the diagram lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "left out") {
		t.Errorf("a diagram with every link says it left some out:\n%s", md)
	}
}

// TestMermaidCharBudget pins the character budget when it binds before
// the edge cap: long labels of 3-byte runes fill a diagram after 186 of
// 250 links. The diagram stays under MermaidMaxChars, and the
// note names exactly how many links it left out, so the count must
// follow the bytes each declaration and link really takes.
func TestMermaidCharBudget(t *testing.T) {
	t.Parallel()
	nodes := []graph.Node{{ID: "course:1", Kind: graph.KindCourse, Label: "Course A", CourseID: 1}}
	var edges []graph.Edge
	label := strings.Repeat("€", 60)
	for i := range 250 {
		id := "section:" + itoa(i)
		nodes = append(nodes, graph.Node{ID: id, Kind: graph.KindSection, Label: label, CourseID: 1})
		edges = append(edges, graph.Edge{Src: "course:1", Dst: id, Kind: graph.EdgeContains})
	}
	md := string(graph.AsMermaid(nodes, edges))
	_, block, _ := strings.Cut(md, "```mermaid")
	body, after, _ := strings.Cut(block, "```")
	if len(body) > graph.MermaidMaxChars {
		t.Errorf("a diagram of %d characters", len(body))
	}
	drawn := strings.Count(body, "-->")
	if drawn >= graph.MermaidMaxEdges {
		t.Fatalf("%d links drawn: the edge cap bound, not the character budget", drawn)
	}
	// 64 is what the budget leaves out with these labels: each link
	// declares one section of about 191 bytes (with indent and newline)
	// and takes a line of about 24.
	if want := "\n64 more links left out"; !strings.Contains(after, want) || drawn != 186 {
		t.Errorf("%d links drawn, note %q; want 186 and %q", drawn, strings.TrimSpace(after), want)
	}
}
