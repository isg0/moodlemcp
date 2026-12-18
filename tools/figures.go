// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/graph"
	"github.com/isg0/moodlemcp/moodle"
)

// Saved figures: the client's model describes a figure or formula of a
// page once (moodle_graph_write op figure) and the graph keeps it
// (graph.AddFigure). moodle_read_file answers carry the figures of the
// pages they cover (sha and modified are the version read; either may be
// unknown), and the Markdown sidecar quotes them after the
// page's marker; the text is the model's, never run or rendered.

// figureSource is the path on Moodle (moodle.FilePath) of a graph file
// node's link, "" when it is not a file link of a site.
func figureSource(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	i := strings.Index(u.Path, "/pluginfile.php/")
	if i < 0 {
		return ""
	}
	base := *u
	base.Path, base.RawPath, base.RawQuery, base.Fragment = strings.TrimSuffix(u.Path[:i], "/webservice"), "", "", ""
	p, err := moodle.FilePath(&base, raw)
	if err != nil {
		return ""
	}
	return p
}

// downloads opens the data folder's download folder when it holds a
// manifest (ok false otherwise); closeAll closes what it opened.
func (k *kit) downloads() (dl *datadir.Dir, closeAll func(), ok bool) {
	if k.reg == nil || k.reg.opts.DataDir == "" {
		return nil, nil, false
	}
	root, err := datadir.Open(k.reg.opts.DataDir)
	if err != nil {
		return nil, nil, false
	}
	folder := k.reg.opts.DownloadFolder
	man := datadir.ManifestName
	if folder != "." {
		man = folder + "/" + man
	}
	if has, err := root.Exists(man); err != nil || !has {
		_ = root.Close()
		return nil, nil, false
	}
	dl, _, closeAll, err = openTarget(k, dlTarget{})
	_ = root.Close()
	return dl, closeAll, err == nil
}

// figureGraph is the graph for the figures of a download or a file read:
// nil when the data folder has no graph file (nothing is made for it).
type figureGraph struct {
	st  *graph.Store
	ctx context.Context
}

// openFigures opens the graph file when it exists.
func (k *kit) openFigures(ctx context.Context) *figureGraph {
	if k.reg == nil || k.reg.opts.DataDir == "" {
		return nil
	}
	root, err := datadir.Open(k.reg.opts.DataDir)
	if err != nil {
		return nil
	}
	has, err := root.Exists(graphPath)
	_ = root.Close()
	if err != nil || !has {
		return nil
	}
	st, err := k.openGraph(ctx)
	if err != nil {
		return nil
	}
	return &figureGraph{st: st, ctx: ctx}
}

func (g *figureGraph) close() {
	if g != nil {
		_ = g.st.Close()
	}
}

// of are the saved figures of the file at source.
func (g *figureGraph) of(source string) []graph.Figure {
	if g == nil {
		return nil
	}
	fs, _ := g.st.Figures(g.ctx, source)
	return fs
}

// versions tells the figures of the files a download fetched their new
// version (graph.FigureVersion).
func (g *figureGraph) versions(man *manifest, items []*dlItem) {
	if g == nil {
		return
	}
	for _, it := range items {
		if it.written == 0 {
			continue
		}
		rel := it.rel
		if it.status == dlKept && it.sibling != "" {
			rel = it.sibling
		}
		if e, ok := man.Files[rel]; ok {
			_ = g.st.FigureVersion(g.ctx, e.Source, e.SHA256, e.Modified)
		}
	}
}

// manifestVersion is the version of the file at source that the data
// folder's downloads hold: its SHA-256 and Moodle's time (the newest
// when there are several).
func (k *kit) manifestVersion(source string) (sha string, modified int64) {
	dl, closeAll, ok := k.downloads()
	if !ok {
		return "", 0
	}
	defer closeAll()
	man, _ := readManifest(dl)
	for _, e := range man.Files {
		if e.Source == source && e.SHA256 != "" && (sha == "" || e.Modified > modified) {
			sha, modified = e.SHA256, e.Modified
		}
	}
	return sha, modified
}

// graphFigure saves the agent's description of a figure (op figure):
// from is the file, page, kind and text the figure; the version of the
// file is the one the downloads hold, else Moodle's time the last sync
// read. It answers the file's path on Moodle, whose sidecar gets the
// figure.
func (c *call) graphFigure(k *kit, st *graph.Store, ch graphChange, now int64, r *graphResult) (source string, err error) {
	if err := c.graphNodesAllowed(st, ch.From); err != nil {
		return "", err
	}
	it, err := st.Get(c.ctx, ch.From)
	if err != nil {
		return "", err
	}
	if it.Kind != graph.KindFile {
		return "", graph.ErrFigureFile
	}
	source = figureSource(it.URL)
	info := graph.FigureInfo{Page: ch.Page, Kind: ch.Kind, Text: ch.Text, Source: source}
	if source != "" {
		info.SHA256, info.Modified = k.manifestVersion(source)
	}
	id, replaced, err := st.AddFigure(c.ctx, ch.From, info, now)
	r.ID = id
	if replaced {
		r.Replaced = true
	}
	return source, err
}

