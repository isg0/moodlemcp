// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// TestSyncMarksStaleWithTheClockStandingStill pins that a second sync at
// the same time as the first still marks what it no longer sees as stale
// (a sync's time is after every earlier one), and that Stats counts
// exactly those stale nodes: the agent reports them as gone from
// Moodle.
func TestSyncMarksStaleWithTheClockStandingStill(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	y, err := s.Begin(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	y.Node(graph.Node{ID: "course:1", Kind: graph.KindCourse, Label: "Lineare Algebra I", CourseID: 1})
	y.EndCourse(1)
	c, err := y.Commit()
	if err != nil {
		t.Fatal(err)
	}
	nodes, _, err := s.Snapshot(ctx, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	stale := 0
	for _, n := range nodes {
		if n.Stale {
			stale++
		}
		if n.ID == "section:10" && !n.Stale {
			t.Error("a section the second sync omitted is not stale")
		}
	}
	if stale == 0 || c.Stale == 0 {
		t.Fatalf("nothing stale: %d nodes, counts %+v", stale, c)
	}
	st, err := s.Stats(ctx)
	if err != nil || st.Stale != stale {
		t.Errorf("Stats().Stale = %d, %v; want %d", st.Stale, err, stale)
	}
}
