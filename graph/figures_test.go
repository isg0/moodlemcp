// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/graph"
)

const (
	figFile   = "file:100/blatt2.pdf"
	figSource = "/811/mod_resource/content/1/blatt2.pdf"
)

func addFigure(t *testing.T, s *graph.Store, f graph.FigureInfo, now int64) (string, bool) {
	t.Helper()
	id, replaced, err := s.AddFigure(t.Context(), figFile, f, now)
	if err != nil {
		t.Fatal(err)
	}
	return id, replaced
}

func TestFigureReplaceAndValidate(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	ctx := t.Context()
	f := graph.FigureInfo{Page: 3, Kind: graph.FigureGraph, Text: "Knoten A, B, C\r\nKanten: A->B, B->C", Source: figSource, SHA256: "aa"}
	id, replaced := addFigure(t, s, f, 1100)
	if replaced || id != graph.FigureID(figFile, 3, graph.FigureGraph) {
		t.Fatalf("first write: %s replaced %v", id, replaced)
	}
	f.Text = "Knoten A, B\nKante A->B"
	if id2, replaced := addFigure(t, s, f, 1200); id2 != id || !replaced {
		t.Fatalf("second write: %s replaced %v", id2, replaced)
	}
	// Another kind on the same page is another figure.
	other, _ := addFigure(t, s, graph.FigureInfo{Page: 3, Kind: graph.FigureFormula, Text: "$x^2$", Source: figSource}, 1200)
	figs, err := s.Figures(ctx, figSource)
	if err != nil || len(figs) != 2 || figs[0].Kind != graph.FigureFormula || figs[1].ID != id || figs[1].Text != "Knoten A, B\nKante A->B" ||
		figs[1].FileID != figFile || figs[1].Page != 3 {
		t.Fatalf("figures %+v %v", figs, err)
	}
	if byFile, _ := s.FileFigures(ctx, figFile); len(byFile) != 2 || other == id {
		t.Errorf("file figures %+v", byFile)
	}
	it, err := s.Get(ctx, id)
	if err != nil || it.Kind != graph.KindFigure || it.Source != graph.SourceAgent || it.In != "blatt2.pdf" ||
		!strings.HasPrefix(it.Label, "Figure (graph), page 3: Knoten A, B") {
		t.Errorf("node %+v %v", it, err)
	}
	for _, c := range []struct {
		file string
		f    graph.FigureInfo
		want error
	}{
		{figFile, graph.FigureInfo{Page: 0, Kind: graph.FigureGraph, Text: "x"}, graph.ErrFigurePage},
		{figFile, graph.FigureInfo{Page: graph.MaxFigurePage + 1, Kind: graph.FigureGraph, Text: "x"}, graph.ErrFigurePage},
		{figFile, graph.FigureInfo{Page: 1, Kind: "covers", Text: "x"}, graph.ErrFigureKind},
		{figFile, graph.FigureInfo{Page: 1, Kind: graph.FigureTable, Text: "  \n "}, graph.ErrFigureText},
		{figFile, graph.FigureInfo{Page: 1, Kind: graph.FigureTable, Text: strings.Repeat("x", graph.MaxFigureBytes+1)}, graph.ErrFigureText},
		{figFile, graph.FigureInfo{Page: 1, Kind: graph.FigureTable, Text: "bad \xff"}, graph.ErrFigureText},
		{"section:10", graph.FigureInfo{Page: 1, Kind: graph.FigureTable, Text: "x"}, graph.ErrFigureFile},
		{"file:none", graph.FigureInfo{Page: 1, Kind: graph.FigureTable, Text: "x"}, graph.ErrNoNode},
	} {
		if _, _, err := s.AddFigure(ctx, c.file, c.f, 1300); !errors.Is(err, c.want) {
			t.Errorf("%s %+v: %v, want %v", c.file, c.f.Kind, err, c.want)
		}
	}
	// The text at the cap is taken.
	if _, _, err := s.AddFigure(ctx, figFile, graph.FigureInfo{Page: 9, Kind: graph.FigureTable, Text: strings.Repeat("x", graph.MaxFigureBytes)},
		1300); err != nil {
		t.Errorf("text at the cap: %v", err)
	}
	if _, err := s.GetFigure(ctx, "section:10"); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("a section as a figure: %v", err)
	}
}

