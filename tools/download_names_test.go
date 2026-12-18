// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// Moodle names with no-break, narrow or doubled spaces and invisible
// characters become folder names with plain single spaces, which a user
// can type as the answer shows them. A tree saved under the old names
// stays in use: nothing is fetched again and no second tree appears.
func TestDownloadFolderNamesHavePlainSpaces(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	e.f.Lock(func() {
		for _, c := range e.f.Courses {
			if c["id"] == int64(dlCourse) || c["id"] == dlCourse {
				c["shortname"] = "DB\u00a0 W26\u200b"
			}
		}
		e.f.Contents[dlCourse][1]["name"] = "Week\u202f1:\u2003Intro\ufeff"
	})
	const (
		plain     = "downloads/DB W26/01 Week 1 Intro/Übungsblätter/Blatt 1.pdf"
		oldCourse = "DB\u00a0 W26\u200b"
		oldSec    = "01 Week\u202f1\u2003Intro\ufeff"
	)
	if st := statuses(download(t, e, ``)); st[plain] != "new" {
		t.Fatalf("plain path: %v", st)
	}
	if readOn(t, root, plain) != "sheet one" {
		t.Error("contents differ")
	}
	// The same files as an older version saved them.
	dl := filepath.Join(root, "downloads")
	if err := os.Rename(filepath.Join(dl, "DB W26", "01 Week 1 Intro"), filepath.Join(dl, "DB W26", oldSec)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dl, "DB W26"), filepath.Join(dl, oldCourse)); err != nil {
		t.Fatal(err)
	}
	manPath := filepath.Join(dl, ".moodlemcp-download.json")
	man, err := os.ReadFile(manPath) //nolint:gosec // the test's own temporary folder
	if err != nil {
		t.Fatal(err)
	}
	old := strings.ReplaceAll(strings.ReplaceAll(string(man), "01 Week 1 Intro", oldSec), `"DB W26/`, `"`+oldCourse+`/`)
	if err := os.WriteFile(manPath, []byte(old), 0o600); err != nil { //nolint:gosec // the test's own temporary folder
		t.Fatal(err)
	}
	reads := fileReads(e.f)
	v := download(t, e, `,"detail":"full"`)
	st := statuses(v)
	if fileReads(e.f) != reads {
		t.Errorf("files under their old names were fetched again: %v", st)
	}
	legacy := "downloads/" + oldCourse + "/" + oldSec + "/Übungsblätter/Blatt 1.pdf"
	if st[legacy] != "unchanged" || st[plain] != "" {
		t.Errorf("statuses with the old tree: %v", st)
	}
	if _, err := os.Stat(filepath.Join(dl, "DB W26")); !os.IsNotExist(err) {
		t.Errorf("a second tree beside the old one: %v", err)
	}
	// The answer names the folder on disk, and a file new on Moodle goes
	// into the old tree too.
	if c := v["courses"].([]any)[0].(map[string]any); c["folder"] != "downloads/"+oldCourse {
		t.Errorf("course folder %q, want the one on disk", c["folder"])
	}
	e.f.AddFile(dlCourse, 990, "Blatt 9.pdf", "application/pdf", []byte("sheet nine"))
	v = download(t, e, ``)
	var added string
	for p, s := range statuses(v) {
		if s == "new" {
			added = p
		}
	}
	if !strings.HasPrefix(added, "downloads/"+oldCourse+"/") || !strings.HasSuffix(added, "Blatt 9.pdf") || readOn(t, root, added) != "sheet nine" {
		t.Errorf("the new file: %q in %v", added, statuses(v))
	}
	if _, err := os.Stat(filepath.Join(dl, "DB W26")); !os.IsNotExist(err) {
		t.Errorf("a new file opened a second tree: %v", err)
	}
	if man, _ := os.ReadFile(manPath); !strings.Contains(string(man), oldCourse+"/") || strings.Contains(string(man), `"DB W26/`) { //nolint:gosec // the test's own temporary folder
		t.Errorf("manifest paths:\n%s", man)
	}
}

// A fresh tree under the plain names wins over an old one: the old names
// are used only while the manifest has nothing under the new ones.
func TestDownloadPlainTreeWinsOverAnOldOne(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	e.f.Lock(func() {
		for _, c := range e.f.Courses {
			if c["id"] == int64(dlCourse) || c["id"] == dlCourse {
				c["shortname"] = "OS\u00a0W26"
			}
		}
	})
	v := download(t, e, ``)
	if c := v["courses"].([]any)[0].(map[string]any); c["folder"] != "downloads/OS W26" {
		t.Errorf("course folder %q", c["folder"])
	}
	// A folder of the old name with a file of the user's (not in the
	// manifest) does not take over.
	if err := os.MkdirAll(filepath.Join(root, "downloads", "OS\u00a0W26"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "downloads", "OS\u00a0W26", "mine.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.f.AddFile(dlCourse, 991, "Blatt 10.pdf", "application/pdf", []byte("ten"))
	st := statuses(download(t, e, ``))
	for p, s := range st {
		if s == "new" && !strings.HasPrefix(p, "downloads/OS W26/") {
			t.Errorf("new file outside the plain tree: %s", p)
		}
	}
	if len(st) == 0 {
		t.Error("no new file listed")
	}
}
