// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

func TestSidecarFiguresPlacesAndReplaces(t *testing.T) {
	t.Parallel()
	text := "# a.pdf\n\n<!-- page 1 -->\nIntro\n> a quoted line of the file\n\n<!-- page 2 -->\n> Page 2 is mostly a figure: fetch it.\n"
	figs := []graph.Figure{
		{Page: 2, Kind: "plot", Text: "x axis: t\n\ny axis: v", SHA256: "aa"},
		{Page: 2, Kind: "formula", Text: "$v = at$", SHA256: "old"},
		{Page: 9, Kind: "table", Text: "no marker for it"},
		{Page: 1, Kind: "image", Text: "a photo", Stale: true},
	}
	got := sidecarFigures(text, figs, "aa")
	want := "# a.pdf\n\n<!-- page 1 -->\n" +
		"> Figure (image), page 1, described by the assistant for an earlier version of the file (stale); check the page:\n> a photo\n\n" +
		"Intro\n> a quoted line of the file\n\n<!-- page 2 -->\n" +
		"> Figure (plot), page 2, described by the assistant; the page is the source:\n> x axis: t\n>\n> y axis: v\n\n" +
		"> Figure (formula), page 2, described by the assistant for an earlier version of the file (stale); check the page:\n> $v = at$\n\n" +
		"> Page 2 is mostly a figure: fetch it.\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	// Written again with the same figures: the same text; with none: the
	// text as it was.
	if again := sidecarFigures(got, figs, "aa"); again != got {
		t.Errorf("not stable:\n%s", again)
	}
	if none := sidecarFigures(got, nil, "aa"); none != text {
		t.Errorf("without figures:\n%s", none)
	}
	// A slide deck's markers name slides.
	if s := sidecarFigures("<!-- slide 3 -->\n", []graph.Figure{{Page: 3, Kind: "diagram", Text: "boxes"}}, ""); !strings.HasPrefix(s,
		"<!-- slide 3 -->\n> Figure (diagram), slide 3, described by the assistant; the page is the source:\n> boxes\n\n") {
		t.Errorf("slides:\n%s", s)
	}
}

func TestFigureSource(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"https://m.example/webservice/pluginfile.php/811/mod_resource/content/1/a%20b.pdf?forcedownload=1": "/811/mod_resource/content/1/a b.pdf",
		"https://m.example/moodle/pluginfile.php/811/mod_resource/content/1/x.pdf":                         "/811/mod_resource/content/1/x.pdf",
		"https://m.example/mod/resource/view.php?id=9":                                                     "",
		"/pluginfile.php/811/mod_resource/content/1/x.pdf":                                                 "",
		"https://m.example/pluginfile.php/../../etc":                                                       "",
		"::bad": "",
	} {
		if got := figureSource(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

func TestFigureGraphWithoutGraph(t *testing.T) {
	t.Parallel()
	var g *figureGraph
	g.close()
	g.versions(nil, nil)
	if g.of("/1/a") != nil {
		t.Error("figures without a graph")
	}
	k := &kit{}
	if k.openFigures(t.Context()) != nil {
		t.Error("a graph without a registry")
	}
	if _, _, ok := k.downloads(); ok {
		t.Error("downloads without a registry")
	}
	if sha, mod := k.manifestVersion("/1/a"); sha != "" || mod != 0 {
		t.Error("a version without downloads")
	}
	out := readFileOut{source: "/1/a", Mode: "original"}
	k.readFigures(t.Context(), &out)
	if out.Figures != nil {
		t.Error("figures without a graph")
	}
}