func TestFigureSearchAndRemove(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	ctx := t.Context()
	text := strings.Repeat("Vorwort ", 40) + "Zustandsautomat mit Übergängen q0 -> q1"
	id, _ := addFigure(t, s, graph.FigureInfo{Page: 2, Kind: graph.FigureDiagram, Text: text, Source: figSource}, 1100)
	// A word far past the label's cap is found: the index holds the whole
	// text.
	hits, err := s.Search(ctx, "zustandsautomat uebergaengen", 10)
	if err != nil || len(hits) != 1 || hits[0].ID != id || hits[0].Kind != graph.KindFigure {
		t.Fatalf("hits %+v %v", hits, err)
	}
	// Replaced: the old words leave the index.
	addFigure(t, s, graph.FigureInfo{Page: 2, Kind: graph.FigureDiagram, Text: "Kellerautomat", Source: figSource}, 1200)
	if hits, _ := s.Search(ctx, "zustandsautomat", 10); len(hits) != 0 {
		t.Errorf("old text still found: %+v", hits)
	}
	if removed, links, err := s.Remove(ctx, id); !removed || links != 1 || err != nil {
		t.Fatalf("remove: %v %d %v", removed, links, err)
	}
	if hits, _ := s.Search(ctx, "kellerautomat", 10); len(hits) != 0 {
		t.Errorf("a removed figure is found: %+v", hits)
	}
	if figs, _ := s.Figures(ctx, figSource); len(figs) != 0 {
		t.Errorf("figures after remove: %+v", figs)
	}
	if figs, _ := s.Figures(ctx, ""); figs != nil {
		t.Errorf("figures of no source: %+v", figs)
	}
}

