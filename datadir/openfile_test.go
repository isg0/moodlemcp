// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir_test

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/isg0/moodlemcp/datadir"
)

// TestOpenFile: what a hand-in sends comes only from a regular file inside
// the folder.
func TestOpenFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	d, err := datadir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := os.WriteFile(filepath.Join(root, "sheet.pdf"), []byte("answers"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, size, err := d.OpenFile("sheet.pdf")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	if string(b) != "answers" || size != 7 || err != nil {
		t.Errorf("read %q, size %d, %v", b, size, err)
	}
	if err := f.Close(); err != nil {
		t.Error(err)
	}

	refused := map[string]error{"none.pdf": fs.ErrNotExist, "../sheet.pdf": datadir.ErrPath}
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.pdf")); err == nil {
		refused["link.pdf"] = datadir.ErrSymlink
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	for rel, want := range refused {
		if f, _, err := d.OpenFile(rel); f != nil || !errors.Is(err, want) {
			t.Errorf("OpenFile(%q) = %v, %v, want %v", rel, f, err, want)
		}
	}
}

// TestOpenFileWithoutPermission: a file that is there but cannot be opened
// is an error, not an empty file.
func TestOpenFileWithoutPermission(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("the permission does not hold here")
	}
	root := t.TempDir()
	d, err := datadir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := os.WriteFile(filepath.Join(root, "locked.pdf"), []byte("x"), 0); err != nil {
		t.Fatal(err)
	}
	if f, _, err := d.OpenFile("locked.pdf"); f != nil || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("OpenFile = %v, %v, want a permission error", f, err)
	}
}
