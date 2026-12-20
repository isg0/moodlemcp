// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Only a deadline carries a time: the node asked about, its links and
// the search hits of other kinds answer none.
func TestGraphQueryTimesOnlyOnDeadlines(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13,"outlines":false}`)
	check := func(where string, n map[string]any) {
		t.Helper()
		if _, has := n["due"]; has != (n["kind"] == "deadline") {
			t.Errorf("%s: %v", where, n)
		}
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"cm:601"}`)
	check("node", obj(q["node"]))
	deadlines := 0
	for _, g := range list(q["links"]) {
		for _, l := range list(obj(g)["links"]) {
			n := obj(obj(l)["node"])
			check("link", n)
			if n["kind"] == "deadline" {
				deadlines++
			}
		}
	}
	if deadlines != 1 {
		t.Errorf("the assignment links %d deadlines: %v", deadlines, q["links"])
	}
	hits := list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"Woche"}`)["hits"])
	if len(hits) == 0 {
		t.Fatal("no hits")
	}
	for _, h := range hits {
		check("hit", obj(h))
	}
}

// overlapTopics are topic names two courses share in the overlap test.
var overlapTopics = []string{"Aussagenlogik", "Praedikatenlogik", "Mengenlehre", "Relationen", "Funktionen", "Induktion", "Rekursion",
	"Graphen", "Baeume", "Sortieren", "Hashing", "Komplexitaet", "Automaten", "Grammatiken", "Turingmaschinen", "Entscheidbarkeit",
	"Kombinatorik", "Wahrscheinlichkeit", "Zahlentheorie", "Gruppen", "Ringe", "Koerper", "Vektorraeume", "Matrizen", "Determinanten",
	"Eigenwerte", "Normalformen", "Transaktionen", "Indexstrukturen", "Heuristiken"}

// The overlap of two courses that share 30 topics lists all 30 when the
// limit allows, and no more than the limit when it is smaller.
func TestGraphOverlapOfManyTopics(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	e.f.Lock(func() {
		for _, course := range []int64{testmoodle.CourseAlgo, testmoodle.CourseDB} {
			var secs []map[string]any
			for i, name := range overlapTopics {
				secs = append(secs, map[string]any{"id": course*100 + int64(i), "name": name, "section": i + 1, "modules": []map[string]any{}})
			}
			e.f.Contents[course] = secs
		}
	})
	graphCall(t, e, tools.ToolGraphSync, `{"term":"all","outlines":false}`)
	if n := len(list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"overlap","limit":100}`)["overlap"])); n != len(overlapTopics) {
		t.Errorf("%d shared topics, want %d", n, len(overlapTopics))
	}
	if n := len(list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"overlap","limit":2}`)["overlap"])); n != 2 {
		t.Errorf("limit 2: %d shared topics", n)
	}
}

// A task the agent wrote in a course the policy does not allow cannot
// be removed: it is answered as missing and stays in the graph.
func TestGraphRemoveOutsideThePolicyKeepsTheTask(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"task","from":"file:902/blatt1.md","label":"Aufgabe 1"}]}`)
	task := obj(list(w["results"])[0])["id"].(string)
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	w = graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"remove","from":"`+task+`"}]}`)
	if r := obj(list(w["results"])[0]); r["ok"] != false || r["removed"] == true {
		t.Errorf("remove outside the policy: %v", r)
	}
	e.pol.Courses = nil
	if n := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+task+`"}`); obj(n["node"])["id"] != task {
		t.Errorf("the task is gone: %v", n)
	}
}
