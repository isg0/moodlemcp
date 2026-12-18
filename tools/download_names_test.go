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
}
