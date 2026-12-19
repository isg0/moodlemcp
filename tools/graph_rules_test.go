// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/graph"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A graph made under older topic rules is cleaned on the next sync,
// though its files did not change: the answer counts what was cleaned,
// the noise is gone, the agent's topic stays; a sync after that cleans
// nothing.
func TestGraphSyncRecleansAfterRulesChange(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if _, ok := v["recleaned"]; ok {
		t.Errorf("first sync recleaned: %v", v)
	}
	graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"topic","label":"Relationenmodell"},
		{"op":"link","from":"cm:901","to":"topic:relationenmodell","kind":"covers"}]}`)
	// What an older server derived from the unchanged slides.
	ctx := t.Context()
	st, err := graph.Open(ctx, filepath.Join(root, "graph", "moodle.db"), strings.ToLower)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write(ctx, testmoodle.Now, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "heading:file:901/folien.md#9", Kind: graph.KindHeading, Label: "Table of Content", CourseID: testmoodle.CourseDB})
		y.Edge("file:901/folien.md", "heading:file:901/folien.md#9", graph.EdgeContains)
		y.Node(graph.Node{ID: "topic:table of content", Kind: graph.KindTopic, Label: "Table of Content", Norm: "table of content",
			Source: graph.SourceDerived})
		y.Edge("heading:file:901/folien.md#9", "topic:table of content", graph.EdgeCovers)
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeta(ctx, graph.MetaRules, "1"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	v = graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if v["recleaned"] != float64(1) || obj(v["outlines"])["unchanged"].(float64) == 0 {
		t.Fatalf("sync after a rules change: %v", v)
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"topics","courseId":13}`)
	ids := map[string]bool{}
	for _, it := range list(q["topics"]) {
		ids[obj(it)["id"].(string)] = true
	}
	if ids["topic:table of content"] || !ids["topic:relationenmodell"] || !ids["topic:selektion"] {
		t.Errorf("topics after the cleaning: %v", ids)
	}
	if v = graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`); v["recleaned"] != nil {
		t.Errorf("a sync under the current rules recleaned: %v", v)
	}
}

// Headings come from the outline rules of the server that read the file:
// a file read under other rules is read again (within the sync's file
// budget) though Moodle did not change it. Its old headings turn stale,
// and a task anchored on one of them moves to the file.
func TestGraphSyncRereadsOutlinesAfterRulesChange(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	ctx := t.Context()
	path := filepath.Join(root, "graph", "moodle.db")
	st, err := graph.Open(ctx, path, strings.ToLower)
	if err != nil {
		t.Fatal(err)
	}
	// A heading an older outline gave the slides.
	old := "heading:file:901/folien.md#9"
	if _, err := st.Write(ctx, testmoodle.Now, func(y *graph.Sync) {
		y.Node(graph.Node{ID: old, Kind: graph.KindHeading, Label: "20 ms", CourseID: testmoodle.CourseDB})
		y.Edge("file:901/folien.md", old, graph.EdgeContains)
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"task","from":"`+old+`","label":"Aufgabe 1"}]}`)
	task := obj(list(w["results"])[0])["id"].(string)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE node SET props = json_set(props, '$.outline', 'old') WHERE kind = 'file'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if o := obj(v["outlines"]); o["reread"] != float64(2) || o["read"] != float64(2) {
		t.Fatalf("outlines after a rules change: %v", o)
	}
	n := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+old+`"}`)
	if obj(n["node"])["stale"] != true {
		t.Errorf("old heading: %v", n["node"])
	}
	n = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+task+`"}`)
	if obj(n["node"])["in"] != "folien.md" {
		t.Errorf("task after its heading went stale: %v", n)
	}
	v = graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if o := obj(v["outlines"]); o["reread"] != nil || o["unchanged"] != float64(2) {
		t.Errorf("sync under the same rules: %v", o)
	}
}

// A file read under the same heading rules but an older text reader
// (a stamp of the rules version alone, as before the reader was part
// of it) is read again once, so a reader fix reaches stored headings;
// the next sync reads nothing again.
func TestGraphSyncRereadsOutlinesAfterReaderChange(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(root, "graph", "moodle.db"))
	if err != nil {
		t.Fatal(err)
	}
	var stamp string
	if err := db.QueryRowContext(ctx, `SELECT json_extract(props, '$.outline') FROM node WHERE kind = 'file' LIMIT 1`).Scan(&stamp); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stamp, graph.RulesVersion+"/md") {
		t.Fatalf("outline stamp %q does not name rules and reader", stamp)
	}
	if _, err := db.ExecContext(ctx, `UPDATE node SET props = json_set(props, '$.outline', ?) WHERE kind = 'file'`, graph.RulesVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if o := obj(v["outlines"]); o["reread"] != float64(2) || o["read"] != float64(2) {
		t.Fatalf("outlines after a reader change: %v", o)
	}
	v = graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if o := obj(v["outlines"]); o["reread"] != nil || o["unchanged"] != float64(2) {
		t.Errorf("sync under the same reader: %v", o)
	}
}

// A file's headings are read together: a table of contents gives its
// topics without the page numbers and slide counters give none, at the
// first sync and when a graph made under older rules is cleaned.
func TestGraphSyncReadsHeadingsTogether(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	manual := "# Overview\n\n## Message Definitions 129\n\n## Building Simulation Programs 213\n\n## Configuring Simulations 221\n\n" +
		"## Folie 3\n\n## Folie 4\n\n## Folie 5\n\n## Java SE 17\n"
	e.f.Lock(func() {
		mods := e.f.Contents[testmoodle.CourseDB][1]["modules"].([]map[string]any)
		e.f.Contents[testmoodle.CourseDB][1]["modules"] = append(mods, map[string]any{"id": 904, "name": "Handbuch", "instance": 904,
			"modname": "resource", "contextid": 914, "contents": []map[string]any{graphFile(e.f, 914, "manual.md", manual, testmoodle.LastWeek)}})
	})
	check := func(when string) {
		t.Helper()
		q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"topics","courseId":13,"limit":100}`)
		ids := map[string]bool{}
		for _, it := range list(q["topics"]) {
			ids[obj(it)["id"].(string)] = true
		}
		for _, want := range []string{"topic:message definitions", "topic:configuring simulations", "topic:java se 17"} {
			if !ids[want] {
				t.Errorf("%s: no %s in %v", when, want, ids)
			}
		}
		for id := range ids {
			if strings.HasSuffix(id, " 129") || strings.HasPrefix(id, "topic:folie") {
				t.Errorf("%s: noise topic %s", when, id)
			}
		}
	}
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	check("first sync")
	// The same graph under older rules: the cleaning reads the stored
	// headings of each file together too.
	ctx := t.Context()
	st, err := graph.Open(ctx, filepath.Join(root, "graph", "moodle.db"), strings.ToLower)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeta(ctx, graph.MetaRules, "1"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	check("after the cleaning")
}
