// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"fmt"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// seedNoise writes what an older server derived: topics of slide
// structure and a title with a dangling "&", from headings of an
// unchanged file, and the agent's task, task type and links.
func seedNoise(t *testing.T, s *graph.Store) {
	t.Helper()
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		for i, h := range []struct{ title, key string }{
			{"Table of Content", "table of content"}, {"Foliennummer 1", "foliennummer 1"}, {"Example continued", "example continued"},
			{"Normalverteilung &", "normalverteilung"}, {"TOC", "toc"},
		} {
			hid := fmt.Sprintf("heading:file:100/blatt2.pdf#%d", i+2)
			y.Node(graph.Node{ID: hid, Kind: graph.KindHeading, Label: h.title, CourseID: 1})
			y.Edge("file:100/blatt2.pdf", hid, graph.EdgeContains)
			y.Node(graph.Node{ID: graph.TopicID(h.key), Kind: graph.KindTopic, Label: h.title, Norm: h.key, Source: graph.SourceDerived})
			y.Edge(hid, graph.TopicID(h.key), graph.EdgeCovers)
		}
	})
	// The agent's link keeps "TOC" (the agent decided it is a topic).
	if _, err := s.Link(ctx, "cm:100", graph.TopicID("toc"), graph.EdgeCovers, 1, "", 1001); err != nil {
		t.Fatal(err)
	}
	ty, _, err := s.AddTaskType(ctx, "Eigenwerte berechnen", 1001)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.AddTask(ctx, "file:100/blatt2.pdf", "Aufgabe 1", graph.TaskInfo{Points: 4}, 1001)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link(ctx, task.ID, ty, graph.EdgeOfType, 1, "", 1001); err != nil {
		t.Fatal(err)
	}
}

// A graph made under older rules is cleaned once on the next sync: its
// derived topics go through the current filter again (no file is read
// again); the agent's nodes and links stay; the rules version is kept.
func TestRecleanAfterRulesChange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, version string
		recleaned     int
		live          []string
		stale         []string
	}{
		{"older rules", "1", 4, []string{"topic:toc", "topic:normalverteilung", "topic:eigenwerte", "task_type:eigenwerte berechnen"},
			[]string{"topic:table of content", "topic:foliennummer 1", "topic:example continued"}},
		{"no version yet", "", 4, []string{"topic:normalverteilung"}, []string{"topic:table of content"}},
		{"current rules", graph.RulesVersion, 0, []string{"topic:table of content", "topic:foliennummer 1", "topic:example continued"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, _ := open(t)
			ctx := t.Context()
			seedNoise(t, s)
			if err := s.SetMeta(ctx, graph.MetaRules, tc.version); err != nil {
				t.Fatal(err)
			}
			n, err := s.Reclean(ctx, 2000)
			if err != nil || n != tc.recleaned {
				t.Fatalf("Reclean = %d %v, want %d", n, err, tc.recleaned)
			}
			for _, id := range tc.live {
				if it, err := s.Get(ctx, id); err != nil || it.Stale {
					t.Errorf("%s = %+v %v, want live", id, it, err)
				}
			}
			for _, id := range tc.stale {
				if it, err := s.Get(ctx, id); err != nil || !it.Stale {
					t.Errorf("%s = %+v %v, want stale", id, it, err)
				}
			}
			if v, err := s.Meta(ctx, graph.MetaRules); err != nil || v != graph.RulesVersion {
				t.Errorf("rules version = %q %v, want %q", v, err, graph.RulesVersion)
			}
			if n, err := s.Reclean(ctx, 3000); err != nil || n != 0 {
				t.Errorf("second Reclean = %d %v, want 0", n, err)
			}
		})
	}
}

// The cleaned graph answers without the noise; a topic keeps its key and
// gets the trimmed name; the agent's task keeps its type.
func TestRecleanKeepsAgentWork(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seedNoise(t, s)
	if err := s.SetMeta(ctx, graph.MetaRules, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reclean(ctx, 2000); err != nil {
		t.Fatal(err)
	}
	if it, err := s.Get(ctx, "topic:normalverteilung"); err != nil || it.Label != "Normalverteilung" {
		t.Errorf("topic = %+v %v, want label Normalverteilung", it, err)
	}
	topics, err := s.Topics(ctx, 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range topics {
		if it.ID == "topic:table of content" || it.ID == "topic:foliennummer 1" || it.ID == "topic:example continued" {
			t.Errorf("topics still list %s", it.ID)
		}
	}
	tt, err := s.TaskTypes(ctx, []int64{1}, 10, false)
	if types := tt.Courses[0].Types; err != nil || len(types) != 1 || types[0].Tasks != 1 {
		t.Errorf("task types = %+v %v, want one with one task", tt, err)
	}
}

// Reclean on a closed file fails and changes nothing.
func TestRecleanFailsOnClosedFile(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	_ = s.Close()
	if n, err := s.Reclean(t.Context(), 1); err == nil || n != 0 {
		t.Errorf("Reclean = %d %v, want an error", n, err)
	}
}
