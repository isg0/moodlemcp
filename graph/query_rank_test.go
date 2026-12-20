// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// TestOverlapRanksByCourseCountNotID pins Overlap's order: the topic
// three courses share comes before the one two share, even though its id
// sorts later and the query reads it later. With a limit, the most
// shared topic is the one the agent keeps.
func TestOverlapRanksByCourseCountNotID(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	if _, err := s.Write(ctx, 1000, func(y *graph.Sync) {
		for c := int64(1); c <= 3; c++ {
			cs := strconv.FormatInt(c, 10)
			y.Node(graph.Node{ID: "course:" + cs, Kind: graph.KindCourse, Label: "Course " + cs, CourseID: c})
			topics := []string{"Zahlentheorie"}
			if c < 3 {
				topics = append(topics, "Kombinatorik")
			}
			for i, name := range topics {
				id := "section:" + cs + strconv.Itoa(i)
				y.Node(graph.Node{ID: id, Kind: graph.KindSection, Label: name, CourseID: c})
				y.Edge("course:"+cs, id, graph.EdgeContains)
				y.Edge(id, y.Topic(name), graph.EdgeCovers)
			}
			y.EndCourse(c)
		}
	}); err != nil {
		t.Fatal(err)
	}
	over, err := s.Overlap(ctx, nil, 20)
	if err != nil || len(over) != 2 {
		t.Fatalf("overlap = %+v, %v", over, err)
	}
	if over[0].Topic.ID != "topic:zahlentheorie" || len(over[0].Courses) != 3 || over[1].Topic.ID != "topic:kombinatorik" {
		t.Errorf("overlap order: %s %v, %s %v", over[0].Topic.ID, over[0].Courses, over[1].Topic.ID, over[1].Courses)
	}
}

// TestPracticeListsPrerequisites pins that each topic to practice names
// what to learn first (prerequisite_of links into it): that is what the
// agent tells a student to revise before the topic itself.
func TestPracticeListsPrerequisites(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	seed(t, s, 1000, nil)
	pre, _, err := s.AddTopic(ctx, "Determinanten", 1100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link(ctx, pre, "topic:eigenwerte", graph.EdgePrereq, 1, "", 1100); err != nil {
		t.Fatal(err)
	}
	p, err := s.Practice(ctx, 1, 1000, 20)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Topics, func(pt graph.PracticeTopic) bool { return pt.Topic.ID == "topic:eigenwerte" })
	if i < 0 {
		t.Fatalf("eigenwerte is not to practice: %+v", p.Topics)
	}
	if got := p.Topics[i].Prerequisites; len(got) != 1 || got[0].ID != pre {
		t.Errorf("prerequisites of eigenwerte: %+v", got)
	}
}

// TestNeighborsOutBeforeIn pins the group order of Neighbors: what a node
// links to (its contents, its topics) comes before what links to it, so
// a cut answer keeps the node's own contents.
func TestNeighborsOutBeforeIn(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	seed(t, s, 1000, nil)
	_, groups, err := s.Neighbors(t.Context(), "section:10", 50, nil)
	if err != nil || len(groups) < 2 {
		t.Fatalf("neighbors = %+v %v", groups, err)
	}
	if first, last := groups[0], groups[len(groups)-1]; first.Dir != "out" || last.Dir != "in" || last.Links[0].Node.ID != "course:1" {
		t.Errorf("groups run %s .. %s, want out .. in", first.Dir, last.Dir)
	}
}
