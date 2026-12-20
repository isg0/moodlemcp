// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// figureEnv is mdEnv with the syllabus downloaded (its sidecar written)
// and the course synced into the graph; it answers the syllabus's file
// node id and its link.
func figureEnv(t *testing.T) (e *env, root, fileID, link string) {
	t.Helper()
	e, root, syl := mdEnv(t)
	download(t, e, `,"sections":["0"]`)
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	for _, h := range list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"syllabus"}`)["hits"]) {
		if m := obj(h); m["kind"] == "file" {
			fileID, _ = m["id"].(string)
		}
	}
	if fileID == "" {
		t.Fatal("no file node of the syllabus")
	}
	return e, root, fileID, e.f.URL() + testmoodle.FileScript + (&url.URL{Path: syl}).EscapedPath()
}

// writeFigure runs one change of moodle_graph_write and answers its
// result.
func writeFigure(t *testing.T, e *env, change map[string]any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"changes": []any{change}})
	v := graphCall(t, e, tools.ToolGraphWrite, string(b))
	return obj(list(v["results"])[0])
}

// readFigures runs moodle_read_file and answers its figures.
func readFigures(t *testing.T, e *env, link, args string) []any {
	t.Helper()
	a := e.call(tools.ToolReadFile, `{"courseId":13,"fileUrl":"`+link+`"`+args+`}`, tools.Confirm{})
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); a.Err != "" || err != nil {
		t.Fatalf("moodle_read_file %s: %s %v", args, a.Err, err)
	}
	if f, ok := v["figures"]; ok {
		return list(f)
	}
	return nil
}

func TestGraphFigureSidecarReadAndStale(t *testing.T) {
	t.Parallel()
	e, root, fileID, link := figureEnv(t)
	r := writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": 2, "kind": "graph",
		"text": "Nodes A, B, C\n\nEdges: A->B, B->C\n<b>not HTML</b>"})
	if r["ok"] != true || r["replaced"] != nil || r["created"] != true || r["sidecar"] != true || r["note"] != nil ||
		!strings.HasPrefix(r["id"].(string), "figure:") {
		t.Fatalf("first write: %v", r)
	}
	head := "<!-- page 2 -->\n> Figure (graph), page 2, described by the assistant; the page is the source:\n"
	md := readOn(t, root, pSyllabusMD)
	if !strings.Contains(md, head+"> Nodes A, B, C\n>\n> Edges: A->B, B->C\n> <b>not HTML</b>\n\n> Page 2 is mostly a figure") {
		t.Fatalf("sidecar:\n%s", md)
	}
	// The page's hint now says to check the saved description.
	if !strings.Contains(md, `"pages":"2"} to check the figure description saved above against it.`) || strings.Contains(md, "then save what it shows") {
		t.Errorf("hint with a saved figure:\n%s", md)
	}
	// The manifest records the sidecar as written: a later download
	// keeps it as moodlemcp's own.
	if sum := manifestFile(t, root, mSyllabus)["markdown"].(map[string]any)["sha256"]; sum != sha256Hex(md) {
		t.Errorf("manifest sidecar %v", sum)
	}
	// Written again: replaced, once in the sidecar.
	r = writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": 2, "kind": "graph", "text": "Nodes A, B\nEdge: A->B"})
	md = readOn(t, root, pSyllabusMD)
	if r["replaced"] != true || r["created"] != nil || r["sidecar"] != true || strings.Count(md, "> Figure (") != 1 || strings.Contains(md, "B->C") ||
		!strings.Contains(md, "> Edge: A->B\n") {
		t.Fatalf("replace: %v\n%s", r, md)
	}
	// A download with nothing new keeps the sidecar (and its figure).
	v := download(t, e, `,"sections":["0"]`)
	if c := mdCounts(t, v); num(c, "unchanged") != 1 || readOn(t, root, pSyllabusMD) != md {
		t.Errorf("unchanged download: %v", c)
	}
	// Search finds the figure's text.
	hits := list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"Edge"}`)["hits"])
	if len(hits) != 1 || obj(hits[0])["kind"] != "figure" || obj(hits[0])["in"] != "syllabus.pdf" {
		t.Errorf("search: %v", hits)
	}
	// moodle_read_file: the pages sent carry the figure; another page
	// and the outline do not.
	figs := readFigures(t, e, link, `,"as":"original","pages":"2"`)
	if len(figs) != 1 || obj(figs[0])["kind"] != "graph" || obj(figs[0])["source"] != "assistant" || obj(figs[0])["stale"] != nil ||
		obj(figs[0])["page"] != 2.0 || obj(figs[0])["text"] != "Nodes A, B\nEdge: A->B" {
		t.Fatalf("read figures %v", figs)
	}
	if figs := readFigures(t, e, link, `,"pages":"1"`); figs != nil {
		t.Errorf("page 1 read: %v", figs)
	}
	if figs := readFigures(t, e, link, `,"pages":"1-2"`); len(figs) != 1 {
		t.Errorf("pages 1-2 read: %v", figs)
	}
	if figs := readFigures(t, e, link, `,"mode":"outline"`); figs != nil {
		t.Errorf("outline: %v", figs)
	}
	if figs := readFigures(t, e, link, `,"as":"original"`); len(figs) != 1 {
		t.Errorf("the whole file: %v", figs)
	}
	// The file changes on Moodle: the read marks the figure stale, the
	// download regenerates the sidecar with the figure marked, never
	// dropped.
	syl := dlFile{ctx: 801, path: "/", name: "syllabus.pdf"}.filePath()
	setFile(e, syl, string(figurePDF("Course syllabus, new\nWeek one: trees", "[figure]")), testmoodle.Now-3600)
	if figs := readFigures(t, e, link, `,"as":"original","pages":"2"`); len(figs) != 1 || obj(figs[0])["stale"] != true {
		t.Fatalf("read after the change: %v", figs)
	}
	download(t, e, `,"sections":["0"]`)
	md = readOn(t, root, pSyllabusMD)
	if !strings.Contains(md, "trees") || !strings.Contains(md, "<!-- page 2 -->\n> Figure (graph), page 2, described by the assistant for an "+
		"earlier version of the file (stale); check the page:\n> Nodes A, B\n") {
		t.Fatalf("regenerated sidecar:\n%s", md)
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+r["id"].(string)+`"}`)
	if node := obj(q["node"]); node["stale"] != true {
		t.Errorf("node after the download: %v", node)
	}
	// The node answer carries the whole figure, not only its cut label.
	if f := obj(q["figure"]); f["page"] != 2.0 || f["kind"] != "graph" || f["stale"] != true || f["text"] != "Nodes A, B\nEdge: A->B" ||
		f["file"] != fileID {
		t.Errorf("figure of the node answer: %v", q["figure"])
	}
	if q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+fileID+`"}`); q["figure"] != nil {
		t.Errorf("a file node answers a figure: %v", q["figure"])
	}
	// Described again from the new version: fresh everywhere.
	writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": 2, "kind": "graph", "text": "Tree: A over B"})
	if md := readOn(t, root, pSyllabusMD); !strings.Contains(md, head+"> Tree: A over B\n\n") || strings.Contains(md, "stale") {
		t.Errorf("sidecar after a new description:\n%s", md)
	}
	// The export shows the figure on the file's note.
	graphCall(t, e, tools.ToolGraphExport, `{"formats":["obsidian"]}`)
	note, err := os.ReadFile(filepath.Join(root, "graph", "export", "obsidian", "file", "syllabus.pdf.md")) //nolint:gosec // the test's folder
	if err != nil || !strings.Contains(string(note), "## Figures") || !strings.Contains(string(note), "```text\nTree: A over B\n```") {
		t.Errorf("export note %v:\n%s", err, note)
	}
	// Removed: gone from the sidecar, the answers and the search.
	r = writeFigure(t, e, map[string]any{"op": "remove", "from": r["id"]})
	if r["removed"] != true || r["sidecar"] != true {
		t.Fatalf("remove: %v", r)
	}
	if md := readOn(t, root, pSyllabusMD); strings.Contains(md, "> Figure (") || !strings.Contains(md, "<!-- page 2 -->\n> Page 2 is mostly") ||
		!strings.Contains(md, `"pages":"2"}, then save what it shows with moodle_graph_write op "figure".`) || strings.Contains(md, "saved above") {
		t.Errorf("sidecar after remove:\n%s", md)
	}
	if figs := readFigures(t, e, link, `,"as":"original","pages":"2"`); figs != nil {
		t.Errorf("read after remove: %v", figs)
	}
	if hits := list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"Tree"}`)["hits"]); len(hits) != 0 {
		t.Errorf("search after remove: %v", hits)
	}
}

func TestGraphFigureRefusesBadInput(t *testing.T) {
	t.Parallel()
	e, root, fileID, _ := figureEnv(t)
	before := readOn(t, root, pSyllabusMD)
	section := ""
	for _, h := range list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"General"}`)["hits"]) {
		if m := obj(h); m["kind"] == "section" {
			section, _ = m["id"].(string)
		}
	}
	for _, c := range []struct {
		change map[string]any
		want   string
	}{
		{map[string]any{"op": "figure", "from": fileID, "page": 1, "kind": "covers", "text": "x"}, "kind of a figure"},
		{map[string]any{"op": "figure", "from": fileID, "page": 1, "kind": "table", "text": " "}, "text must hold"},
		{map[string]any{"op": "figure", "from": fileID, "kind": "table", "text": "x"}, "page must be"},
		{map[string]any{"op": "figure", "from": section, "page": 1, "kind": "table", "text": "x"}, "from must be a file"},
		{map[string]any{"op": "figure", "from": "file:999/none.pdf", "page": 1, "kind": "table", "text": "x"}, "no node"},
	} {
		if r := writeFigure(t, e, c.change); r["ok"] == true || !strings.Contains(r["error"].(string), c.want) {
			t.Errorf("%v: %v", c.change, r)
		}
	}
	// The schema refuses a page below 1 and a text over the cap.
	for _, args := range []string{
		`{"changes":[{"op":"figure","from":"` + fileID + `","page":0,"kind":"table","text":"x"}]}`,
		`{"changes":[{"op":"figure","from":"` + fileID + `","page":1,"kind":"table","text":"` + strings.Repeat("x", 8193) + `"}]}`,
	} {
		if a := e.call(tools.ToolGraphWrite, args, tools.Confirm{}); a.Err == "" {
			var v map[string]any
			_ = json.Unmarshal(a.Value, &v)
			if obj(list(v["results"])[0])["ok"] == true {
				t.Errorf("taken: %.80s", args)
			}
		}
	}
	if readOn(t, root, pSyllabusMD) != before {
		t.Error("a refused figure changed the sidecar")
	}
}

