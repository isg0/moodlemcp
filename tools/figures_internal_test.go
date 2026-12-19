// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/doctext"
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
		"> Page 2 is mostly a figure: fetch it.\n" +
		"\n<!-- figures -->\n## Figures\n\n> Figure (table), page 9, described by the assistant; the page is the source:\n> no marker for it\n\n"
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

// A sidecar's header counts the pages; a partial read counts none, and
// a header without a count (a line document) is unknown.
func TestSidecarUnits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text string
		n    int
		ok   bool
	}{
		{"# a.pdf\n\n- Pages: 4\n- Moodle: x\n\n<!-- page 1 -->\n- Pages: 9\n", 4, true},
		{"# a.pptx\n\n- Slides: 12\n\n<!-- slide 1 -->\n", 12, true},
		{"# a.pdf\n\n- Pages: 40\n- Notes: " + doctext.NoteCapped + "\n\n<!-- page 1 -->\n", 0, false},
		{"# a.pdf\n\n- Pages: 3\n- Notes: " + doctext.NoteEncrypted + "\n", 0, false},
		{"# a.pdf\n\n- Pages: 3\n- Notes: " + doctext.NoteFonts + "\n\n<!-- page 1 -->\n", 3, true},
		{"# a.docx\n\n- Lines: 80\n\nText\n", 0, false},
		{"# a.pdf\n\n- Pages: 0\n", 0, false},
	} {
		if n, ok := sidecarUnits(c.text); n != c.n || ok != c.ok {
			t.Errorf("%q: %d %v, want %d %v", c.text, n, ok, c.n, c.ok)
		}
	}
}

// The hint of a figure page says to save a description, or with one
// saved for that page to check it; a figure of a page without a marker
// (a docx has none) goes into the Figures section at the end, which a
// heading "Figures" of the file is never taken for.
func TestSidecarFiguresHintAndSection(t *testing.T) {
	t.Parallel()
	text := "<!-- page 1 -->\n> Page 1 is mostly a figure: fetch it {}" + hintSave + "\n<!-- page 2 -->\n> Page 2 is mostly a figure: fetch it {}" +
		hintSave + "\n## Figures\nThe file's own section.\n"
	got := sidecarFigures(text, []graph.Figure{{Page: 2, Kind: "plot", Text: "curve"}}, "")
	if !strings.Contains(got, "> Page 1 is mostly a figure: fetch it {}"+hintSave+"\n") ||
		!strings.Contains(got, "> Page 2 is mostly a figure: fetch it {}"+hintSaved+"\n") || !strings.Contains(got, "The file's own section.") {
		t.Errorf("hints:\n%s", got)
	}
	if back := sidecarFigures(got, nil, ""); back != text {
		t.Errorf("without figures:\n%s", back)
	}
	doc := "# a.docx\n\nSome text.\n## Figures\nMore of the file.\n"
	figs := []graph.Figure{{Page: 3, Kind: "table", Text: "a | b"}, {Page: 1, Kind: "image", Text: "photo"}}
	got = sidecarFigures(doc, figs, "")
	want := doc + "\n<!-- figures -->\n## Figures\n\n" +
		"> Figure (table), page 3, described by the assistant; the page is the source:\n> a | b\n\n" +
		"> Figure (image), page 1, described by the assistant; the page is the source:\n> photo\n\n"
	if got != want {
		t.Errorf("docx:\n%s\nwant:\n%s", got, want)
	}
	if again := sidecarFigures(got, figs, ""); again != got {
		t.Errorf("not stable:\n%s", again)
	}
	if none := sidecarFigures(got, nil, ""); none != doc {
		t.Errorf("without figures:\n%s", none)
	}
}
