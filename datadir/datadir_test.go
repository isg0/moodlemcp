// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/isg0/moodlemcp/datadir"
)

func TestCleanNameTable(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ä", 100) + ".pdf"
	for _, tc := range []struct{ in, want string }{
		{"Blatt 1.pdf", "Blatt 1.pdf"},
		{"a/b\\c:d*e?f\"g<h>i|j.txt", "a-b-cdefghij.txt"},
		// A slash between two parts of a name stays visible.
		{"WiSe 2026/27", "WiSe 2026-27"},
		{"Tipps / Tools", "Tipps - Tools"},
		{"..", "_"},
		{".", "_"},
		{"", "_"},
		{"   ", "_"},
		{"name. . ", "name"},
		{"CON", "_CON"},
		{"con.pdf", "_con.pdf"},
		{"LPT1.txt", "_LPT1.txt"},
		{"COM¹.txt", "_COM¹.txt"},
		{"Console.pdf", "Console.pdf"},
		{"tab\there\x00\x1f.md", "tabhere.md"},
		{"bad\xffutf8.txt", "bad_utf8.txt"},
		{".moodlemcp-download.json", "_.moodlemcp-download.json"},
		{strings.Repeat(".", 200) + ".pdf", "_.pdf"},
	} {
		if got := datadir.CleanName(tc.in); got != tc.want {
			t.Errorf("CleanName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	got := datadir.CleanName(long)
	if len(got) > datadir.MaxNameBytes || !strings.HasSuffix(got, ".pdf") || !utf8.ValidString(got) {
		t.Errorf("a long name is cut to %d bytes keeping the extension: %q (%d bytes)", datadir.MaxNameBytes, got, len(got))
	}
}

// checkName is what every cleaned name must be on every system.
func checkName(t *testing.T, in, got string) {
	t.Helper()
	switch {
	case got == "" || got == "." || got == "..":
		t.Fatalf("CleanName(%q) = %q: empty or a dot name", in, got)
	case len(got) > datadir.MaxNameBytes:
		t.Fatalf("CleanName(%q) is %d bytes", in, len(got))
	case !utf8.ValidString(got):
		t.Fatalf("CleanName(%q) = %q is not UTF-8", in, got)
	case strings.ContainsAny(got, `<>:"/\|?*`):
		t.Fatalf("CleanName(%q) = %q holds a reserved character", in, got)
	case strings.HasSuffix(got, ".") || strings.HasSuffix(got, " "):
		t.Fatalf("CleanName(%q) = %q ends in a dot or space", in, got)
	case !filepath.IsLocal(got):
		t.Fatalf("CleanName(%q) = %q is not a local name", in, got)
	case datadir.Reserved(got):
		t.Fatalf("CleanName(%q) = %q is a reserved Windows name", in, got)
	}
	for _, r := range got {
		if r < 0x20 || r == 0x7f {
			t.Fatalf("CleanName(%q) = %q holds a control character", in, got)
		}
	}
}

func FuzzCleanName(f *testing.F) {
	for _, s := range []string{"a.pdf", "..", "CON.txt", "x/../y", "ä\x00", strings.Repeat("ß", 200) + ".tar.gz", " . ", "nul .txt"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := datadir.CleanName(s)
		checkName(t, s, got)
		if again := datadir.CleanName(got); again != got {
			t.Fatalf("CleanName is not stable: %q then %q", got, again)
		}
	})
}

func TestNamerSuffixesCaseCollisions(t *testing.T) {
	t.Parallel()
	n := datadir.NewNamer()
	a := n.Name("c/s", "A.pdf", "x1")
	b := n.Name("c/s", "a.PDF", "x2")
	again := n.Name("c/s", "A.pdf", "x1")
	other := n.Name("c/t", "a.PDF", "x2")
	if a != "A.pdf" || b != "a [x2].PDF" || again != "A.pdf" || other != "a.PDF" {
		t.Errorf("names %q %q %q %q", a, b, again, other)
	}
}

// A link namer suffixes a collision with " (id)", which Obsidian and
// Markdown links take.
func TestLinkNamerSuffix(t *testing.T) {
	t.Parallel()
	n := datadir.NewLinkNamer()
	a := n.Name("topic", "Slide", "x1")
	b := n.Name("topic", "slide", "x2")
	if a != "Slide" || b != "slide (x2)" {
		t.Errorf("names %q %q", a, b)
	}
}

// A file name without an extension gets the one of its MIME type.
func TestWithExt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, mime, want string }{
		{"Skript", "application/pdf", "Skript.pdf"},
		{"Skript", "application/pdf; charset=binary", "Skript.pdf"},
		{"Folien", "application/vnd.openxmlformats-officedocument.presentationml.presentation", "Folien.pptx"},
		{"Notes", "text/plain", "Notes.txt"},
		{"Skript.pdf", "application/pdf", "Skript.pdf"},
		{"Version 1.2", "application/pdf", "Version 1.2.pdf"},
		{"data", "application/x-unknown", "data"},
		{"data", "", "data"},
		{"bild.PNG", "image/png", "bild.PNG"},
	} {
		if got := datadir.WithExt(tc.name, tc.mime); got != tc.want {
			t.Errorf("WithExt(%q, %q) = %q, want %q", tc.name, tc.mime, got, tc.want)
		}
	}
}

