// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/datadir"
)

// Exports turn a snapshot into files for the user's own tools: GraphML
// (Gephi, yEd, Cytoscape, NetworkX), Cytoscape.js JSON, Markdown with
// Mermaid diagrams, and an Obsidian vault. moodlemcp draws nothing
// itself.

// Mermaid's defaults are 500 edges and 50,000 characters a diagram, and
// Obsidian does not let a user raise them: a diagram stays well below.
const (
	MermaidMaxEdges = 300
	MermaidMaxChars = 40_000
)

// due is a node's due time, 0 when it has none.
func due(n Node) int64 {
	switch v := n.Props["due"].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	}
	return 0
}

func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s)) // a bytes.Buffer does not fail
	return b.String()
}

// AsGraphML is the snapshot as GraphML (directed; node data label, kind,
// course, source, stale, url, due in loc; edge data kind, source,
// confidence, stale).
func AsGraphML(nodes []Node, edges []Edge, loc *time.Location) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<graphml xmlns="http://graphml.graphdrawing.org/xmlns" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" ` +
		`xsi:schemaLocation="http://graphml.graphdrawing.org/xmlns http://graphml.graphdrawing.org/xmlns/1.0/graphml.xsd">
  <key id="label" for="node" attr.name="label" attr.type="string"/>
  <key id="kind" for="node" attr.name="kind" attr.type="string"/>
  <key id="course" for="node" attr.name="course" attr.type="long"/>
  <key id="source" for="node" attr.name="source" attr.type="string"/>
  <key id="stale" for="node" attr.name="stale" attr.type="boolean"/>
  <key id="url" for="node" attr.name="url" attr.type="string"/>
  <key id="due" for="node" attr.name="due" attr.type="string"/>
  <key id="ekind" for="edge" attr.name="kind" attr.type="string"/>
  <key id="esource" for="edge" attr.name="source" attr.type="string"/>
  <key id="confidence" for="edge" attr.name="confidence" attr.type="double"/>
  <key id="estale" for="edge" attr.name="stale" attr.type="boolean"/>
  <graph id="moodle" edgedefault="directed">
`)
	for _, n := range nodes {
		fmt.Fprintf(&b, "    <node id=\"%s\">\n", xmlText(n.ID))
		data := func(k, v string) { fmt.Fprintf(&b, "      <data key=\"%s\">%s</data>\n", k, xmlText(v)) }
		data("label", n.Label)
		data("kind", n.Kind)
		if n.CourseID > 0 {
			data("course", strconv.FormatInt(n.CourseID, 10))
		}
		data("source", n.Source)
		data("stale", strconv.FormatBool(n.Stale))
		if n.URL != "" {
			data("url", n.URL)
		}
		if d := due(n); d > 0 {
			data("due", FormatTime(d, loc))
		}
		b.WriteString("    </node>\n")
	}
	for i, e := range edges {
		fmt.Fprintf(&b, "    <edge id=\"e%d\" source=\"%s\" target=\"%s\">\n", i+1, xmlText(e.Src), xmlText(e.Dst))
		fmt.Fprintf(&b, "      <data key=\"ekind\">%s</data>\n      <data key=\"esource\">%s</data>\n", xmlText(e.Kind), xmlText(e.Source))
		fmt.Fprintf(&b, "      <data key=\"confidence\">%s</data>\n      <data key=\"estale\">%t</data>\n    </edge>\n",
			strconv.FormatFloat(e.Confidence, 'f', -1, 64), e.Stale)
	}
	b.WriteString("  </graph>\n</graphml>\n")
	return []byte(b.String())
}

