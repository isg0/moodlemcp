// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/isg0/moodlemcp/graph"
)

// fold is a small stand-in for moodle_search's folding: lower case,
// umlauts written out, words joined by one space.
func fold(s string) string {
	r := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
	s = r.Replace(strings.ToLower(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

func open(t *testing.T) (*graph.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "moodle.db")
	s, err := graph.Open(t.Context(), path, fold)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

// seed syncs two courses at time now: Lineare Algebra (course 1) with a
// section, a sheet with headings and a deadline, and Linear Algebra for
// engineers (course 2) in English.
func seed(t *testing.T, s *graph.Store, now int64, extra func(y *graph.Sync)) graph.Counts {
	t.Helper()
	ctx := t.Context()
	y, err := s.Begin(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	y.Node(graph.Node{ID: "course:1", Kind: graph.KindCourse, Label: "Lineare Algebra I", CourseID: 1})
	y.Node(graph.Node{ID: "section:10", Kind: graph.KindSection, Label: "Woche 2: Vektorräume", CourseID: 1})
	y.Edge("course:1", "section:10", graph.EdgeContains)
	y.Node(graph.Node{ID: "cm:100", Kind: graph.KindActivity, Label: "Übungsblatt 2", CourseID: 1, URL: "https://m.example/mod/assign/view.php?id=100",
		Props: map[string]any{"modname": "assign", "practice": true}})
	y.Edge("section:10", "cm:100", graph.EdgeContains)
	y.Node(graph.Node{ID: "deadline:assign:100", Kind: graph.KindDeadline, Label: "Due: Übungsblatt 2", CourseID: 1,
		Props: map[string]any{"due": now + 3600}})
	y.Edge("cm:100", "deadline:assign:100", graph.EdgeDeadline)
	y.Node(graph.Node{ID: "file:100/blatt2.pdf", Kind: graph.KindFile, Label: "blatt2.pdf", CourseID: 1,
		Props: map[string]any{"modified": int64(5), "practice": true}})
	y.Edge("cm:100", "file:100/blatt2.pdf", graph.EdgeContains)
	y.Node(graph.Node{ID: "heading:file:100/blatt2.pdf#1", Kind: graph.KindHeading, Label: "Eigenwerte", CourseID: 1,
		Props: map[string]any{"practice": true}})
	y.Edge("file:100/blatt2.pdf", "heading:file:100/blatt2.pdf#1", graph.EdgeContains)
	y.Node(graph.Node{ID: "exam_rule:1:a", Kind: graph.KindExamRule, Label: "Zulassung zur Klausur: 50 % der Punkte", CourseID: 1})
	y.Edge("course:1", "exam_rule:1:a", graph.EdgeContains)
	for _, c := range []struct{ from, name string }{{"section:10", "Woche 2: Vektorräume"}, {"heading:file:100/blatt2.pdf#1", "Eigenwerte"}} {
		if id := y.Topic(c.name); id != "" {
			y.Edge(c.from, id, graph.EdgeCovers)
		}
	}
	y.Node(graph.Node{ID: "course:2", Kind: graph.KindCourse, Label: "Linear Algebra for Engineers", CourseID: 2})
	y.Node(graph.Node{ID: "section:20", Kind: graph.KindSection, Label: "Lecture 3. Eigenvalues and Eigenvectors", CourseID: 2})
	y.Edge("course:2", "section:20", graph.EdgeContains)
	y.Edge("section:20", y.Topic("Lecture 3. Eigenvalues and Eigenvectors"), graph.EdgeCovers)
	if extra != nil {
		extra(y)
	}
	y.EndCourse(1)
	y.EndCourse(2)
	c, err := y.Commit()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTopicKeys(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, tc := range []struct{ in, key, label string }{
		{"Woche 3: Lineare Algebra", "lineare algebra", "Lineare Algebra"},
		{"Linear Algebra", "lineare algebra", "Linear Algebra"},
		{"Kapitel 2 - Ableitung (12.10.)", "ableitung", "Ableitung"},
		{"1.2 Derivatives", "ableitung", "Derivatives"},
		{"Lecture 4. Graph Theory", "graphentheorie", "Graph Theory"},
		{"Prädikatenlogik", "praedikatenlogik", "Prädikatenlogik"},
		{"Fourier-Reihen", "fourier reihen", "Fourier-Reihen"},
		{"Aufgabe 1: Selektion", "selektion", "Selektion"},
		{"Problem Solving", "problem solving", "Problem Solving"},
		{"Teil II: Graphen", "graphen", "Graphen"},
	} {
		key, label, ok := s.TopicKey(ctx, tc.in)
		if !ok || key != tc.key || label != tc.label {
			t.Errorf("TopicKey(%q) = %q, %q, %v; want %q, %q", tc.in, key, label, ok, tc.key, tc.label)
		}
	}
	for _, generic := range []string{"General", "Woche 3", "Einführung", "Übungsblatt 3", "Blatt 2", "12", "Literatur",
		"Q&A", strings.Repeat("Ein sehr langer Satz ", 6)} {
		if key, _, ok := s.TopicKey(ctx, generic); ok {
			t.Errorf("TopicKey(%q) = %q, want no topic", generic, key)
		}
	}
}

func TestOpenRefusesQuestionMarkAndReopens(t *testing.T) {
	t.Parallel()
	if _, err := graph.Open(t.Context(), filepath.Join(t.TempDir(), "a?b.db"), fold); !errors.Is(err, graph.ErrPath) {
		t.Fatalf("a path with ? = %v, want ErrPath", err)
	}
	s, path := open(t)
	seed(t, s, 1000, nil)
	_ = s.Close()
	s2, err := graph.Open(t.Context(), path, fold)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	st, err := s2.Stats(t.Context())
	if err != nil || st.Nodes[graph.KindCourse] != 2 || st.Edges[graph.EdgeCovers] != 3 {
		t.Fatalf("after reopening: %+v, %v", st, err)
	}
}

func TestSyncMarksStaleNeverDeletes(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	c := seed(t, s, 1000, nil)
	if c.Added == 0 || c.Stale != 0 {
		t.Fatalf("first sync: %+v", c)
	}
	// The agent's own topic and link survive what follows.
	id, created, err := s.AddTopic(ctx, "Spektralsatz", 1100)
	if err != nil || !created || id != "topic:spektralsatz" {
		t.Fatalf("AddTopic = %q %v %v", id, created, err)
	}
	if _, err := s.Link(ctx, "section:10", id, graph.EdgeCovers, 0.8, "the section's slides prove it", 1100); err != nil {
		t.Fatal(err)
	}
	// Second sync: the sheet is gone from Moodle, the file's outline was
	// not read again (Keep keeps its headings).
	y, err := s.Begin(ctx, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if mod, _, ok := y.FileSeen("file:100/blatt2.pdf"); !ok || mod != 5 {
		t.Errorf("FileSeen = %d %v", mod, ok)
	}
	if _, _, ok := y.FileSeen("file:none"); ok {
		t.Error("FileSeen of a missing file")
	}
	y.Node(graph.Node{ID: "course:1", Kind: graph.KindCourse, Label: "Lineare Algebra I", CourseID: 1})
	y.Node(graph.Node{ID: "section:10", Kind: graph.KindSection, Label: "Woche 2: Vektorräume", CourseID: 1})
	y.Edge("course:1", "section:10", graph.EdgeContains)
	y.Edge("section:10", y.Topic("Woche 2: Vektorräume"), graph.EdgeCovers)
	y.EndCourse(1)
	c, err = y.Commit()
	if err != nil {
		t.Fatal(err)
	}
	if c.Stale == 0 {
		t.Fatalf("second sync marked nothing stale: %+v", c)
	}
	nodes, edges, err := s.Snapshot(ctx, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]bool{}
	for _, n := range nodes {
		state[n.ID] = n.Stale
	}
	for id, stale := range map[string]bool{"cm:100": true, "file:100/blatt2.pdf": true, "exam_rule:1:a": true, "course:1": false,
		"section:10": false, "topic:spektralsatz": false, "topic:vektorraeume": false, "topic:eigenwerte": false, "course:2": false} {
		got, ok := state[id]
		if !ok || got != stale {
			t.Errorf("%s: present %v, stale %v; want stale %v", id, ok, got, stale)
		}
	}
	agent := false
	for _, e := range edges {
		if e.Src == "section:10" && e.Dst == "topic:spektralsatz" {
			agent = !e.Stale && e.Source == graph.SourceAgent && e.Reason != ""
		}
	}
	if !agent {
		t.Error("the agent's link did not survive the sync")
	}
	// Without stale ones, the snapshot leaves them out.
	nodes, _, _ = s.Snapshot(ctx, 0, false)
	if slices.ContainsFunc(nodes, func(n graph.Node) bool { return n.ID == "cm:100" }) {
		t.Error("a stale node in a snapshot without stale ones")
	}
	// A course that is gone: everything of it stale.
	y, _ = s.Begin(ctx, 3000)
	y.Gone(2)
	if _, err := y.Commit(); err != nil {
		t.Fatal(err)
	}
	nodes, _, _ = s.Snapshot(ctx, 2, true)
	for _, n := range nodes {
		if n.CourseID == 2 && !n.Stale {
			t.Errorf("%s of a gone course is not stale", n.ID)
		}
	}
}

func TestKeepHoldsHeadings(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	y, _ := s.Begin(ctx, 2000)
	y.Node(graph.Node{ID: "cm:100", Kind: graph.KindActivity, Label: "Übungsblatt 2", CourseID: 1})
	y.Node(graph.Node{ID: "file:100/blatt2.pdf", Kind: graph.KindFile, Label: "blatt2.pdf", CourseID: 1, Props: map[string]any{"modified": int64(5)}})
	y.Edge("cm:100", "file:100/blatt2.pdf", graph.EdgeContains)
	y.Keep("file:100/blatt2.pdf")
	y.EndCourse(1)
	if _, err := y.Commit(); err != nil {
		t.Fatal(err)
	}
	nodes, _, _ := s.Snapshot(ctx, 1, false)
	if !slices.ContainsFunc(nodes, func(n graph.Node) bool { return n.ID == "heading:file:100/blatt2.pdf#1" }) {
		t.Error("Keep did not keep the file's heading")
	}
	if !slices.ContainsFunc(nodes, func(n graph.Node) bool { return n.ID == "topic:eigenwerte" }) {
		t.Error("the heading's topic went stale")
	}
}

func TestQueries(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	topics, err := s.Topics(ctx, 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(topics) != 2 || !slices.ContainsFunc(topics, func(i graph.Item) bool { return i.ID == "topic:eigenwerte" }) {
		t.Fatalf("topics of course 1: %+v", topics)
	}
	// English and German names meet in one topic through the alias list.
	found, err := s.Resolve(ctx, "eigenvalues")
	if err != nil || len(found) == 0 || found[0].ID != "topic:eigenwerte" {
		t.Fatalf("Resolve(eigenvalues) = %+v, %v", found, err)
	}
	if found, _ := s.Resolve(ctx, "Vektor"); len(found) == 0 || found[0].ID != "topic:vektorraeume" {
		t.Errorf("Resolve by a word prefix = %+v", found)
	}
	m, err := s.Material(ctx, "topic:eigenwerte", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Material) != 2 || m.Material[0].CourseID == m.Material[1].CourseID {
		t.Fatalf("material of eigenwerte: %+v", m.Material)
	}
	for _, it := range m.Material {
		if it.Kind == graph.KindHeading && it.In != "blatt2.pdf" {
			t.Errorf("a heading's place: %q", it.In)
		}
	}
	over, err := s.Overlap(ctx, nil, 20)
	if err != nil || len(over) != 1 || over[0].Topic.ID != "topic:eigenwerte" || !slices.Equal(over[0].Courses, []int64{1, 2}) {
		t.Fatalf("overlap = %+v, %v", over, err)
	}
	if over, _ := s.Overlap(ctx, []int64{1}, 20); len(over) != 0 {
		t.Errorf("overlap within one course = %+v", over)
	}
	p, err := s.Practice(ctx, 1, 1000, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Rules) != 1 || len(p.Deadlines) != 1 || len(p.Topics) == 0 || p.Topics[0].Topic.ID != "topic:eigenwerte" ||
		len(p.Topics[0].Material) == 0 {
		t.Fatalf("practice: %+v", p)
	}
	if p, _ := s.Practice(ctx, 1, 999_999, 20); len(p.Deadlines) != 0 {
		t.Errorf("a past deadline to practice for: %+v", p.Deadlines)
	}
	n, groups, err := s.Neighbors(ctx, "section:10", 50, nil)
	links := flatLinks(groups)
	if err != nil || n.ID != "section:10" || len(links) != 3 {
		t.Fatalf("neighbors = %+v %+v %v", n, links, err)
	}
	if _, _, err := s.Neighbors(ctx, "nope", 5, nil); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("neighbors of a missing node: %v", err)
	}
	hits, err := s.Search(ctx, "übungsblatt", 10)
	if err != nil || len(hits) == 0 || hits[0].ID != "cm:100" {
		t.Fatalf("search = %+v %v", hits, err)
	}
	if hits, _ := s.Search(ctx, `"*`, 10); len(hits) != 0 {
		t.Errorf("search of punctuation = %+v", hits)
	}
}

// Overlap counts a same_topic_as group as one topic, answered once
// through its smallest id with the others under Same, ranks the topics
// shared by more courses first and cuts at the limit: two names for one
// topic in two courses are one overlap, not two topics of one course.
func TestOverlapGroupsAndRanks(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "course:3", Kind: graph.KindCourse, Label: "Numerik", CourseID: 3})
		y.Node(graph.Node{ID: "section:30", Kind: graph.KindSection, Label: "Eigenwerte", CourseID: 3})
		y.Edge("course:3", "section:30", graph.EdgeContains)
		y.Edge("section:30", y.Topic("Eigenwerte"), graph.EdgeCovers)
		y.EndCourse(3)
	})
	spec, _, err := s.AddTopic(ctx, "Spektralsatz", 1100)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range [][3]string{{"section:20", spec, graph.EdgeCovers}, {"topic:vektorraeume", spec, graph.EdgeSame}} {
		if _, err := s.Link(ctx, l[0], l[1], l[2], 1, "test", 1100); err != nil {
			t.Fatal(err)
		}
	}
	over, err := s.Overlap(ctx, nil, 20)
	if err != nil || len(over) != 2 {
		t.Fatalf("overlap = %+v, %v", over, err)
	}
	if over[0].Topic.ID != "topic:eigenwerte" || !slices.Equal(over[0].Courses, []int64{1, 2, 3}) {
		t.Errorf("first = %+v", over[0])
	}
	if over[1].Topic.ID != spec || !slices.Equal(over[1].Courses, []int64{1, 2}) || !slices.Equal(over[1].Same, []string{"topic:vektorraeume"}) {
		t.Errorf("group = %+v", over[1])
	}
	if over, _ := s.Overlap(ctx, nil, 1); len(over) != 1 || over[0].Topic.ID != "topic:eigenwerte" {
		t.Errorf("limit 1 = %+v", over)
	}
}

func TestAgentWrites(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	if _, _, err := s.AddTopic(ctx, "Woche 3", 1); !errors.Is(err, graph.ErrTopic) {
		t.Errorf("a generic topic: %v", err)
	}
	id, created, err := s.AddTopic(ctx, "Eigenvalues", 1)
	if err != nil || created || id != "topic:eigenwerte" {
		t.Errorf("an existing topic by its English name: %q %v %v", id, created, err)
	}
	spec, _, _ := s.AddTopic(ctx, "Spektralsatz", 1)
	for _, tc := range []struct {
		src, dst, kind string
		want           error
	}{
		{"section:10", "nope", graph.EdgeCovers, graph.ErrNoNode},
		{"section:10", "section:20", graph.EdgeCovers, graph.ErrKind},
		{"section:10", spec, graph.EdgePrereq, graph.ErrKind},
		{spec, spec, graph.EdgeSame, graph.ErrSelf},
		{"section:10", spec, "contains", graph.ErrKind},
	} {
		if _, err := s.Link(ctx, tc.src, tc.dst, tc.kind, 1, "", 1); !errors.Is(err, tc.want) {
			t.Errorf("Link(%s %s %s) = %v, want %v", tc.src, tc.kind, tc.dst, err, tc.want)
		}
	}
	if created, err := s.Link(ctx, "topic:eigenwerte", spec, graph.EdgePrereq, 0.9, "", 1); err != nil || !created {
		t.Fatalf("prerequisite: %v %v", created, err)
	}
	if created, _ := s.Link(ctx, "topic:eigenwerte", spec, graph.EdgePrereq, 0.9, "", 1); created {
		t.Error("the same link twice")
	}
	if _, err := s.Link(ctx, spec, "topic:eigenwerte", graph.EdgePrereq, 1, "", 1); !errors.Is(err, graph.ErrCycle) {
		t.Errorf("a prerequisite cycle: %v", err)
	}
	m, _ := s.Material(ctx, spec, 10)
	if len(m.Prerequisites) != 1 || m.Prerequisites[0].ID != "topic:eigenwerte" {
		t.Errorf("prerequisites of the agent's topic: %+v", m.Prerequisites)
	}
	if _, err := s.Link(ctx, "topic:vektorraeume", spec, graph.EdgeSame, 0.5, "same", 1); err != nil {
		t.Fatal(err)
	}
	m, _ = s.Material(ctx, spec, 10)
	if len(m.Group) != 2 || len(m.Material) == 0 {
		t.Errorf("same_topic_as joins the material: %+v", m)
	}
	if ok, err := s.Unlink(ctx, "section:10", "topic:vektorraeume", graph.EdgeCovers); !errors.Is(err, graph.ErrNotOwn) || ok {
		t.Errorf("unlink of a sync's edge: %v %v", ok, err)
	}
	if ok, err := s.Unlink(ctx, "topic:vektorraeume", spec, graph.EdgeSame); err != nil || !ok {
		t.Errorf("unlink of the agent's edge: %v %v", ok, err)
	}
	if ok, _ := s.Unlink(ctx, "topic:vektorraeume", spec, graph.EdgeSame); ok {
		t.Error("unlink twice")
	}
	if err := s.AddAlias(ctx, "Spectral theorem", spec, "en"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAlias(ctx, "x", spec, "fr"); !errors.Is(err, graph.ErrLang) {
		t.Errorf("alias lang: %v", err)
	}
	if err := s.AddAlias(ctx, "x", "section:10", "en"); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("alias of a non-topic: %v", err)
	}
	if found, _ := s.Resolve(ctx, "spectral theorem"); len(found) == 0 || found[0].ID != spec {
		t.Errorf("the agent's alias: %+v", found)
	}
}

func TestExports(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	nodes, edges, err := s.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	// GraphML is well-formed XML with every node.
	gml := graph.AsGraphML(nodes, edges, nil)
	var doc struct {
		Graph struct {
			Nodes []struct {
				ID string `xml:"id,attr"`
			} `xml:"node"`
			Edges []struct{} `xml:"edge"`
		} `xml:"graph"`
	}
	if err := xml.Unmarshal(gml, &doc); err != nil || len(doc.Graph.Nodes) != len(nodes) || len(doc.Graph.Edges) != len(edges) {
		t.Fatalf("GraphML: %v, %d nodes, %d edges", err, len(doc.Graph.Nodes), len(doc.Graph.Edges))
	}
	// Cytoscape.js elements.
	var cy struct {
		Elements struct {
			Nodes []struct {
				Data map[string]any `json:"data"`
			} `json:"nodes"`
			Edges []struct {
				Data map[string]any `json:"data"`
			} `json:"edges"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(graph.AsCytoscape(nodes, edges, nil), &cy); err != nil || len(cy.Elements.Nodes) != len(nodes) ||
		cy.Elements.Edges[0].Data["source"] == nil {
		t.Fatalf("Cytoscape: %v %+v", err, cy)
	}
	// Mermaid: one diagram per course.
	md := string(graph.AsMermaid(nodes, edges))
	if strings.Count(md, "```mermaid") != 2 || !strings.Contains(md, "## Lineare Algebra I") {
		t.Fatalf("Mermaid:\n%s", md)
	}
	// Obsidian: one note per node, links in the body, frontmatter.
	notes := graph.AsObsidian(nodes, edges, nil)
	if len(notes) != len(nodes) {
		t.Fatalf("%d notes for %d nodes", len(notes), len(nodes))
	}
	var sec string
	for _, n := range notes {
		if strings.Contains(string(n.Data), `id: "section:10"`) {
			sec = string(n.Data)
		}
	}
	if !strings.HasPrefix(sec, "---\n") || !strings.Contains(sec, "## Covers") || !strings.Contains(sec, "[[topic/Eigenwerte") &&
		!strings.Contains(sec, "[[topic/Vektorräume") {
		t.Fatalf("section note:\n%s", sec)
	}
}

// An Obsidian note says when its node is gone from Moodle (stale), so an
// old week is not taken for current material, and a deadline whose due
// time a sync hands over as an integer (before it is stored as JSON)
// still carries its due date.
func TestObsidianStaleAndIntegerDue(t *testing.T) {
	t.Parallel()
	nodes := []graph.Node{
		{ID: "section:9", Kind: graph.KindSection, Label: "Old week", CourseID: 1, Stale: true},
		{ID: "deadline:assign:9", Kind: graph.KindDeadline, Label: "Due: Sheet 9", CourseID: 1, Props: map[string]any{"due": int64(86400)}},
	}
	notes := graph.AsObsidian(nodes, nil, time.UTC)
	if len(notes) != 2 {
		t.Fatalf("%d notes", len(notes))
	}
	if got := string(notes[0].Data); !strings.Contains(got, "stale: true") || !strings.Contains(got, "No longer in Moodle (stale).") {
		t.Errorf("stale note:\n%s", got)
	}
	if got := string(notes[1].Data); !strings.Contains(got, `due: "1970-01-02T00:00Z"`) {
		t.Errorf("deadline note:\n%s", got)
	}
}

func TestMermaidStaysUnderLimits(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		for i := range 700 {
			id := "section:x" + strings.Repeat("y", i%7) + string(rune('a'+i%26)) + itoa(i)
			y.Node(graph.Node{ID: id, Kind: graph.KindSection, Label: strings.Repeat("Ein Abschnitt mit langem Namen ", 3) + itoa(i), CourseID: 1})
			y.Edge("course:1", id, graph.EdgeContains)
		}
	})
	nodes, edges, _ := s.Snapshot(ctx, 1, false)
	md := string(graph.AsMermaid(nodes, edges))
	for _, block := range strings.Split(md, "```mermaid")[1:] {
		body, _, _ := strings.Cut(block, "```")
		if n := strings.Count(body, "-->"); n > graph.MermaidMaxEdges {
			t.Errorf("a diagram with %d edges", n)
		}
		if len(body) > graph.MermaidMaxChars {
			t.Errorf("a diagram of %d characters", len(body))
		}
	}
	if !strings.Contains(md, "left out") {
		t.Error("a cut diagram does not say so")
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestContextCanceled(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Begin(ctx, 1); err == nil {
		t.Error("Begin with a canceled context")
	}
	if _, err := s.Topics(ctx, 1, 5); err == nil {
		t.Error("Topics with a canceled context")
	}
}

func TestClosedStoreAnswersErrors(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	_ = s.Close()
	calls := map[string]func() error{
		"Begin":     func() error { _, err := s.Begin(ctx, 1); return err },
		"Topics":    func() error { _, err := s.Topics(ctx, 1, 5); return err },
		"Resolve":   func() error { _, err := s.Resolve(ctx, "eigenwerte"); return err },
		"Material":  func() error { _, err := s.Material(ctx, "topic:eigenwerte", 5); return err },
		"Overlap":   func() error { _, err := s.Overlap(ctx, nil, 5); return err },
		"Practice":  func() error { _, err := s.Practice(ctx, 1, 0, 5); return err },
		"Neighbors": func() error { _, _, err := s.Neighbors(ctx, "course:1", 5, nil); return err },
		"Search":    func() error { _, err := s.Search(ctx, "x y", 5); return err },
		"Stats":     func() error { _, err := s.Stats(ctx); return err },
		"Snapshot":  func() error { _, _, err := s.Snapshot(ctx, 0, false); return err },
		"Snapshot1": func() error { _, _, err := s.Snapshot(ctx, 1, true); return err },
		"AddTopic":  func() error { _, _, err := s.AddTopic(ctx, "Spektralsatz", 1); return err },
		"Link":      func() error { _, err := s.Link(ctx, "a", "b", graph.EdgeCovers, 1, "", 1); return err },
		"Unlink":    func() error { _, err := s.Unlink(ctx, "a", "b", graph.EdgeCovers); return err },
		"AddAlias":  func() error { return s.AddAlias(ctx, "x", "topic:x", "en") },
		"Courses":   func() error { _, err := s.Courses(ctx); return err },
		"Get":       func() error { _, err := s.Get(ctx, "course:1"); return err },
	}
	for name, f := range calls {
		if err := f(); err == nil || errors.Is(err, graph.ErrNoNode) {
			t.Errorf("%s on a closed store: %v", name, err)
		}
	}
}

func TestSyncErrorRollsBack(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	y, err := s.Begin(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	y.Node(graph.Node{ID: "course:9", Kind: graph.KindCourse, Label: "Nine", CourseID: 9})
	// An edge to a node that does not exist breaks the foreign key.
	y.Edge("course:9", "section:none", graph.EdgeContains)
	y.Node(graph.Node{ID: "section:9", Kind: graph.KindSection, Label: "Later", CourseID: 9})
	y.KeepKind(9, graph.KindDeadline)
	if id := y.Topic("Eigenwerte"); id != "" {
		t.Errorf("a topic after an error: %q", id)
	}
	if _, err := y.Commit(); err == nil {
		t.Fatal("Commit after an error")
	}
	if st, _ := s.Stats(ctx); len(st.Nodes) != 0 {
		t.Errorf("a failed sync wrote: %+v", st)
	}
	if _, err := s.Get(ctx, "course:9"); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("Get of a missing node: %v", err)
	}
	if err := s.AddAlias(ctx, "  ", "topic:x", "de"); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("alias of a missing topic: %v", err)
	}
	if _, err := s.Material(ctx, "topic:none", 5); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("material of a missing topic: %v", err)
	}
	if found, err := s.Resolve(ctx, " - "); err != nil || found != nil {
		t.Errorf("Resolve of no word: %v %v", found, err)
	}
	if _, err := s.Link(ctx, "nope", "topic:x", graph.EdgeCovers, 1, "", 1); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("link from a missing node: %v", err)
	}
}