func open(t *testing.T) (*datadir.Dir, string) {
	t.Helper()
	root := t.TempDir()
	d, err := datadir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, root
}

func sum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestWriteCreatesParentsAndHashes(t *testing.T) {
	t.Parallel()
	d, root := open(t)
	w, err := d.Write("ALG/01 Intro/sheet.pdf", strings.NewReader("pdf bytes"), 100, datadir.Create)
	if err != nil {
		t.Fatal(err)
	}
	if w.Bytes != 9 || w.SHA256 != sum([]byte("pdf bytes")) {
		t.Errorf("written %+v", w)
	}
	sheet := filepath.Join(root, "ALG", "01 Intro", "sheet.pdf")
	got, err := os.ReadFile(sheet) //nolint:gosec // the test's own temporary folder
	if err != nil || string(got) != "pdf bytes" {
		t.Fatalf("file %q %v", got, err)
	}
	if _, err := d.Write("ALG/01 Intro/sheet.pdf", strings.NewReader("other"), 100, datadir.Create); !errors.Is(err, datadir.ErrExist) {
		t.Errorf("Create over an existing file: %v, want ErrExist", err)
	}
	if got, _ := os.ReadFile(sheet); string(got) != "pdf bytes" { //nolint:gosec // the test's own temporary folder
		t.Errorf("an existing file was overwritten: %q", got)
	}
	if _, err := d.Write("ALG/01 Intro/sheet.pdf", strings.NewReader("new"), 100, datadir.Replace); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(sheet); string(got) != "new" { //nolint:gosec // the test's own temporary folder
		t.Errorf("Replace left %q", got)
	}
	h, n, err := d.Hash("ALG/01 Intro/sheet.pdf")
	if err != nil || h != sum([]byte("new")) || n != 3 {
		t.Errorf("Hash %s %d %v", h, n, err)
	}
	noTemps(t, root)
}

// noTemps fails when a temporary file is left anywhere below root.
func noTemps(t *testing.T, root string) {
	t.Helper()
	_ = filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(e.Name(), ".part") {
			t.Errorf("temporary file left: %s", p)
		}
		return nil
	})
}

func TestWriteTooLargeLeavesNothing(t *testing.T) {
	t.Parallel()
	d, root := open(t)
	if _, err := d.Write("a/big.bin", bytes.NewReader(make([]byte, 101)), 100, datadir.Create); !errors.Is(err, datadir.ErrTooLarge) {
		t.Fatalf("err %v, want ErrTooLarge", err)
	}
	if _, err := os.Stat(filepath.Join(root, "a", "big.bin")); !os.IsNotExist(err) {
		t.Errorf("a file above the limit was kept: %v", err)
	}
	noTemps(t, root)
}

type cutReader struct{ n int }

func (r *cutReader) Read(p []byte) (int, error) {
	if r.n <= 0 {
		return 0, io.ErrUnexpectedEOF
	}
	k := min(len(p), r.n)
	r.n -= k
	return k, nil
}

func TestWriteCutStreamLeavesNoPartialFile(t *testing.T) {
	t.Parallel()
	d, root := open(t)
	if _, err := d.Write("x/cut.pdf", &cutReader{n: 10}, 100, datadir.Create); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "x", "cut.pdf")); !os.IsNotExist(err) {
		t.Errorf("a cut download left a file: %v", err)
	}
	noTemps(t, root)
}

func TestWriteRefusesBadPaths(t *testing.T) {
	t.Parallel()
	d, _ := open(t)
	for _, p := range []string{"../x", "/etc/x", "a/../../x", "", "a//b", "a/./b", `a\b`} {
		if _, err := d.Write(p, strings.NewReader("x"), 10, datadir.Create); !errors.Is(err, datadir.ErrPath) {
			t.Errorf("Write(%q): %v, want ErrPath", p, err)
		}
	}
}

func TestSymlinksAreRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	t.Parallel()
	d, root := open(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "f.txt"), []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "f.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "in"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "in"), filepath.Join(root, "inner")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"out/f.txt", "out/new.txt", "link.txt", "inner/x.txt"} {
		for _, m := range []datadir.Mode{datadir.Create, datadir.Replace} {
			if _, err := d.Write(p, strings.NewReader("x"), 10, m); !errors.Is(err, datadir.ErrSymlink) {
				t.Errorf("Write(%q, %v): %v, want ErrSymlink", p, m, err)
			}
		}
		if _, _, err := d.Hash(p); !errors.Is(err, datadir.ErrSymlink) {
			t.Errorf("Hash(%q): %v, want ErrSymlink", p, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "f.txt")); string(got) != "theirs" { //nolint:gosec // the test's own temporary folder
		t.Errorf("a file outside the folder changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); !os.IsNotExist(err) {
		t.Errorf("a file was created outside the folder")
	}
	if _, err := datadir.Open(filepath.Join(root, "link.txt")); err == nil {
		t.Error("Open of a file is no folder")
	}
}