func TestFigureStaleWhenTheFileChanges(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	ctx := t.Context()
	known, _ := addFigure(t, s, graph.FigureInfo{Page: 1, Kind: graph.FigurePlot, Text: "a", Source: figSource, SHA256: "aa", Modified: 5}, 1100)
	byTime, _ := addFigure(t, s, graph.FigureInfo{Page: 2, Kind: graph.FigurePlot, Text: "b", Source: figSource, Modified: 5}, 1100)
	blind, _ := addFigure(t, s, graph.FigureInfo{Page: 3, Kind: graph.FigurePlot, Text: "c", Source: figSource}, 1100)
	stale := func() map[string]bool {
		m := map[string]bool{}
		figs, err := s.Figures(ctx, figSource)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range figs {
			m[f.ID] = f.Stale
		}
		return m
	}
	// The download holds the version described: nothing is stale; the
	// figure described at that time takes the SHA-256.
	if err := s.FigureVersion(ctx, figSource, "aa", 5); err != nil {
		t.Fatal(err)
	}
	if m := stale(); m[known] || m[byTime] || m[blind] {
		t.Fatalf("same version: %v", m)
	}
	if f, _ := s.GetFigure(ctx, byTime); f.SHA256 != "aa" {
		t.Errorf("the figure of that time did not take the SHA-256: %+v", f)
	}
	// Another version: the two that know theirs turn stale, the blind one
	// stays as it is (nothing tells).
	if err := s.FigureVersion(ctx, figSource, "bb", 6); err != nil {
		t.Fatal(err)
	}
	if m := stale(); !m[known] || !m[byTime] || m[blind] {
		t.Fatalf("new version: %v", m)
	}
	// Stale, never deleted; the same bytes again take the mark back.
	if err := s.FigureVersion(ctx, figSource, "aa", 7); err != nil {
		t.Fatal(err)
	}
	if m := stale(); m[known] || m[byTime] {
		t.Fatalf("old bytes again: %v", m)
	}
	// A figure without a SHA-256 described at another time turns stale.
	if _, _, err := s.AddFigure(ctx, figFile, graph.FigureInfo{Page: 4, Kind: graph.FigurePlot, Text: "d", Source: figSource, Modified: 3}, 1100); err != nil {
		t.Fatal(err)
	}
	if err := s.FigureVersion(ctx, figSource, "aa", 7); err != nil {
		t.Fatal(err)
	}
	if m := stale(); !m[graph.FigureID(figFile, 4, graph.FigurePlot)] {
		t.Errorf("described at another time: %v", m)
	}
	// Nothing known of the download: nothing changes.
	if err := s.FigureVersion(ctx, figSource, "", 7); err != nil {
		t.Fatal(err)
	}
	// A sync that sees another time of the file marks its figures stale;
	// the same time leaves them.
	seed(t, s, 2000, func(y *graph.Sync) { y.FileModified(figFile, 7) })
	if m := stale(); m[known] || m[byTime] {
		t.Fatalf("a sync of the same time: %v", m)
	}
	seed(t, s, 3000, func(y *graph.Sync) { y.FileModified(figFile, 8); y.FileModified(figFile, 0) })
	if m := stale(); !m[known] || !m[byTime] || m[blind] {
		t.Fatalf("a sync of another time: %v", m)
	}
	// Written again, a figure is fresh.
	if _, replaced := addFigure(t, s, graph.FigureInfo{Page: 1, Kind: graph.FigurePlot, Text: "a2", Source: figSource, SHA256: "cc"}, 3100); !replaced {
		t.Error("not replaced")
	}
	if m := stale(); m[known] {
		t.Errorf("written again, still stale: %v", m)
	}
	// A stale figure stays in the export without includeStale, marked.
	nodes, _, err := s.Snapshot(ctx, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range nodes {
		found = found || n.ID == byTime && n.Stale
	}
	if !found {
		t.Error("the stale figure left the export")
	}
}

func TestFigureExport(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	ctx := t.Context()
	text := "```mermaid\ngraph LR; A-->B\n```\n<script>x</script> $\\sum_i a_i$"
	addFigure(t, s, graph.FigureInfo{Page: 4, Kind: graph.FigureDiagram, Text: text, Source: figSource, SHA256: "aa"}, 1100)
	addFigure(t, s, graph.FigureInfo{Page: 2, Kind: graph.FigureTable, Text: "| a | b |", Source: figSource, SHA256: "aa"}, 1100)
	if err := s.FigureVersion(ctx, figSource, "bb", 9); err != nil {
		t.Fatal(err)
	}
	nodes, edges, err := s.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	var file, fig string
	for _, n := range graph.AsObsidian(nodes, edges, time.UTC) {
		switch {
		case strings.HasPrefix(n.Path, "file/blatt2.pdf"):
			file = string(n.Data)
		case strings.HasPrefix(n.Path, "figure/") && strings.Contains(string(n.Data), "mermaid"):
			fig = string(n.Data)
		}
	}
	// On the file's note, by page, each text in a fence longer than its
	// own backtick runs: Obsidian shows it as text, never runs it.
	i2, i4 := strings.Index(file, "### Page 2, table"), strings.Index(file, "### Page 4, diagram")
	if i2 < 0 || i4 < i2 || !strings.Contains(file, "\n````text\n"+text+"\n````\n") || !strings.Contains(file, "The file changed since (stale)") {
		t.Errorf("file note:\n%s", file)
	}
	if !strings.Contains(fig, "````text\n") || !strings.Contains(fig, "kind: figure") {
		t.Errorf("figure note:\n%s", fig)
	}
	// Figure notes are named by file, page and kind, not by the cut text.
	var paths []string
	for _, n := range graph.AsObsidian(nodes, edges, time.UTC) {
		if strings.HasPrefix(n.Path, "figure/") {
			paths = append(paths, n.Path)
		}
	}
	slices.Sort(paths)
	if want := []string{"figure/blatt2.pdf page 2 table.md", "figure/blatt2.pdf page 4 diagram.md"}; !slices.Equal(paths, want) {
		t.Errorf("figure notes %q, want %q", paths, want)
	}
	// Mermaid draws a figure as its activity, never as a node of its own.
	if m := string(graph.AsMermaid(nodes, edges)); strings.Contains(m, "Figure (") {
		t.Errorf("mermaid draws the figure:\n%s", m)
	}
}

// Figure note names stay the same when the text changes, are safe file
// names, and two files of one name (in two courses) keep their figure
// notes apart.
func TestFigureNoteNames(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "file:200/blatt2.pdf", Kind: graph.KindFile, Label: "blatt2.pdf", CourseID: 2})
		y.Edge("course:2", "file:200/blatt2.pdf", graph.EdgeContains)
		y.Node(graph.Node{ID: "file:100/a|b#c.pdf", Kind: graph.KindFile, Label: "a|b#c?.pdf", CourseID: 1})
		y.Edge("cm:100", "file:100/a|b#c.pdf", graph.EdgeContains)
	})
	names := func() []string {
		t.Helper()
		nodes, edges, err := s.Snapshot(ctx, 0, false)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range graph.AsObsidian(nodes, edges, time.UTC) {
			if strings.HasPrefix(n.Path, "figure/") {
				out = append(out, n.Path)
			}
		}
		slices.Sort(out)
		return out
	}
	for _, f := range []struct {
		file, text string
	}{{figFile, "edges 1-2, 1-3, 2-. H (directed,"}, {"file:200/blatt2.pdf", "another"}, {"file:100/a|b#c.pdf", "x"}} {
		if _, _, err := s.AddFigure(ctx, f.file, graph.FigureInfo{Page: 4, Kind: graph.FigureGraph, Text: f.text}, 1100); err != nil {
			t.Fatal(err)
		}
	}
	first := names()
	if len(first) != 3 || !strings.HasPrefix(first[1], "figure/blatt2.pdf page 4 graph") ||
		!strings.HasPrefix(first[2], "figure/blatt2.pdf page 4 graph") || first[1] == first[2] {
		t.Fatalf("names %q", first)
	}
	for _, p := range first {
		if strings.ContainsAny(strings.TrimPrefix(p, "figure/"), `|#^[]?:*<>"\/`) {
			t.Errorf("unsafe name %q", p)
		}
	}
	if _, _, err := s.AddFigure(ctx, figFile, graph.FigureInfo{Page: 4, Kind: graph.FigureGraph, Text: "quite another text now"}, 1200); err != nil {
		t.Fatal(err)
	}
	if again := names(); !slices.Equal(again, first) {
		t.Errorf("names changed with the text: %q, then %q", first, again)
	}
}

