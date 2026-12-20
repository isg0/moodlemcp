// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/graph"
	"github.com/isg0/moodlemcp/moodle"
)

// figureKit is a kit with a data folder whose downloads hold files (their
// manifest entries) and sidecars that count pages (by file name).
func figureKit(t *testing.T, files map[string]manifestEntry, pages map[string]int) *kit {
	t.Helper()
	root := t.TempDir()
	reg, err := New(moodle.New(nil), Options{DataDir: root, DownloadFolder: "downloads"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "downloads")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for rel, n := range pages {
		text := "# " + rel + "\n\n- Pages: " + strconv.Itoa(n) + "\n\n<!-- page 1 -->\n"
		e := files[rel]
		if e.Markdown.SHA256 == "" {
			e.Markdown.SHA256 = sha([]byte(text))
		}
		if err := os.WriteFile(filepath.Join(dir, rel+".md"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	man, err := json.Marshal(manifest{Version: 1, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, datadir.ManifestName), man, 0o600); err != nil {
		t.Fatal(err)
	}
	return &kit{reg: reg}
}

// The version of a file is the newest of its downloaded copies: not
// another file's, and not one without a hash. The manifest is a map, so
// each case runs often enough to meet every order.
func TestManifestVersionIsTheNewestCopy(t *testing.T) {
	t.Parallel()
	k := figureKit(t, map[string]manifestEntry{
		"old.pdf":     {Source: "/1/a", SHA256: "aa", Modified: 100},
		"new.pdf":     {Source: "/1/a", SHA256: "bb", Modified: 200},
		"other.pdf":   {Source: "/9/x", SHA256: "cc", Modified: 900},
		"no-hash.pdf": {Source: "/1/a", Modified: 950},
	}, nil)
	for range 30 {
		if sha, mod := k.manifestVersion("/1/a"); sha != "bb" || mod != 200 {
			t.Fatalf("version %q of %d, want bb of 200", sha, mod)
		}
	}
	if sha, mod := k.manifestVersion("/1/none"); sha != "" || mod != 0 {
		t.Errorf("a file never downloaded: %q %d", sha, mod)
	}
}

// The page count comes from the sidecar of the newest copy (the first by
// name of two alike), and only from one made of the version at hand and
// left as moodlemcp wrote it.
func TestFigurePagesFromTheSidecar(t *testing.T) {
	t.Parallel()
	side := func(from, sha string) *sidecarEntry { return &sidecarEntry{Version: 1, From: from, SHA256: sha} }
	k := figureKit(t, map[string]manifestEntry{
		"a.pptx":       {Source: "/1/a", SHA256: "aa", Modified: 100, Markdown: side("aa", "")},
		"b.pptx":       {Source: "/1/a", SHA256: "bb", Modified: 200, Markdown: side("bb", "")},
		"c.pptx":       {Source: "/1/a", SHA256: "bb", Modified: 200, Markdown: side("bb", "")},
		"d.pptx":       {Source: "/9/x", SHA256: "dd", Modified: 900, Markdown: side("dd", "")},
		"no-hash.pptx": {Source: "/1/a", Modified: 950, Markdown: side("", "")},
		"stale.pptx":   {Source: "/1/stale", SHA256: "ee", Modified: 100, Markdown: side("before", "")},
		"edited.pptx":  {Source: "/1/edited", SHA256: "ff", Modified: 100, Markdown: side("ff", "another")},
	}, map[string]int{"a.pptx": 3, "b.pptx": 7, "c.pptx": 9, "d.pptx": 11, "no-hash.pptx": 13, "stale.pptx": 15, "edited.pptx": 17})
	c := &call{ctx: t.Context()}
	for range 30 {
		if n, ok := c.figurePages(k, "/1/a"); !ok || n != 7 {
			t.Fatalf("%d pages (known: %v), want 7", n, ok)
		}
	}
	for _, source := range []string{"/1/stale", "/1/edited", "/1/none", ""} {
		if n, ok := c.figurePages(k, source); ok {
			t.Errorf("%q: %d pages, want unknown", source, n)
		}
	}
}

// withFigure saves one figure of the file at /1/a into the kit's graph.
func withFigure(t *testing.T, k *kit, sha string, modified int64) {
	t.Helper()
	st, err := k.openGraph(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if _, err := st.Write(t.Context(), 1000, func(y *graph.Sync) {
		y.Node(graph.Node{ID: "file:1", Kind: graph.KindFile, Label: "a.pdf", CourseID: 1})
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddFigure(t.Context(), "file:1", graph.FigureInfo{Page: 2, Kind: "plot", Text: "a curve", SHA256: sha, Modified: modified, Source: "/1/a"}, 1000); err != nil {
		t.Fatal(err)
	}
}

// A download tells figures the version it fetched: for a file the user
// changed that is the copy put beside it. A file it did not fetch marks
// nothing stale.
func TestFigureVersionsAfterADownload(t *testing.T) {
	t.Parallel()
	man := &manifest{Files: map[string]manifestEntry{
		"a.pdf":          {Source: "/1/a", SHA256: "aa", Modified: 100},
		"a (moodle).pdf": {Source: "/1/a", SHA256: "bb", Modified: 200},
	}}
	for name, c := range map[string]struct {
		it   dlItem
		want bool
	}{
		"kept, new copy beside it": {dlItem{rel: "a.pdf", status: dlKept, sibling: "a (moodle).pdf", written: 5}, true},
		"same version fetched":     {dlItem{rel: "a.pdf", status: dlNew, written: 5}, false},
		"not fetched":              {dlItem{rel: "a (moodle).pdf", status: dlUnchanged}, false},
		"not in the manifest":      {dlItem{rel: "b.pdf", status: dlNew, written: 5}, false},
	} {
		k := figureKit(t, nil, nil)
		withFigure(t, k, "aa", 100)
		g := k.openFigures(t.Context())
		g.versions(man, []*dlItem{&c.it})
		if figs := g.of("/1/a"); len(figs) != 1 || figs[0].Stale != c.want {
			t.Errorf("%s: %+v, want stale %v", name, figs, c.want)
		}
		g.close()
	}
}

// Without a hash on either side a figure is stale when Moodle's times
// differ; when one of them is unknown its mark stays. The answer notes
// what figures are once, and nothing when there are none.
func TestReadFiguresStaleByTime(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		sha                string
		modified, readTime int64
		want               bool
	}{
		"another time":        {"", 100, 200, true},
		"the same time":       {"", 100, 100, false},
		"read without a time": {"", 100, 0, false},
		"saved without one":   {"aa", 0, 200, false},
	} {
		k := figureKit(t, nil, nil)
		withFigure(t, k, c.sha, c.modified)
		out := readFileOut{source: "/1/a", Mode: "original", modified: c.readTime}
		k.readFigures(t.Context(), &out)
		if len(out.Figures) != 1 || out.Figures[0].Stale != c.want || len(out.Notes) != 1 {
			t.Errorf("%s: figures %+v, notes %q", name, out.Figures, out.Notes)
		}
		none := readFileOut{source: "/1/b", Mode: "original"}
		k.readFigures(t.Context(), &none)
		if len(none.Figures) != 0 || len(none.Notes) != 0 {
			t.Errorf("%s: another file has %+v, notes %q", name, none.Figures, none.Notes)
		}
	}
}

// A figure block that ends the text without an empty line is taken out
// whole.
func TestSidecarFiguresBlockAtTheEnd(t *testing.T) {
	t.Parallel()
	with := sidecarFigures("<!-- page 1 -->\n", []graph.Figure{{Page: 1, Kind: "plot", Text: "a\nb"}}, "")
	for cut := range 3 {
		if got := sidecarFigures(with[:len(with)-cut], nil, ""); got != "<!-- page 1 -->\n" {
			t.Errorf("cut by %d bytes: %q", cut, got)
		}
	}
}