func TestExistsAndSub(t *testing.T) {
	t.Parallel()
	d, root := open(t)
	sub, err := d.Sub("downloads")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	if st, err := os.Stat(filepath.Join(root, "downloads")); err != nil || !st.IsDir() {
		t.Fatalf("Sub made no folder: %v", err)
	}
	if ok, err := sub.Exists("a/b.txt"); ok || err != nil {
		t.Errorf("Exists of a missing file: %v %v", ok, err)
	}
	if _, err := sub.Write("a/b.txt", strings.NewReader("x"), 10, datadir.Create); err != nil {
		t.Fatal(err)
	}
	if ok, err := sub.Exists("a/b.txt"); !ok || err != nil {
		t.Errorf("Exists of a file: %v %v", ok, err)
	}
	if ok, err := sub.Exists("a"); ok || !errors.Is(err, datadir.ErrPath) {
		t.Errorf("Exists of a folder: %v %v, want ErrPath", ok, err)
	}
	b, err := sub.ReadFile("a/b.txt", 10)
	if err != nil || string(b) != "x" {
		t.Errorf("ReadFile %q %v", b, err)
	}
	if _, err := sub.ReadFile("a/b.txt", 0); !errors.Is(err, datadir.ErrTooLarge) {
		t.Errorf("ReadFile over the limit: %v", err)
	}
	if err := sub.Remove("a/b.txt"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := sub.Exists("a/b.txt"); ok {
		t.Error("Remove left the file")
	}
}

func TestJoinCapsPathLength(t *testing.T) {
	t.Parallel()
	parts := []string{strings.Repeat("c", 100), strings.Repeat("s", 100), strings.Repeat("f", 100) + ".pdf"}
	p, ok := datadir.Join(parts...)
	if !ok || utf8.RuneCountInString(p) > datadir.MaxPathRunes || !strings.HasSuffix(p, ".pdf") {
		t.Errorf("Join = %q (%d), ok %v", p, utf8.RuneCountInString(p), ok)
	}
	many := make([]string, 30)
	for i := range many {
		many[i] = strings.Repeat("d", 20)
	}
	if _, ok := datadir.Join(many...); ok {
		t.Error("a path that cannot be shortened enough must be refused")
	}
}

func TestMissingFilesAndBadNames(t *testing.T) {
	t.Parallel()
	d, _ := open(t)
	for _, bad := range []string{"a/b", "..", "", "x:y"} {
		if _, err := d.Sub(bad); !errors.Is(err, datadir.ErrPath) {
			t.Errorf("Sub(%q): %v", bad, err)
		}
	}
	if _, _, err := d.Hash("none.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Hash of a missing file: %v", err)
	}
	if _, err := d.ReadFile("none.txt", 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadFile of a missing file: %v", err)
	}
	if err := d.Remove("none.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Remove of a missing file: %v", err)
	}
	if err := d.Remove("../x"); !errors.Is(err, datadir.ErrPath) {
		t.Errorf("Remove outside: %v", err)
	}
	if _, err := d.Write("f.txt", strings.NewReader("x"), 10, datadir.Create); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Write("f.txt/g.txt", strings.NewReader("x"), 10, datadir.Create); !errors.Is(err, datadir.ErrPath) {
		t.Errorf("a file where a folder belongs: %v", err)
	}
	if _, err := d.Sub("f.txt"); !errors.Is(err, datadir.ErrPath) {
		t.Errorf("Sub of a file: %v", err)
	}
	if _, err := d.Write("sub", strings.NewReader("x"), 10, datadir.Create); err != nil {
		t.Fatal(err)
	}
}

func TestMoreEdges(t *testing.T) {
	t.Parallel()
	d, _ := open(t)
	if _, _, err := d.Hash("../x"); !errors.Is(err, datadir.ErrPath) {
		t.Errorf("Hash outside: %v", err)
	}
	if _, err := d.ReadFile("../x", 1); !errors.Is(err, datadir.ErrPath) {
		t.Errorf("ReadFile outside: %v", err)
	}
	if p, ok := datadir.Join(strings.Repeat("f", 300) + ".pdf"); !ok || utf8.RuneCountInString(p) > datadir.MaxPathRunes || !strings.HasSuffix(p, ".pdf") {
		t.Errorf("one long part: %q %v", p, ok)
	}
	dots := make([]string, 7)
	for i := range dots {
		dots[i] = strings.Repeat(".", 40)
	}
	if p, ok := datadir.Join(append(dots, "f.pdf")...); !ok || !strings.HasPrefix(p, "_/") {
		t.Errorf("dot folders: %q %v", p, ok)
	}
}
