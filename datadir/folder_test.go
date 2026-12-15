// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/datadir"
)

// realTemp is a new temporary folder by its real path (macOS puts
// TMPDIR behind a symlink).
func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A folder the user approves must be an absolute path to an existing
// folder, reached through no symlink, and never the file system's root,
// the home folder itself or a system folder.
func TestFolderRules(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	ok := filepath.Join(base, "course")
	if err := os.Mkdir(ok, 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := datadir.Folder(ok + string(filepath.Separator) + ".")
	if err != nil || got != ok {
		t.Fatalf("Folder(%s) = %q, %v", ok, got, err)
	}
	cases := map[string]string{
		"relative": "course",
		"missing":  filepath.Join(base, "missing"),
		"a file":   file,
		"empty":    "",
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(base, "link")
		if err := os.Symlink(ok, link); err != nil {
			t.Fatal(err)
		}
		cases["a symlink"] = link
		cases["below a symlink"] = filepath.Join(link, ".")
		inner := filepath.Join(ok, "inner")
		if err := os.Mkdir(inner, 0o750); err != nil {
			t.Fatal(err)
		}
		cases["a symlink on the way"] = filepath.Join(link, "inner")
		cases["root"] = "/"
		cases["etc"] = "/etc"
		cases["below usr"] = "/usr/share"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if resolved, err := filepath.EvalSymlinks(home); err == nil {
			cases["home"] = resolved
		}
	}
	for name, p := range cases {
		if _, err := datadir.Folder(p); !errors.Is(err, datadir.ErrFolder) {
			t.Errorf("%s (%s): %v, want ErrFolder", name, p, err)
		}
	}
}

// OpenFolder opens an approved folder; the folder it opened is the one
// checked.
func TestOpenFolder(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	d, err := datadir.OpenFolder(base)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if _, err := d.Write("a/b.txt", strings.NewReader("hi"), 10, datadir.Create); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(base, "a", "b.txt")); err != nil || string(b) != "hi" { //nolint:gosec // the test's own folder
		t.Fatalf("%q %v", b, err)
	}
	if _, err := datadir.OpenFolder("relative"); !errors.Is(err, datadir.ErrFolder) {
		t.Errorf("relative: %v", err)
	}
}
