// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/graph"
)

// moodle_graph_export writes the graph into <data>/graph/export for the
// user's own tools: an Obsidian vault, GraphML, Cytoscape.js JSON and
// Markdown with Mermaid diagrams. A manifest (exportManifest) keeps the
// SHA-256 of every file it wrote: a file the user changed is never
// overwritten or removed, and a file of a node that went away is removed
// only when it is still as written.

// Export formats.
const (
	fmtObsidian  = "obsidian"
	fmtGraphML   = "graphml"
	fmtCytoscape = "cytoscape"
	fmtMermaid   = "mermaid"
)

var graphFormats = []string{fmtObsidian, fmtGraphML, fmtCytoscape, fmtMermaid}

const (
	// graphExportFolder is the export's folder in the graph folder.
	graphExportFolder = "export"
	// exportManifest is the export's manifest; no cleaned name takes it
	// (datadir.CleanName).
	exportManifest = ".moodlemcp-export.json"
	// maxExportBytes caps one exported file and the manifest.
	maxExportBytes = 64 << 20
)

type graphExportIn struct {
	Formats      []string `json:"formats,omitempty"`
	CourseID     int64    `json:"courseId,omitempty"`
	IncludeStale bool     `json:"includeStale,omitempty"`
}

type graphExportOut struct {
	zoned
	answerMeta
	dataFolderMeta
	// Folder is where the files are, relative to the data folder.
	Folder string `json:"folder"`
	// Paths are the files and folders of the formats, relative to Folder.
	Paths map[string]string `json:"paths"`
	Nodes int               `json:"nodes"`
	Edges int               `json:"edges"`
	// Written files changed, Unchanged ones were as written, Removed ones
	// belonged to nodes no longer exported.
	Written   int `json:"written"`
	Unchanged int `json:"unchanged"`
	Removed   int `json:"removed"`
	// Kept are files the user changed (or moodlemcp did not write): left
	// as they are.
	Kept []string `json:"kept,omitempty"`
	Note string   `json:"note,omitempty"`
}

func (k *kit) graphExportTool() *Tool {
	schema := obj(map[string]any{
		"formats":      map[string]any{"type": "array", "description": "default all", "items": map[string]any{"type": "string", "enum": graphFormats}},
		"courseId":     intProp("only this course", 1, 0),
		"includeStale": boolProp("also what Moodle no longer has"),
	})
	return graphTool(k, ToolGraphExport, "Export the course graph",
		"Write the course graph into graph/export of the data folder: Obsidian vault, GraphML, Cytoscape.js JSON, Markdown with "+
			"a Mermaid diagram per course. Never overwrites a file the user changed.",
		schema, Annotations{Idempotent: true}, outSchema[graphExportOut](), func(c *call, st *graph.Store, in graphExportIn) (any, error) {
			v, err := c.graphExport(k, st, in)
			if err != nil {
				return nil, err
			}
			return c.withZone(v), nil
		})
}

// exportManifestFile is the manifest: per path the SHA-256 written.
type exportManifestFile struct {
	Version int               `json:"version"`
	Files   map[string]string `json:"files"`
}