func sha256Hex(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func TestGraphFigureReadCap(t *testing.T) {
	t.Parallel()
	e, _, fileID, link := figureEnv(t)
	var changes []any
	for _, page := range []int{1, 2} {
		for _, kind := range []string{"diagram", "graph", "plot", "formula", "table", "image"} {
			changes = append(changes, map[string]any{"op": "figure", "from": fileID, "page": page, "kind": kind, "text": kind})
		}
	}
	b, _ := json.Marshal(map[string]any{"changes": changes})
	if v := graphCall(t, e, tools.ToolGraphWrite, string(b)); v["applied"] != 12.0 {
		t.Fatalf("write: %v", v)
	}
	a := e.call(tools.ToolReadFile, `{"courseId":13,"fileUrl":"`+link+`","as":"original"}`, tools.Confirm{})
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	if figs := list(v["figures"]); len(figs) != 10 || !strings.Contains(strings.Join(strs(v["notes"]), "|"), "2 more saved figures") {
		t.Errorf("figures %d, notes %v", len(figs), v["notes"])
	}
}

func TestGraphFigureLeavesTheUsersSidecar(t *testing.T) {
	t.Parallel()
	e, root, fileID, _ := figureEnv(t)
	fig := map[string]any{"op": "figure", "from": fileID, "page": 2, "kind": "table", "text": "| a | b |"}
	if r := writeFigure(t, e, fig); r["sidecar"] != true {
		t.Fatalf("write: %v", r)
	}
	// The same figure again changes nothing in the sidecar.
	if r := writeFigure(t, e, fig); r["sidecar"] != false || r["replaced"] != true || r["created"] != nil {
		t.Errorf("same figure again: %v", r)
	}
	// The user edits the sidecar: moodlemcp leaves it.
	p := filepath.Join(root, filepath.FromSlash(pSyllabusMD))
	if err := os.WriteFile(p, []byte("my notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fig["text"] = "| c | d |"
	if r := writeFigure(t, e, fig); r["ok"] != true || r["sidecar"] != false || readOn(t, root, pSyllabusMD) != "my notes\n" {
		t.Errorf("user's sidecar: %v %q", r, readOn(t, root, pSyllabusMD))
	}
}

func TestGraphFigureWithoutDownloads(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	id := ""
	for _, h := range list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"folien"}`)["hits"]) {
		if m := obj(h); m["kind"] == "file" {
			id, _ = m["id"].(string)
		}
	}
	r := writeFigure(t, e, map[string]any{"op": "figure", "from": id, "page": 1, "kind": "image", "text": "a photo"})
	// Not downloaded: the page count is unknown, so any page is taken
	// with a note.
	if r["ok"] != true || r["sidecar"] != false || r["created"] != true || !strings.Contains(r["note"].(string), "page count is unknown") {
		t.Fatalf("write: %v", r)
	}
	if r := writeFigure(t, e, map[string]any{"op": "figure", "from": id, "page": 99, "kind": "image", "text": "a photo"}); r["ok"] != true {
		t.Errorf("page 99 of a file of unknown pages: %v", r)
	}
	if _, err := os.Stat(filepath.Join(root, "downloads")); !os.IsNotExist(err) {
		t.Errorf("a figure made the download folder: %v", err)
	}
}

// A figure on a page the file does not have is refused, item by item,
// when the page count is known: from the sidecar's header, or without a
// sidecar from the PDF's page tree. The last page is taken.
func TestGraphFigurePageBeyondTheFile(t *testing.T) {
	t.Parallel()
	for _, sidecar := range []bool{true, false} {
		t.Run(map[bool]string{true: "sidecar", false: "page tree"}[sidecar], func(t *testing.T) {
			t.Parallel()
			e, root, _ := mdEnv(t)
			md := ""
			if !sidecar {
				md = `,"markdown":false`
			}
			download(t, e, `,"sections":["0"]`+md)
			graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
			fileID := ""
			for _, h := range list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"syllabus"}`)["hits"]) {
				if m := obj(h); m["kind"] == "file" {
					fileID, _ = m["id"].(string)
				}
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(pSyllabusMD))); (err == nil) != sidecar {
				t.Fatalf("sidecar there: %v", err)
			}
			b, _ := json.Marshal(map[string]any{"changes": []any{
				map[string]any{"op": "figure", "from": fileID, "page": 3, "kind": "graph", "text": "x"},
				map[string]any{"op": "figure", "from": fileID, "page": 99, "kind": "graph", "text": "x"},
				map[string]any{"op": "figure", "from": fileID, "page": 2, "kind": "graph", "text": "x"},
			}})
			v := graphCall(t, e, tools.ToolGraphWrite, string(b))
			res := list(v["results"])
			for i := range 2 {
				if r := obj(res[i]); r["ok"] == true || !strings.Contains(r["error"].(string), "it has 2 pages") {
					t.Errorf("change %d: %v", i, r)
				}
			}
			if r := obj(res[2]); r["ok"] != true || r["note"] != nil || v["applied"] != 1.0 {
				t.Errorf("page 2: %v", v)
			}
		})
	}
}