// AsCytoscape is the snapshot as Cytoscape.js elements JSON
// ({"elements": {"nodes": [{"data": ...}], "edges": [...]}}), which
// Cytoscape desktop imports too; due times are in loc.
func AsCytoscape(nodes []Node, edges []Edge, loc *time.Location) []byte {
	type el struct {
		Data map[string]any `json:"data"`
	}
	out := struct {
		Format   string `json:"format_version"`
		By       string `json:"generated_by"`
		Elements struct {
			Nodes []el `json:"nodes"`
			Edges []el `json:"edges"`
		} `json:"elements"`
	}{Format: "1.0", By: "moodlemcp"}
	out.Elements.Nodes, out.Elements.Edges = []el{}, []el{}
	for _, n := range nodes {
		d := map[string]any{"id": n.ID, "label": n.Label, "kind": n.Kind, "source": n.Source, "stale": n.Stale}
		if n.CourseID > 0 {
			d["course"] = n.CourseID
		}
		if n.URL != "" {
			d["url"] = n.URL
		}
		if v := due(n); v > 0 {
			d["due"] = FormatTime(v, loc)
		}
		out.Elements.Nodes = append(out.Elements.Nodes, el{d})
	}
	for i, e := range edges {
		out.Elements.Edges = append(out.Elements.Edges, el{map[string]any{"id": "e" + strconv.Itoa(i+1), "source": e.Src, "target": e.Dst,
			"kind": e.Kind, "edgeSource": e.Source, "confidence": e.Confidence, "stale": e.Stale}})
	}
	b, _ := json.MarshalIndent(out, "", " ") // maps of strings, numbers and booleans
	return b
}

// mermaidLabel is a label inside a Mermaid node's quotes.
func mermaidLabel(s string) string {
	r := strings.NewReplacer(`"`, "#quot;", "\n", " ", "`", "'", "<", "#lt;", ">", "#gt;")
	return r.Replace(clipRunes(s, 60))
}