// FigureAdopt versions only the figures saved without any version, and
// nothing without a version to give.
func TestFigureAdopt(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	ctx := t.Context()
	bare, _ := addFigure(t, s, graph.FigureInfo{Page: 1, Kind: graph.FigurePlot, Text: "x", Source: figSource}, 1100)
	known, _ := addFigure(t, s, graph.FigureInfo{Page: 2, Kind: graph.FigurePlot, Text: "y", Source: figSource, SHA256: "aa", Modified: 5}, 1100)
	for _, c := range []struct {
		source, sha string
		modified    int64
	}{{"", "bb", 9}, {figSource, "", 0}, {"/other.pdf", "bb", 9}} {
		if err := s.FigureAdopt(ctx, c.source, c.sha, c.modified); err != nil {
			t.Fatal(err)
		}
	}
	if f, _ := s.GetFigure(ctx, bare); f.SHA256 != "" || f.Modified != 0 {
		t.Fatalf("versioned without a version to give: %+v", f)
	}
	if err := s.FigureAdopt(ctx, figSource, "bb", 9); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.GetFigure(ctx, bare); f.SHA256 != "bb" || f.Modified != 9 || f.Stale {
		t.Errorf("bare figure: %+v", f)
	}
	if f, _ := s.GetFigure(ctx, known); f.SHA256 != "aa" || f.Modified != 5 {
		t.Errorf("a versioned figure changed: %+v", f)
	}
	// Then a new version of the file marks it stale.
	if err := s.FigureVersion(ctx, figSource, "cc", 10); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.GetFigure(ctx, bare); !f.Stale {
		t.Errorf("not stale after a change: %+v", f)
	}
}
