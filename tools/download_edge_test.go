// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A download just at its limits (one file of 8 bytes, at most one file
// of 8 bytes, 8 bytes in all) is fetched, not planned only.
func TestDownloadAtItsLimits(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{DownloadLimits: tools.DownloadLimits{FileBytes: 8, Files: 1, TotalBytes: 8}})
	v := download(t, e, `,"sections":["0"],"markdown":false`)
	if v["planOnly"] != nil || statuses(v)[pSyllabus] != "new" || readOn(t, root, pSyllabus) != "syllabus" {
		t.Errorf("at the limits: planOnly %v, statuses %v", v["planOnly"], statuses(v))
	}
}

// Without detail full the answer lists 30 files and counts the rest,
// and lists 20 links and counts the rest.
func TestDownloadCapsItsLines(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	var files []dlFile
	for i := range 35 {
		files = append(files, dlFile{ctx: 809, path: "/", name: fmt.Sprintf("sheet%02d.txt", i), data: "x"})
	}
	mods := []map[string]any{dlModule(e.f, 709, "Sheets", "folder", 809, files...)}
	for i := range 25 {
		id := int64(720 + i)
		mods = append(mods, map[string]any{"id": id, "name": "Link", "instance": id, "modname": "url", "contents": []map[string]any{{
			"type": "url", "filename": "Link", "filepath": "", "filesize": 0, "fileurl": fmt.Sprintf("https://video.example/watch?v=%d", i)}}})
	}
	addGeneral(e, mods...)
	v := download(t, e, `,"sections":["0"],"dryRun":true`)
	if n := len(v["files"].([]any)); n != 30 || v["filesOmitted"] != 6.0 {
		t.Errorf("%d files listed, %v omitted", n, v["filesOmitted"])
	}
	if n := len(v["links"].([]any)); n != 20 || v["linksOmitted"] != 5.0 {
		t.Errorf("%d links listed, %v omitted", n, v["linksOmitted"])
	}
	if n := obj(v["totals"])["link"]; n != 25.0 {
		t.Errorf("%v links in the totals", n)
	}
}

// A download without links has no count of them.
func TestDownloadWithoutLinksCountsNone(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	v := download(t, e, `,"sections":["0"],"dryRun":true`)
	if n, has := obj(v["totals"])["link"]; has {
		t.Errorf("%v links counted", n)
	}
}

// due week takes the sections of assignments due from this very second
// on, and reads the assignments without a problem.
func TestDownloadDueFromNow(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	e.f.Lock(func() { e.f.Assignments[dlCourse][0]["duedate"] = testmoodle.Now })
	v := download(t, e, `,"due":"week","dryRun":true`)
	if st := statuses(v); st[pSheet2] != "new" || st[pSyllabus] != "" {
		t.Errorf("statuses %v", st)
	}
	if v["errors"] != nil {
		t.Errorf("errors %v", v["errors"])
	}
}

// due week in a term without courses answers an empty plan.
func TestDownloadDueInAnEmptyTerm(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	a := e.call(tools.ToolDownload, `{"due":"week","termFrom":"2015-01-01","termTo":"2015-03-01","dryRun":true}`, tools.Confirm{})
	if a.Err != "" || strings.Contains(string(a.Value), `"errors"`) {
		t.Errorf("empty term: %q %s", a.Err, a.Value)
	}
	if n := e.f.Count("mod_assign_get_assignments"); n != 0 {
		t.Errorf("assignments read %d times without a course", n)
	}
}

// since takes a file changed at that very second.
func TestDownloadSinceIsInclusive(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	since := time.Unix(testmoodle.LastWeek, 0).UTC().Format(time.RFC3339)
	v := download(t, e, `,"sections":["0"],"since":"`+since+`","dryRun":true`)
	if statuses(v)[pSyllabus] != "new" {
		t.Errorf("statuses %v", statuses(v))
	}
}

// A module without a context id (older Moodle versions send none) still
// has its files fetched.
func TestDownloadModuleWithoutContextID(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	mod := dlModule(e.f, 709, "Handout", "resource", 809, dlFile{ctx: 809, path: "/", name: "handout.pdf", data: "handout"})
	delete(mod, "contextid")
	addGeneral(e, mod)
	v := download(t, e, `,"sections":["0"],"markdown":false`)
	if p := "downloads/DB/00 General/handout.pdf"; statuses(v)[p] != "new" || readOn(t, root, p) != "handout" {
		t.Errorf("statuses %v", statuses(v))
	}
}

// A zero-width character between spaces in a name leaves one space in
// the folder's name, not two.
func TestDownloadNameWithAZeroWidthCharacter(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	addGeneral(e, dlModule(e.f, 709, "Part \u200b two", "folder", 809, dlFile{ctx: 809, path: "/", name: "a.txt", data: "a"}))
	v := download(t, e, `,"sections":["0"],"dryRun":true`)
	if st := statuses(v); st["downloads/DB/00 General/Part two/a.txt"] != "new" {
		t.Errorf("statuses %v", st)
	}
}

// A dot file changed here and on Moodle: Moodle's version goes beside it
// with the date after the whole name.
func TestDownloadKeepsADotFileBeside(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	f := dlFile{ctx: 809, path: "/", name: ".latexmkrc", data: "v1"}
	mod := dlModule(e.f, 709, "Template", "resource", 809, f)
	mod["contents"].([]map[string]any)[0]["mimetype"] = "application/octet-stream"
	addGeneral(e, mod)
	download(t, e, `,"sections":["0"]`)
	p := "downloads/DB/00 General/.latexmkrc"
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(p)), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	setFile(e, f.filePath(), "v2", testmoodle.Now-3600)
	v := download(t, e, `,"sections":["0"]`)
	if statuses(v)[p] != "kept-local-edit" || readOn(t, root, p+" (moodle 2026-12-11)") != "v2" {
		t.Errorf("statuses %v", statuses(v))
	}
}

// The approval names how many files the download would save, and the
// folder below the approved one that into names.
func TestDownloadApprovalCountsAndNamesInto(t *testing.T) {
	t.Parallel()
	e := approveEnv(t, tools.Options{})
	dir := newFolder(t)
	a := e.call(tools.ToolDownload, toArgs(dir, `,"sections":["0","2"],"into":"Term 1"`), tools.Confirm{})
	if a.Pending == nil {
		t.Fatalf("no approval asked: %+v", a)
	}
	d := a.Pending.Preview.Details
	if fmt.Sprint(d["files"]) != "2" || d["savesInto"] != filepath.Join(dir, "Term 1") {
		t.Errorf("details %v", d)
	}
}
