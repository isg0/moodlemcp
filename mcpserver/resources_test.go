// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/mcpserver"
)

// templateURIs are the solution templates the server offers.
var templateURIs = map[string]string{
	"moodlemcp://templates/solution.typ": "text/x-typst",
	"moodlemcp://templates/solution.tex": "text/x-tex",
	"moodlemcp://templates/sheet.typ":    "text/x-typst",
	"moodlemcp://templates/sheet.tex":    "text/x-tex",
}

// sdkClient connects the SDK's own client to srv in memory.
func sdkClient(t *testing.T, srv *mcp.Server) *mcp.ClientSession {
	t.Helper()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func (fx *fixture) readResource(uri string) rpcResp {
	fx.t.Helper()
	return fx.post(v2("resources/read", uri), "resources/read", 5, map[string]any{"uri": uri, "_meta": meta(false)})
}

// The templates are listed with their type, size and a description, and
// the resources capability is declared (static: no list changes, no
// subscriptions).
func TestTemplatesAreListedAndDeclared(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	r := fx.post(v2("resources/list", ""), "resources/list", 1, map[string]any{"_meta": meta(false)})
	list, _ := r.Result["resources"].([]any)
	if len(list) != len(templateURIs) {
		t.Fatalf("resources: %s", r.Raw)
	}
	for _, x := range list {
		res, _ := x.(map[string]any)
		uri, _ := res["uri"].(string)
		if templateURIs[uri] == "" || res["mimeType"] != templateURIs[uri] || res["name"] == nil ||
			res["title"] == nil || res["description"] == nil || res["size"] == nil {
			t.Errorf("resource %v", res)
		}
	}
	d := fx.post(v2("server/discover", ""), "server/discover", 2, map[string]any{"_meta": meta(false)})
	caps, _ := d.Result["capabilities"].(map[string]any)
	rc, ok := caps["resources"].(map[string]any)
	if !ok || rc["listChanged"] == true || rc["subscribe"] == true {
		t.Errorf("resources capability: %v", caps)
	}
}

// Each template reads as text with its type; the size listed is its
// length in bytes; each names its compile command (LaTeX without shell
// escape) and its helper commands.
func TestTemplatesRead(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	sizes := map[string]float64{}
	l := fx.post(v2("resources/list", ""), "resources/list", 1, map[string]any{"_meta": meta(false)})
	list, _ := l.Result["resources"].([]any)
	for _, x := range list {
		res, _ := x.(map[string]any)
		sizes[res["uri"].(string)], _ = res["size"].(float64)
	}
	for uri, mime := range templateURIs {
		r := fx.readResource(uri)
		contents, _ := r.Result["contents"].([]any)
		if len(contents) != 1 {
			t.Fatalf("%s: %s", uri, r.Raw)
		}
		c, _ := contents[0].(map[string]any)
		text, _ := c["text"].(string)
		if c["uri"] != uri || c["mimeType"] != mime || float64(len(text)) != sizes[uri] {
			t.Errorf("%s: uri %v, type %v, %d bytes, listed %v", uri, c["uri"], c["mimeType"], len(text), sizes[uri])
		}
		want := []string{"typst compile", "#let exercise", "#let source", "#let verification", "#let answer", "#let hints",
			"#let checkpoint", "#let rubric", "Übungsblatt", "```python"}
		switch {
		case strings.HasSuffix(uri, "sheet.typ"):
			want = []string{"typst compile --input solutions=false", "#let exercise", "#let solution", "#let verification",
				"#let hints", "#let checkpoint", "#let rubric", "```python"}
		case strings.HasSuffix(uri, "sheet.tex"):
			want = []string{"latexmk -pdf -no-shell-escape", `\hidesolutions`, `\newcommand{\solution}`,
				`\newcommand{\verification}`, `\newenvironment{hints}`, `\newcommand{\checkpoint}`, `\newenvironment{rubric}`, "language=Python"}
		case mime == "text/x-tex":
			want = []string{"latexmk -pdf -no-shell-escape", `\newcommand{\exercise}`, `\newcommand{\source}`,
				`\newcommand{\verification}`, `\newcommand{\answer}`, `\newenvironment{hints}`, `\newcommand{\checkpoint}`,
				`\newenvironment{rubric}`, "Übungsblatt", "language=Python"}
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %q", uri, w)
			}
		}
	}
}

// An unknown resource is refused with a fixed text that does not echo
// the URI asked for.
func TestUnknownResourceIsRefused(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, uri := range []string{"moodlemcp://templates/zz-other.typ", "file:///zz-etc/passwd", "zz-not-a-uri"} {
		r := fx.readResource(uri)
		if r.Error == nil || strings.Contains(r.Raw, "zz-") {
			t.Errorf("%s: %s", uri, r.Raw)
		}
		if r.Error["message"] != "resource not found" {
			t.Errorf("%s: message %v", uri, r.Error["message"])
		}
	}
}

// The templates are the same for every caller, also through the SDK's
// own client, and also without the write tools.
func TestTemplatesThroughTheSDKClient(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	cs := sdkClient(t, mcpserver.NewServer(fx.reg, fx.sess, fx.pol, mcpserver.Options{}))
	list, err := cs.ListResources(t.Context(), nil)
	if err != nil || len(list.Resources) != len(templateURIs) {
		t.Fatalf("list: %+v %v", list, err)
	}
	res, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "moodlemcp://templates/solution.typ"})
	if err != nil || len(res.Contents) != 1 || !strings.Contains(res.Contents[0].Text, "typst compile") {
		t.Fatalf("read: %+v %v", res, err)
	}
	if _, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "moodlemcp://templates/zz"}); err == nil ||
		strings.Contains(err.Error(), "zz") {
		t.Errorf("unknown: %v", err)
	}
}
