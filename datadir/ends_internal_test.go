// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

// The exact limits of names, paths and files.

// spy is a reader that looks at the folder while it is read.
type spy struct {
	look func()
	r    *strings.Reader
}

func (s *spy) Read(p []byte) (int, error) {
	s.look()
	return s.r.Read(p)
}

func TestFilesOfJustTheLimit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	d, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	// The temporary file stands beside the file it becomes, so that the
	// rename stays on one file system.
	r := &spy{r: strings.NewReader("abc"), look: func() {
		if es, err := os.ReadDir(filepath.Join(root, "sub")); err != nil || len(es) != 1 || !strings.HasPrefix(es[0].Name(), ownPrefix) {
			t.Errorf("while writing sub/f.txt the folder sub holds %v (%v)", es, err)
		}
	}}
	if w, err := d.Write("sub/f.txt", r, 3, Create); err != nil || w.Bytes != 3 {
		t.Fatalf("3 bytes of at most 3: %+v, %v", w, err)
	}
	if b, err := d.ReadFile("sub/f.txt", 3); err != nil || !bytes.Equal(b, []byte("abc")) {
		t.Errorf("reading them: %q, %v", b, err)
	}
}

// Where the file system has no hard links (here: nothing to link), place
// checks for a file itself and renames.
func TestPlaceWithoutHardLinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	d, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if err := os.WriteFile(filepath.Join(root, "there.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]error{"there.txt": ErrExist, "new.txt": fs.ErrNotExist} {
		if err := d.place("missing.part", rel, Create); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", rel, err, want)
		}
	}
}

func TestSplitExtEnds(t *testing.T) {
	t.Parallel()
	long := "." + strings.Repeat("x", maxExtBytes-1)
	for in, want := range map[string][2]string{
		".pdf": {".pdf", ""}, "a.": {"a.", ""}, "a.c": {"a", ".c"}, "a" + long: {"a", long}, "a" + long + "x": {"a" + long + "x", ""},
	} {
		if stem, ext := splitExt(in); stem != want[0] || ext != want[1] {
			t.Errorf("%q: %q and %q", in, stem, ext)
		}
	}
}

func TestCuts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ got, want string }{
		{cutBytes("abc", 3), "abc"}, {cutBytes("aü", 2), "a"}, {cutBytes("\x80a", 0), ""},
		{cutRunes("aüb", 2), "aü"}, {cleanCut("ab ", 3), "ab "}, {cleanCut("ab c", 3), "ab"},
	} {
		if tc.got != tc.want {
			t.Errorf("%q, want %q", tc.got, tc.want)
		}
	}
}

func TestNamesOfJustTheLimit(t *testing.T) {
	t.Parallel()
	name := strings.Repeat("a", MaxNameBytes-len(" .pdf")) + " .pdf"
	if got := CleanName(name); got != name {
		t.Errorf("a name of %d bytes was cut: %q", len(name), got)
	}
	n := NewNamer()
	name = strings.Repeat("a", MaxNameBytes-len(".pdf")) + ".pdf"
	n.Name("", name, "1")
	if got := n.Name("", name, "2"); len(got) != MaxNameBytes || !strings.HasSuffix(got, "a [2].pdf") {
		t.Errorf("the second of that name: %q (%d bytes)", got, len(got))
	}
}

func TestReservedDeviceNumbers(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"COM0": true, "com9.txt": true, "LPT¹": true, "COM²": true, "COM³": true, "COM": false, "COMX": false, "COM10": false, "COM/": false, "COM:": false,
	} {
		if got := Reserved(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Join leaves a path that fits as it is and cuts a longer one no more
// than it must.
func TestJoinJustFits(t *testing.T) {
	t.Parallel()
	s := strings.Repeat
	fits := s("d", 100) + "/" + s("f", MaxPathRunes-101)
	if p, ok := Join(strings.Split(fits, "/")...); !ok || p != fits {
		t.Errorf("a path of %d runes was cut: %q", MaxPathRunes, p)
	}
	for _, parts := range [][]string{{s("f", 300) + ".pdf"}, {s("c", 100), s("s", 100), s("f", 300) + ".pdf"}} {
		if p, ok := Join(parts...); !ok || utf8.RuneCountInString(p) != MaxPathRunes {
			t.Errorf("%d parts: %d runes, %v", len(parts), utf8.RuneCountInString(p), ok)
		}
	}
	// The file name keeps at least 8 runes and its extension.
	for last, want := range map[int]bool{29: true, 30: false} {
		dirs := []string{s("d", 32), s("d", 32), s("d", 32), s("d", 32), s("d", 32), s("d", 32), s("d", last), s("f", 20) + ".pdf"}
		if p, ok := Join(dirs...); ok != want || ok && !strings.HasSuffix(p, "/ffffffff.pdf") {
			t.Errorf("a last folder of %d: %q, %v", last, p, ok)
		}
	}
}

func TestWithExtOtherSpellings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, mime, want string }{
		{"a.jpeg", "image/jpeg", "a.jpeg"}, {"a", "image/jpeg", "a.jpg"}, {"a.jpeg", "text/html", "a.jpeg.html"},
		{"a.htm", "text/html", "a.htm"}, {"a", "text/html", "a.html"}, {"a.htm", "image/jpeg", "a.htm.jpg"},
	} {
		if got := WithExt(tc.name, tc.mime); got != tc.want {
			t.Errorf("%s as %s: %s, want %s", tc.name, tc.mime, got, tc.want)
		}
	}
}

func TestCaseIsIgnoredWhereTheSystemDoes(t *testing.T) {
	t.Parallel()
	if want := map[string]bool{"windows": true, "darwin": true}[runtime.GOOS]; foldCase != want {
		t.Errorf("foldCase is %v on %s", foldCase, runtime.GOOS)
	}
}