// AsMermaid is Markdown with one flowchart per course: the course, its
// sections, activities, deadlines and exam rules, the task types of its
// tasks (a hexagon) and the topics they cover (files, headings and tasks
// count as their activity). A diagram stops below MermaidMaxEdges and
// MermaidMaxChars and says what it left out.
func AsMermaid(nodes []Node, edges []Edge) []byte {
	byID := map[string]Node{}
	parent := map[string]string{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	for _, e := range edges {
		if e.Kind == EdgeContains {
			parent[e.Dst] = e.Src
		}
	}
	// lift maps a file, heading or task to its activity.
	lift := func(id string) string {
		for range 4 {
			k := byID[id].Kind
			if k != KindFile && k != KindHeading && k != KindTask && k != KindFigure || parent[id] == "" {
				return id
			}
			id = parent[id]
		}
		return id
	}
	var b strings.Builder
	b.WriteString("# Course graph\n\nOne diagram per course (moodlemcp). Files and headings are drawn as their activity.\n")
	for _, c := range nodes {
		if c.Kind != KindCourse {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\n", mdText(c.Label))
		ids := map[string]string{}
		// types are the task types of the course's tasks (they belong to
		// no course).
		types := map[string]bool{}
		for _, e := range edges {
			if e.Kind == EdgeOfType && byID[e.Src].CourseID == c.CourseID {
				types[e.Dst] = true
			}
		}
		var decl, links []string
		size := 0
		name := func(id string) string {
			if v, ok := ids[id]; ok {
				return v
			}
			v := "n" + strconv.Itoa(len(ids)+1)
			ids[id] = v
			n := byID[id]
			d := v + `["` + mermaidLabel(n.Label) + `"]`
			switch n.Kind {
			case KindTopic:
				d = v + `(["` + mermaidLabel(n.Label) + `"])`
			case KindTaskType:
				d = v + `{{"` + mermaidLabel(n.Label) + `"}}`
			}
			decl = append(decl, "  "+d)
			size += len(d) + 3
			return v
		}
		seen := map[string]bool{}
		left := 0
		for _, kind := range []string{EdgeContains, EdgeDeadline, EdgeOfType, EdgeCovers} {
			for _, e := range edges {
				src, dst := lift(e.Src), lift(e.Dst)
				if e.Kind != kind || src == dst || byID[src].CourseID != c.CourseID && !types[src] || seen[src+">"+dst] {
					continue
				}
				seen[src+">"+dst] = true
				// A link adds at most two declarations of a clipped label
				// (about 160 bytes each) and its own line.
				if len(links) >= MermaidMaxEdges || size+400 > MermaidMaxChars {
					left++
					continue
				}
				line := "  " + name(src) + " -->|" + strings.ReplaceAll(kind, "_", " ") + "| " + name(dst)
				links = append(links, line)
				size += len(line) + 1
			}
		}
		b.WriteString("```mermaid\nflowchart LR\n")
		b.WriteString(strings.Join(decl, "\n") + "\n")
		b.WriteString(strings.Join(links, "\n") + "\n```\n")
		if left > 0 {
			fmt.Fprintf(&b, "\n%d more links left out to stay within Mermaid's limits; the Obsidian notes and GraphML have them all.\n", left)
		}
	}
	return []byte(b.String())
}

// Note is one file of an export.
type Note struct {
	// Path is relative to the vault (folders by kind).
	Path string
	Data []byte
}

// noteHeads name the body sections of a note: a link's kind and
// direction.
var noteHeads = []struct{ kind, dir, head string }{
	{EdgeContains, "in", "Part of"},
	{EdgeContains, "out", "Contains"},
	{EdgeCovers, "out", "Covers"},
	{EdgeCovers, "in", "Covered by"},
	{EdgePrereq, "in", "Prerequisites"},
	{EdgePrereq, "out", "Prerequisite of"},
	{EdgeSame, "out", "Same topic as"},
	{EdgeSame, "in", "Same topic as (marked from there)"},
	{EdgeDeadline, "out", "Deadline"},
	{EdgeDeadline, "in", "Deadline of"},
	{EdgeOfType, "out", "Task type"},
	{EdgeOfType, "in", "Tasks"},
}

// mdText is a label as Markdown text: HTML, links and embeds from a
// Moodle name stay text (character references, which Markdown and
// Obsidian show as the characters and never parse).
var mdText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "[", "&#91;", "]", "&#93;", "`", "&#96;").Replace

// linkText is a label as the text of a wikilink: no character that ends
// the link or starts markup.
var linkText = strings.NewReplacer("|", "-", "[", "(", "]", ")", "<", "‹", ">", "›", "`", "'", "\n", " ").Replace

// noteName is a label as an Obsidian note name: a file name on every
// system (datadir.CleanName) without the characters Obsidian refuses in
// a link target ([ ] # ^ |).
func noteName(label string) string {
	return datadir.CleanName(strings.NewReplacer("[", "(", "]", ")", "#", "", "^", "-", "|", "-").Replace(label))
}

// yamlString is a YAML string (JSON's form is valid YAML).
func yamlString(s string) string {
	b, _ := json.Marshal(s) // a string
	return string(b)
}

// AsObsidian is the snapshot as an Obsidian vault: one note per node in a
// folder per kind, frontmatter (id, kind, course, source, stale, the
// Moodle link, due in loc, tags) and the links as [[wikilinks]] in the
// body, where graph view and backlinks see them. Note names hold no
// character Obsidian refuses in a link; two notes of one name in a
// folder are told apart by " (id)" (datadir.NewLinkNamer); a label is
// text, never HTML or a link.
func AsObsidian(nodes []Node, edges []Edge, loc *time.Location) []Note {
	names := datadir.NewLinkNamer()
	path := map[string]string{}
	target := map[string]string{}
	courses := map[int64]string{}
	labels := map[string]string{}
	for _, n := range nodes {
		labels[n.ID] = n.Label
	}
	// A figure's note is named by its file, page and kind (its label
	// holds the start of its text, cut).
	fileOf := map[string]string{}
	for _, e := range edges {
		if e.Kind == EdgeContains {
			fileOf[e.Dst] = e.Src
		}
	}
	for _, n := range nodes {
		h := sha256.Sum256([]byte(n.ID))
		name := strings.TrimSuffix(names.Name(n.Kind, noteName(noteLabel(n, labels[fileOf[n.ID]])), hex.EncodeToString(h[:4])), ".md")
		path[n.ID] = n.Kind + "/" + name
		// A name with an extension of its own ("skript.pdf") links with
		// .md, or Obsidian would open the file of that name.
		target[n.ID] = path[n.ID]
		if strings.Contains(name, ".") {
			target[n.ID] += ".md"
		}
		if n.Kind == KindCourse {
			courses[n.CourseID] = n.Label
		}
	}
	type link struct{ kind, dir, other string }
	links := map[string][]link{}
	byID := map[string]Node{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	figures := map[string][]Node{}
	for _, e := range edges {
		links[e.Src] = append(links[e.Src], link{e.Kind, "out", e.Dst})
		links[e.Dst] = append(links[e.Dst], link{e.Kind, "in", e.Src})
		if f, ok := byID[e.Dst]; ok && e.Kind == EdgeContains && f.Kind == KindFigure {
			figures[e.Src] = append(figures[e.Src], f)
		}
	}
	wiki := func(id string) string {
		return "[[" + target[id] + "|" + linkText(clipRunes(labels[id], 120)) + "]]"
	}
	out := make([]Note, 0, len(nodes))
	for _, n := range nodes {
		var b strings.Builder
		b.WriteString("---\n")
		fmt.Fprintf(&b, "id: %s\nkind: %s\n", yamlString(n.ID), n.Kind)
		if n.CourseID > 0 {
			fmt.Fprintf(&b, "course: %s\ncourseId: %d\n", yamlString(courses[n.CourseID]), n.CourseID)
		}
		fmt.Fprintf(&b, "source: %s\nstale: %t\n", n.Source, n.Stale)
		if n.URL != "" {
			fmt.Fprintf(&b, "moodle: %s\n", yamlString(n.URL))
		}
		if d := due(n); d > 0 {
			fmt.Fprintf(&b, "due: %s\n", yamlString(FormatTime(d, loc)))
		}
		if p, ok := n.Props["points"].(float64); ok && p > 0 {
			fmt.Fprintf(&b, "points: %s\n", strconv.FormatFloat(p, 'f', -1, 64))
		}
		if n.Props["exam"] == true {
			b.WriteString("exam: true\n")
		}
		fmt.Fprintf(&b, "tags: [moodlemcp/%s]\n---\n\n# %s\n", n.Kind, mdText(strings.Join(strings.Fields(n.Label), " ")))
		switch {
		case n.Kind == KindFigure:
			b.WriteString(figureNote(n))
		case n.Stale:
			b.WriteString("\nNo longer in Moodle (stale).\n")
		}
		if fs := figures[n.ID]; len(fs) > 0 {
			b.WriteString("\n## Figures\n")
			for _, f := range sortFigures(fs) {
				fmt.Fprintf(&b, "\n### %s\n%s", mdText(figureHead(f)), figureNote(f))
			}
		}
		for _, h := range noteHeads {
			var lines []string
			for _, l := range links[n.ID] {
				if l.kind == h.kind && l.dir == h.dir {
					lines = append(lines, "- "+wiki(l.other))
				}
			}
			if len(lines) > 0 {
				fmt.Fprintf(&b, "\n## %s\n\n%s\n", h.head, strings.Join(lines, "\n"))
			}
		}
		out = append(out, Note{Path: path[n.ID] + ".md", Data: []byte(b.String())})
	}
	return out
}

// noteLabel is what names a node's note: its label, or for a figure its
// file's label (file), page and kind, which stay the same when its text
// changes.
func noteLabel(n Node, file string) string {
	if n.Kind != KindFigure {
		return n.Label
	}
	page, kind := figureProp(n)
	return strings.TrimSpace(cmp.Or(file, "figure") + " page " + strconv.Itoa(page) + " " + kind)
}

// figureProp reads a figure's page and kind.
func figureProp(n Node) (page int, kind string) {
	if v, ok := n.Props["page"].(float64); ok {
		page = int(v)
	}
	kind, _ = n.Props["kind"].(string)
	return page, kind
}

// figureHead names a figure: its kind and page.
func figureHead(n Node) string {
	page, kind := figureProp(n)
	return "Page " + strconv.Itoa(page) + ", " + kind
}

// sortFigures orders a file's figures by page, then kind.
func sortFigures(fs []Node) []Node {
	slices.SortStableFunc(fs, func(a, b Node) int {
		pa, ka := figureProp(a)
		pb, kb := figureProp(b)
		return cmp.Or(cmp.Compare(pa, pb), strings.Compare(ka, kb))
	})
	return fs
}

// figureNote is a figure's text in a note: in a fence longer than any
// run of backticks in it, so Obsidian shows it as text and never renders
// its Markdown, HTML or Mermaid; a stale one says that its file changed.
func figureNote(n Node) string {
	text, _ := n.Props["text"].(string)
	fence, run := 3, 0
	for _, r := range text {
		if r == '`' {
			run++
			fence = max(fence, run+1)
		} else {
			run = 0
		}
	}
	f := strings.Repeat("`", fence)
	var b strings.Builder
	b.WriteString("\nDescribed by the assistant from the page; the page is the source.\n")
	if n.Stale {
		b.WriteString("The file changed since (stale): check the page again.\n")
	}
	b.WriteString("\n" + f + "text\n" + text + "\n" + f + "\n")
	return b.String()
}
