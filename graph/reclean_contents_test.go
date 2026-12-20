// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"fmt"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// TestRecleanReadsAFilesHeadingsTogether pins that Reclean gives a file's
// stored headings their topics as HeadingTopics reads them, all of the
// file in outline order: a table of contents ("Bäume 17", "Graphen 23",
// "Hashing 40") loses its page numbers. Read one by one, each heading
// would keep its number and the old topics "baeume 17" and so on would
// stay.
func TestRecleanReadsAFilesHeadingsTogether(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, func(y *graph.Sync) {
		for i, title := range []string{"Bäume 17", "Graphen 23", "Hashing 40"} {
			hid := fmt.Sprintf("heading:file:100/blatt2.pdf#%d", i+2)
			y.Node(graph.Node{ID: hid, Kind: graph.KindHeading, Label: title, CourseID: 1})
			y.Edge("file:100/blatt2.pdf", hid, graph.EdgeContains)
			key := fold(title)
			y.Node(graph.Node{ID: graph.TopicID(key), Kind: graph.KindTopic, Label: title, Norm: key, Source: graph.SourceDerived})
			y.Edge(hid, graph.TopicID(key), graph.EdgeCovers)
		}
	})
	if err := s.SetMeta(ctx, graph.MetaRules, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reclean(ctx, 2000); err != nil {
		t.Fatal(err)
	}
	// The live keys go through the alias list ("Hashing" has one).
	for _, name := range []string{"Bäume", "Graphen", "Hashing"} {
		key, _, ok := s.TopicKey(ctx, name)
		if it, err := s.Get(ctx, graph.TopicID(key)); !ok || err != nil || it.Stale {
			t.Errorf("topic of %q = %+v %v, want live", name, it, err)
		}
	}
	for _, key := range []string{"baeume 17", "graphen 23", "hashing 40"} {
		if it, err := s.Get(ctx, graph.TopicID(key)); err != nil || !it.Stale {
			t.Errorf("topic %q = %+v %v, want stale", key, it, err)
		}
	}
}