// figureSidecars writes the saved figures into the sidecars of the files
// at source in the data folder's downloads: only into a sidecar
// moodlemcp wrote and nobody changed since, and the manifest records the
// new sidecar. It answers whether it wrote one.
func (c *call) figureSidecars(k *kit, st *graph.Store, source string) bool {
	if source == "" {
		return false
	}
	dl, closeAll, ok := k.downloads()
	if !ok {
		return false
	}
	defer closeAll()
	figs, err := st.Figures(c.ctx, source)
	if err != nil {
		return false
	}
	man, note := readManifest(dl)
	if note != "" {
		return false
	}
	wrote := false
	for rel, e := range man.Files {
		if e.Source != source || e.Markdown == nil {
			continue
		}
		md := rel + ".md"
		h, _, err := dl.Hash(md)
		if err != nil || h != e.Markdown.SHA256 {
			continue
		}
		old, err := dl.ReadFile(md, maxMarkdownBytes)
		if err != nil {
			continue
		}
		text := sidecarFigures(string(old), figs, e.SHA256)
		if text == string(old) {
			continue
		}
		w, err := dl.Write(md, strings.NewReader(text), maxMarkdownBytes, datadir.Replace)
		if err != nil {
			continue
		}
		e.Markdown.SHA256 = w.SHA256
		man.Files[rel] = e
		wrote = true
	}
	if wrote && writeManifest(dl, man) != nil {
		return false
	}
	return wrote
}

// The figure blocks of a sidecar: a head line, the text quoted, an
// empty line.
var (
	reFigureHead  = regexp.MustCompile(`^> Figure \([a-z]+\), (?:page|slide|sheet) [0-9]+, described by the assistant\b.*:$`)
	reUnitMarker  = regexp.MustCompile(`^<!-- (page|slide|sheet) ([0-9]+) -->$`)
	figureSidecar = "described by the assistant; the page is the source:"
	figureStale   = "described by the assistant for an earlier version of the file (stale); check the page:"
)

// figureStaleFor is whether a figure is stale for the file of SHA-256
// sha: described from another version; without its version known, its
// own mark.
func figureStaleFor(f graph.Figure, sha string) bool {
	if f.SHA256 != "" && sha != "" {
		return f.SHA256 != sha
	}
	return f.Stale
}

// sidecarFigures writes the figures into a sidecar's text (of the file
// of SHA-256 sha): the blocks of an earlier write go, and each figure's
// block follows its page's marker. A figure of a page the text has no
// marker for is left out (the graph keeps it).
func sidecarFigures(text string, figs []graph.Figure, sha string) string {
	lines := strings.SplitAfter(text, "\n")
	var b strings.Builder
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSuffix(lines[i], "\n")
		if reFigureHead.MatchString(l) {
			for i+1 < len(lines) && strings.TrimSuffix(lines[i+1], "\n") != "" {
				i++
			}
			i++ // the empty line that ends the block
			continue
		}
		b.WriteString(lines[i])
		m := reUnitMarker.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		for _, f := range figs {
			if f.Page != n {
				continue
			}
			how := figureSidecar
			if figureStaleFor(f, sha) {
				how = figureStale
			}
			b.WriteString("> Figure (" + f.Kind + "), " + m[1] + " " + m[2] + ", " + how + "\n")
			for t := range strings.SplitSeq(f.Text, "\n") {
				b.WriteString(strings.TrimRight(">"+" "+t, " ") + "\n")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// fileFigure is a saved figure in a moodle_read_file answer.
type fileFigure struct {
	Page  int    `json:"page"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Stale bool   `json:"stale,omitempty"`
	// Source is "assistant": a model described the page; the page is
	// the source.
	Source string `json:"source"`
}

// maxReadFigures caps the figures of one answer.
const maxReadFigures = 10

// readFigures adds the saved figures of the pages an answer covers: a
// text read's range, the pages sent as a PDF, or every page of a file
// sent whole. sha and modified are the version read (either may be
// unknown: "" and 0); a figure is stale when its version is not the one
// read.
func (k *kit) readFigures(ctx context.Context, out *readFileOut) {
	if out.source == "" || out.Entry != "" {
		return
	}
	covers := func(int) bool { return false }
	switch {
	case out.Mode == "read" && out.Text != nil && out.Unit != "" && out.Unit != "line" && out.pagesFrom > 0 && out.Continue == "":
		// A whole range read: its pages without text too.
		covers = func(p int) bool { return p >= out.pagesFrom && p <= out.pagesTo }
	case out.Mode == "read" && out.Text != nil && out.Unit != "" && out.Unit != "line" && out.From > 0:
		covers = func(p int) bool { return p >= out.From && p <= max(out.To, out.From) }
	case len(out.SentPages) > 0:
		covers = func(p int) bool { return slices.Contains(out.SentPages, p) }
	case out.Mode == "original":
		covers = func(int) bool { return true }
	}
	g := k.openFigures(ctx)
	if g == nil {
		return
	}
	defer g.close()
	more := 0
	for _, f := range g.of(out.source) {
		if !covers(f.Page) {
			continue
		}
		if len(out.Figures) == maxReadFigures {
			more++
			continue
		}
		stale := f.Stale
		switch {
		case f.SHA256 != "" && out.sha != "":
			stale = f.SHA256 != out.sha
		case f.Modified > 0 && out.modified > 0:
			stale = f.Modified != out.modified
		}
		out.Figures = append(out.Figures, fileFigure{Page: f.Page, Kind: f.Kind, Text: f.Text, Stale: stale, Source: "assistant"})
	}
	if more > 0 {
		out.Notes = append(slices.Clone(out.Notes), strconv.Itoa(more)+" more saved figures on these pages; read fewer pages to see them")
	}
	if len(out.Figures) > 0 {
		out.Notes = append(slices.Clone(out.Notes), "figures: saved descriptions by an assistant, not the file's text; a stale one was "+
			"made from an earlier version, check the page")
	}
}
