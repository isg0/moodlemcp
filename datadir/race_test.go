// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/datadir"
)

// meanwhile is a reader that runs act once before it gives its data:
// something changes the folder while Write copies.
type meanwhile struct {
	r   io.Reader
	act func()
}

func (m *meanwhile) Read(p []byte) (int, error) {
	if m.act != nil {
		m.act()
		m.act = nil
	}
	return m.r.Read(p)
}

// A file that appears, or a target that turns into a folder or a link,
// while Write copies is never overwritten or followed: Create says the
// file exists, Replace refuses the folder and the link, and no
// temporary file stays behind.
func TestWriteRefusesWhatAppearedMeanwhile(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	base := t.TempDir()
	d, err := datadir.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	write := func(rel string, mode datadir.Mode, act func()) error {
		_, err := d.Write(rel, &meanwhile{r: strings.NewReader("new"), act: act}, 100, mode)
		return err
	}
	if err := write("a.txt", datadir.Create, func() { _ = os.WriteFile(filepath.Join(base, "a.txt"), []byte("theirs"), 0o600) }); !errors.Is(err, datadir.ErrExist) {
		t.Errorf("create: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(base, "a.txt")); string(b) != "theirs" { //nolint:gosec // the test's own temporary folder
		t.Errorf("the file that appeared was changed: %q", b)
	}
	if err := write("b.txt", datadir.Replace, func() { _ = os.Mkdir(filepath.Join(base, "b.txt"), 0o700) }); !errors.Is(err, datadir.ErrPath) {
		t.Errorf("replace by a folder: %v", err)
	}
	if err := write("c.txt", datadir.Replace, func() { _ = os.Symlink(filepath.Join(base, "a.txt"), filepath.Join(base, "c.txt")) }); !errors.Is(err, datadir.ErrSymlink) {
		t.Errorf("replace by a link: %v", err)
	}
	ents, _ := os.ReadDir(base)
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Errorf("temporary file left: %s", e.Name())
		}
	}
}

// A folder that cannot be opened is no data folder, and a subfolder
// that cannot be opened is refused.
func TestOpenUnreadableFolder(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that bind the user")
	}
	base := t.TempDir()
	locked := filepath.Join(base, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // a directory: 0700 is the user's alone
	if _, err := datadir.Open(locked); !errors.Is(err, datadir.ErrNoDir) {
		t.Errorf("open: %v", err)
	}
	d, err := datadir.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if _, err := d.Sub("locked"); !errors.Is(err, datadir.ErrPath) {
		t.Errorf("sub: %v", err)
	}
}
