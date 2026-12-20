// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// addGeneral adds resources to the download course's first section.
func addGeneral(e *env, mods ...map[string]any) {
	e.f.Lock(func() {
		s := e.f.Contents[dlCourse][0]
		s["modules"] = append(s["modules"].([]map[string]any), mods...)
	})
}

// A PDF changed here and on Moodle: Moodle's version saved beside it
// gets its own sidecar.
func TestDownloadMarkdownOfAVersionSavedBeside(t *testing.T) {
	t.Parallel()
	e, root, syl := mdEnv(t)
	download(t, e, `,"sections":["0"]`)
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(pSyllabus)), figurePDF("my own notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	setFile(e, syl, string(figurePDF("Syllabus version two")), testmoodle.Now-3600)
	v := download(t, e, `,"sections":["0"]`)
	beside := "downloads/DB/00 General/syllabus (moodle 2026-12-11).pdf"
	if statuses(v)[pSyllabus] != "kept-local-edit" {
		t.Fatalf("statuses %v", statuses(v))
	}
	if md := readOn(t, root, beside+".md"); !strings.Contains(md, "# syllabus (moodle 2026-12-11).pdf\n") || !strings.Contains(md, "Syllabus version two") {
		t.Errorf("sidecar of the version beside:\n%s", md)
	}
	if num(mdCounts(t, v), "written") != 1 {
		t.Errorf("counts %v", v["markdown"])
	}
}

// The header has a Notes line only when the reader noted something: a
// scan says it has no text, a PDF of text says nothing.
func TestDownloadMarkdownNotesOnlyWhenThereAreSome(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	addGeneral(e, dlModule(e.f, 709, "Scan", "resource", 809, dlFile{ctx: 809, path: "/", name: "scan.pdf", data: string(figurePDF("[figure]"))}))
	download(t, e, `,"sections":["0"]`)
	if md := readOn(t, root, pSyllabusMD); strings.Contains(md, "- Notes:") {
		t.Errorf("a Notes line without notes:\n%s", md)
	}
	if md := readOn(t, root, "downloads/DB/00 General/scan.pdf.md"); !strings.Contains(md, "- Notes: no text found") {
		t.Errorf("the scan's note is missing:\n%s", md)
	}
}

// Without detail full the answer lists at most ten skipped sidecars; the
// count has them all.
func TestDownloadMarkdownListsTenSkipped(t *testing.T) {
	t.Parallel()
	e, _, _ := mdEnv(t)
	var mods []map[string]any
	for i := range 11 {
		id := int64(710 + i)
		mods = append(mods, dlModule(e.f, id, fmt.Sprintf("Broken %d", i), "resource", id+100,
			dlFile{ctx: id + 100, path: "/", name: fmt.Sprintf("broken%02d.pdf", i), data: "not a pdf"}))
	}
	addGeneral(e, mods...)
	v := download(t, e, `,"sections":["0"]`)
	if n := len(skipped(v)); n != 10 {
		t.Errorf("%d skipped listed, want 10", n)
	}
	if c := mdCounts(t, v); num(c, "skipped") != 11 || num(c, "written") != 1 {
		t.Errorf("counts %v", c)
	}
}

// A sidecar whose path is just at the limit of a path's length is
// written; one character more and it is skipped with a reason.
func TestDownloadMarkdownAtThePathLimit(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	// Names are capped at datadir.MaxNameBytes: a subfolder makes the path
	// long enough.
	const dir = "DB/00 General/Folder/"
	sub := strings.Repeat("s", 100) + "/"
	room := datadir.MaxPathRunes - len(dir) - len(sub) - len(".pdf.md")
	fits := strings.Repeat("a", room) + ".pdf"
	over := strings.Repeat("b", room+1) + ".pdf"
	pdf := string(figurePDF("A page of text"))
	addGeneral(e, dlModule(e.f, 709, "Folder", "folder", 809,
		dlFile{ctx: 809, path: "/" + sub, name: fits, data: pdf},
		dlFile{ctx: 809, path: "/" + sub, name: over, data: pdf}))
	v := download(t, e, `,"sections":["0"]`)
	if md := readOn(t, root, "downloads/"+dir+sub+fits+".md"); !strings.Contains(md, "A page of text") {
		t.Errorf("sidecar at the limit:\n%s", md)
	}
	if r := skipped(v)["downloads/"+dir+sub+over]; !strings.Contains(r, "too long") {
		t.Errorf("over the limit: %q (all %v, statuses %v)", r, skipped(v), statuses(v))
	}
}