func (c *call) graphExport(k *kit, st *graph.Store, in graphExportIn) (any, error) {
	if in.CourseID > 0 {
		if err := c.allowed(in.CourseID); err != nil {
			return nil, err
		}
	}
	formats := in.Formats
	if len(formats) == 0 {
		formats = graphFormats
	}
	nodes, edges, err := st.Snapshot(c.ctx, in.CourseID, in.IncludeStale)
	if err == nil {
		nodes, edges, err = c.graphSnapshotAllowed(nodes, edges)
	}
	if err != nil {
		return nil, err
	}
	base := "moodle"
	vault := "obsidian"
	if in.CourseID > 0 {
		base = "course-" + strconv.FormatInt(in.CourseID, 10)
		vault = "obsidian-" + base
	}
	paths := map[string]string{fmtGraphML: base + ".graphml", fmtCytoscape: base + ".cytoscape.json", fmtMermaid: base + "-mermaid.md",
		fmtObsidian: vault}
	out := graphExportOut{Folder: GraphFolder + "/" + graphExportFolder, Paths: map[string]string{}, Nodes: len(nodes), Edges: len(edges),
		dataFolderMeta: dataFolderMeta{k.dataFolder()}}
	loc := c.graphZone(st)
	var files []graph.Note
	var owned []string // the paths (and folder prefixes) this export owns
	for _, f := range graphFormats {
		if !slices.Contains(formats, f) {
			continue
		}
		out.Paths[f] = paths[f]
		switch f {
		case fmtObsidian:
			for _, n := range graph.AsObsidian(nodes, edges, loc) {
				files = append(files, graph.Note{Path: vault + "/" + n.Path, Data: n.Data})
			}
			owned = append(owned, vault+"/")
		case fmtGraphML:
			files = append(files, graph.Note{Path: paths[f], Data: graph.AsGraphML(nodes, edges, loc)})
			owned = append(owned, paths[f])
		case fmtCytoscape:
			files = append(files, graph.Note{Path: paths[f], Data: graph.AsCytoscape(nodes, edges, loc)})
			owned = append(owned, paths[f])
		default:
			files = append(files, graph.Note{Path: paths[f], Data: graph.AsMermaid(nodes, edges)})
			owned = append(owned, paths[f])
		}
	}
	root, err := datadir.Open(k.reg.opts.DataDir)
	if err != nil {
		return nil, errNoDataDir
	}
	defer func() { _ = root.Close() }()
	ed, err := subPath(root, GraphFolder, graphExportFolder)
	if err != nil {
		return nil, errGraphLink
	}
	defer func() { _ = ed.Close() }()
	if err := writeExport(ed, files, owned, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// subPath opens folders below d, one inside the other.
func subPath(d *datadir.Dir, names ...string) (*datadir.Dir, error) {
	cur := d
	for i, n := range names {
		next, err := cur.Sub(n)
		if i > 0 {
			_ = cur.Close()
		}
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return cur, nil
}

// graphSnapshotAllowed drops the nodes of courses the policy does not
// allow, and their edges.
func (c *call) graphSnapshotAllowed(nodes []graph.Node, edges []graph.Edge) ([]graph.Node, []graph.Edge, error) {
	var ids []int64
	for _, n := range nodes {
		ids = append(ids, n.CourseID)
	}
	ok, err := c.allowedSet(ids)
	if err != nil {
		return nil, nil, err
	}
	keep := map[string]bool{}
	nodes = slices.DeleteFunc(nodes, func(n graph.Node) bool { return n.CourseID > 0 && !ok[n.CourseID] })
	for _, n := range nodes {
		keep[n.ID] = true
	}
	edges = slices.DeleteFunc(edges, func(e graph.Edge) bool { return !keep[e.Src] || !keep[e.Dst] })
	return nodes, edges, nil
}

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// writeExport writes the files, keeps those the user changed, removes
// what this export owned before and no longer has (when unchanged), and
// writes the manifest.
func writeExport(ed *datadir.Dir, files []graph.Note, owned []string, out *graphExportOut) error {
	man := exportManifestFile{Version: 1, Files: map[string]string{}}
	if b, err := ed.ReadFile(exportManifest, maxExportBytes); err == nil {
		if json.Unmarshal(b, &man) != nil || man.Files == nil {
			man.Files = map[string]string{}
			out.Note = "The export manifest could not be read; existing files are treated as the user's own."
		}
	}
	now := map[string]bool{}
	for _, f := range files {
		now[f.Path] = true
		h := sha(f.Data)
		disk, _, err := ed.Hash(f.Path)
		mode := datadir.Create
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			out.Kept = append(out.Kept, f.Path)
			continue
		case disk == h:
			out.Unchanged++
			man.Files[f.Path] = h
			continue
		case man.Files[f.Path] == disk:
			mode = datadir.Replace
		default:
			out.Kept = append(out.Kept, f.Path)
			continue
		}
		if _, err := ed.Write(f.Path, bytes.NewReader(f.Data), maxExportBytes, mode); err != nil {
			out.Kept = append(out.Kept, f.Path)
			continue
		}
		out.Written++
		man.Files[f.Path] = h
	}
	for path, h := range man.Files {
		if now[path] || !slices.ContainsFunc(owned, func(o string) bool { return path == o || strings.HasSuffix(o, "/") && strings.HasPrefix(path, o) }) {
			continue
		}
		if disk, _, err := ed.Hash(path); err == nil && disk == h {
			if ed.Remove(path) == nil {
				out.Removed++
			}
		}
		delete(man.Files, path)
	}
	b, _ := json.MarshalIndent(man, "", "  ") // strings only
	_, err := ed.Write(exportManifest, bytes.NewReader(b), maxExportBytes, datadir.Replace)
	if err != nil {
		return inputError("the export manifest could not be written: " + diskReason(err))
	}
	return nil
}
