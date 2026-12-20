// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// TestFigureOnTheLastPage pins the page bound as inclusive: a figure on
// page MaxFigurePage is saved (only the page after it is refused).
func TestFigureOnTheLastPage(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	f := graph.FigureInfo{Page: graph.MaxFigurePage, Kind: graph.FigureGraph, Text: "x", Source: figSource}
	if _, _, err := s.AddFigure(t.Context(), figFile, f, 1100); err != nil {
		t.Errorf("a figure on page %d: %v", graph.MaxFigurePage, err)
	}
}

// TestFigureAdoptTakesWhatIsKnown pins that FigureAdopt gives a bare
// figure the half of the version it knows: a SHA-256 without a Moodle
// time, or a time without a SHA-256. Either one lets a later change of
// the file mark the figure stale, so neither may be dropped.
func TestFigureAdoptTakesWhatIsKnown(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	ctx := t.Context()
	bySHA, _ := addFigure(t, s, graph.FigureInfo{Page: 1, Kind: graph.FigurePlot, Text: "x", Source: figSource}, 1100)
	if err := s.FigureAdopt(ctx, figSource, "bb", 0); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.GetFigure(ctx, bySHA); f.SHA256 != "bb" || f.Modified != 0 {
		t.Errorf("adopted with a SHA-256 only: %+v", f)
	}
	byTime, _ := addFigure(t, s, graph.FigureInfo{Page: 2, Kind: graph.FigurePlot, Text: "y", Source: figSource}, 1100)
	if err := s.FigureAdopt(ctx, figSource, "", 9); err != nil {
		t.Fatal(err)
	}
	if f, _ := s.GetFigure(ctx, byTime); f.SHA256 != "" || f.Modified != 9 {
		t.Errorf("adopted with a time only: %+v", f)
	}
	if f, _ := s.GetFigure(ctx, bySHA); f.SHA256 != "bb" || f.Modified != 0 {
		t.Errorf("an adopted figure changed: %+v", f)
	}
}

// TestFileModifiedZeroIsUnknown pins that a sync which does not know a
// file's Moodle time (0) leaves its figures fresh: an unknown time is no
// evidence the file changed, and marking them stale would hide the
// agent's descriptions from the export's live view.
func TestFileModifiedZeroIsUnknown(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	id, _ := addFigure(t, s, graph.FigureInfo{Page: 1, Kind: graph.FigurePlot, Text: "a", Source: figSource, Modified: 5}, 1100)
	seed(t, s, 2000, func(y *graph.Sync) { y.FileModified(figFile, 0) })
	if f, err := s.GetFigure(t.Context(), id); err != nil || f.Stale {
		t.Errorf("after a sync without the file's time: %+v %v", f, err)
	}
}
