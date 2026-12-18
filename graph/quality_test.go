// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/graph"
)

// Derived topics leave out what names no topic: code, whole sentences,
// subtask lines, point labels, slide titles and words of the lecture's
// course of time.
func TestTopicKeysSkipNoise(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, noise := range []string{
		"pred([_|T], N)", "nachkomme(X, Y) :- kind(X, Y)", "x = y + 1", "for (i = 0; i < n; i++) {",
		"(a) Nehmen Sie an, dass die Relation R gegeben ist", "a) Zeigen Sie die Aussage",
		"Was ist eine Normalform?", "Beweisen Sie, dass jeder Graph einen Baum enthält und dieser eindeutig ist",
		"Aufgabe 1 (3 Punkte)", "(3 Punkte)", "(10 points)", "Slide 1", "Folie 12", "Seite 3", "Page 4",
		"Heute", "Letztes Mal", "Today", "Last time",
	} {
		if key, label, ok := s.TopicKey(ctx, noise); ok {
			t.Errorf("TopicKey(%q) = %q (%q), want no topic", noise, key, label)
		}
	}
	for _, tc := range []struct{ in, label string }{
		{"Aufgabe 2: Normalformen (4 Punkte)", "Normalformen"},
		{"Relationale Algebra (2 points)", "Relationale Algebra"},
		{"Slide 3: Hashing", "Hashing"},
		{"Folie 7 - Binäre Suchbäume", "Binäre Suchbäume"},
	} {
		if _, label, ok := s.TopicKey(ctx, tc.in); !ok || label != tc.label {
			t.Errorf("TopicKey(%q) = %q %v, want %q", tc.in, label, ok, tc.label)
		}
	}
}

// A sync counts a node as added once, however often it writes it.
func TestSyncCountsEachNodeOnce(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	c := seed(t, s, 1000, func(y *graph.Sync) {
		// The same topic again, from another heading.
		y.Edge("section:10", y.Topic("Eigenwerte"), graph.EdgeCovers)
		y.Node(graph.Node{ID: "course:1", Kind: graph.KindCourse, Label: "Lineare Algebra I", CourseID: 1})
	})
	st, err := s.Stats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, n := range st.Nodes {
		total += n
	}
	if c.Added != total || c.Seen != 0 {
		t.Errorf("added %d, seen %d for %d nodes", c.Added, c.Seen, total)
	}
	c = seed(t, s, 2000, nil)
	if c.Added != 0 || c.Seen != total {
		t.Errorf("second sync: %+v for %d nodes", c, total)
	}
}

// An alias never takes over a name that belongs to another topic: its
// own key or a name of the shipped list.
func TestAliasNeverTakesAnotherTopicsName(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	spec, _, _ := s.AddTopic(ctx, "Spektralsatz", 1)
	for _, term := range []string{"Eigenwerte", "eigenvalues", "Vektorräume"} {
		if err := s.AddAlias(ctx, term, spec, "de"); !errors.Is(err, graph.ErrAliasTaken) {
			t.Errorf("alias %q of another topic: %v", term, err)
		}
	}
	if found, _ := s.Resolve(ctx, "Eigenwerte"); len(found) == 0 || found[0].ID != "topic:eigenwerte" {
		t.Errorf("Eigenwerte resolves to %+v", found)
	}
	// Its own name, and the same alias twice, are fine.
	for _, term := range []string{"Spektralsatz", "spectral theorem", "spectral theorem"} {
		if err := s.AddAlias(ctx, term, spec, "en"); err != nil {
			t.Errorf("alias %q: %v", term, err)
		}
	}
	if !strings.Contains(graph.ErrAliasTaken.Error(), "same_topic_as") {
		t.Errorf("the error does not point to same_topic_as: %v", graph.ErrAliasTaken)
	}
}

// The graph keeps the user's time zone of the last sync.
func TestMeta(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	if v, err := s.Meta(ctx, "timezone"); err != nil || v != "" {
		t.Errorf("empty meta = %q %v", v, err)
	}
	if err := s.SetMeta(ctx, "timezone", "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Meta(ctx, "timezone"); v != "Europe/Berlin" {
		t.Errorf("meta = %q", v)
	}
	if got := graph.FormatTime(1_800_000_000, time.UTC); got != "2027-01-15T08:00Z" {
		t.Errorf("FormatTime = %q", got)
	}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone database")
	}
	if got := graph.FormatTime(1_800_000_000, berlin); got != "2027-01-15T09:00+01:00" {
		t.Errorf("FormatTime in Berlin = %q", got)
	}
}

var wikiLink = regexp.MustCompile(`\[\[([^\]]*)\]\]`)

// Every Obsidian link resolves to a note of the vault, no note name has
// a character Obsidian refuses in a link, and Moodle's HTML is text.
func TestObsidianLinksResolve(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		for i, label := range []string{"pred([_|T], N)", "Slide 1", "Slide 1", "SLIDE 1", "C# ^Block", "a|b",
			`<img src="https://x.example/p.png"> Bild`, "[[Fake]] link", "WiSe 2026/27", "skript.pdf"} {
			id := "heading:f#" + itoa(i)
			y.Node(graph.Node{ID: id, Kind: graph.KindHeading, Label: label, CourseID: 1})
			y.Edge("course:1", id, graph.EdgeContains)
		}
		y.Node(graph.Node{ID: "course:3", Kind: graph.KindCourse, Label: "<script>alert(1)</script> Kurs", CourseID: 3})
	})
	nodes, edges, err := s.Snapshot(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		berlin = time.UTC
	}
	notes := graph.AsObsidian(nodes, edges, berlin)
	vault := map[string]bool{}
	for _, n := range notes {
		vault[n.Path] = true
		name := n.Path[strings.LastIndexByte(n.Path, '/')+1:]
		if strings.ContainsAny(name, "[]#^|") {
			t.Errorf("note name %q has a character Obsidian refuses in a link", name)
		}
	}
	links := 0
	for _, n := range notes {
		body := string(n.Data)
		for _, m := range wikiLink.FindAllStringSubmatch(body, -1) {
			links++
			target, _, _ := strings.Cut(m[1], "|")
			if !vault[target] && !vault[target+".md"] {
				t.Errorf("link [[%s]] resolves to no note", m[1])
			}
			if strings.HasSuffix(target, ".pdf") {
				t.Errorf("link [[%s]] would open a PDF, not the note", m[1])
			}
		}
		for _, raw := range []string{"<img", "<script", "[[Fake]]"} {
			if strings.Contains(body, raw) {
				t.Errorf("note %s holds Moodle's %q as markup:\n%s", n.Path, raw, body)
			}
		}
		if strings.Contains(body, "due: ") && !strings.Contains(body, "+01:00") && !strings.Contains(body, "+02:00") && berlin != time.UTC {
			t.Errorf("due not in the user's zone:\n%s", body)
		}
	}
	if links == 0 {
		t.Fatal("no links")
	}
	md := string(graph.AsMermaid(nodes, edges))
	if strings.Contains(md, "<script") {
		t.Errorf("the Mermaid heading holds HTML:\n%s", md)
	}
	if gml := string(graph.AsGraphML(nodes, edges, berlin)); berlin != time.UTC && !strings.Contains(gml, "+01:00") {
		t.Errorf("GraphML due not in the user's zone")
	}
}