// A PDF changed in the data folder since the download is not the version
// the manifest names, so its page tree says nothing about Moodle's file:
// a figure on any page is saved with the note that the page could not be
// checked, never refused on a count read from the user's copy.
func TestGraphFigurePagesOfAChangedPDFAreUnknown(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	download(t, e, `,"sections":["0"],"markdown":false`)
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	fileID := ""
	for _, h := range list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"syllabus"}`)["hits"]) {
		if m := obj(h); m["kind"] == "file" {
			fileID, _ = m["id"].(string)
		}
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(pSyllabus)), []byte("%PDF-1.4 edited here"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": 99, "kind": "graph", "text": "x"})
	if r["ok"] != true || !strings.Contains(fmt.Sprint(r["note"]), "page count is unknown") {
		t.Errorf("figure on a changed PDF: %v", r)
	}
}

// A sidecar in a folder the user made read-only cannot take a figure: the
// figure is still saved in the graph, and the result says the sidecar
// was not written, so the agent does not tell the user it is in the file.
func TestGraphFigureSidecarInAReadOnlyFolder(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("folder permissions do not hold on Windows or for root")
	}
	e, root, fileID, _ := figureEnv(t)
	md := filepath.Join(root, filepath.FromSlash(pSyllabusMD))
	before, err := os.ReadFile(md) //nolint:gosec // the test's own temporary folder
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(md)
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // the test's own temporary folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // let the temporary folder be removed
	r := writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": 1, "kind": "graph", "text": "a tree"})
	if r["ok"] != true || r["sidecar"] != false {
		t.Errorf("figure with a read-only sidecar folder: %v", r)
	}
	if after, err := os.ReadFile(md); err != nil || !bytes.Equal(after, before) { //nolint:gosec // the test's own temporary folder
		t.Errorf("the sidecar changed: %v", err)
	}
}

// A figure saved before the file was downloaded or read has no version;
// the next download or read gives it the version at hand, so a later
// change of the file marks it stale.
func TestGraphFigureTakesItsVersionLater(t *testing.T) {
	t.Parallel()
	for _, via := range []string{"download", "read"} {
		t.Run(via, func(t *testing.T) {
			t.Parallel()
			e, _, syl := mdEnv(t)
			graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
			fileID := ""
			for _, h := range list(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"syllabus"}`)["hits"]) {
				if m := obj(h); m["kind"] == "file" {
					fileID, _ = m["id"].(string)
				}
			}
			link := e.f.URL() + testmoodle.FileScript + (&url.URL{Path: syl}).EscapedPath()
			r := writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": 2, "kind": "plot", "text": "a curve"})
			if r["ok"] != true {
				t.Fatalf("write: %v", r)
			}
			touch := func() {
				t.Helper()
				if via == "download" {
					download(t, e, `,"sections":["0"]`)
				} else {
					readFigures(t, e, link, `,"pages":"1"`)
				}
			}
			stale := func() any {
				t.Helper()
				return obj(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+r["id"].(string)+`"}`)["figure"])["stale"]
			}
			touch()
			if s := stale(); s != nil {
				t.Fatalf("stale after the first %s: %v", via, s)
			}
			setFile(e, syl, string(figurePDF("Course syllabus, new\nWeek one: trees", "[figure]")), testmoodle.Now-3600)
			if via == "read" {
				// The read answers the figure stale against the version it read.
				if figs := readFigures(t, e, link, `,"as":"original","pages":"2"`); len(figs) != 1 || obj(figs[0])["stale"] != true {
					t.Errorf("read after the change: %v", figs)
				}
				return
			}
			touch()
			if s := stale(); s != true {
				t.Errorf("not stale after the file changed: %v", s)
			}
		})
	}
}
