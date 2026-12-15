// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrFolder: a folder named for a download (moodle_download's to) is not
// one moodlemcp writes to. Every refusal of Folder matches it with
// errors.Is; its own text says why.
var ErrFolder = errors.New("this folder cannot be used for downloads")

// folderError is one fixed reason of a refused folder.
type folderError string

func (e folderError) Error() string        { return string(e) }
func (e folderError) Is(target error) bool { return target == ErrFolder }

// Reasons of a refused folder (fixed texts).
const (
	errNotAbs    folderError = "the folder must be an absolute path, such as /home/me/uni/DB"
	errNotFolder folderError = "the folder does not exist or is not a folder; create it first"
	errLinked    folderError = "the folder path goes through a symbolic link; name the folder by its real path"
	errTooHigh   folderError = "the folder is the file system's root, the home folder or a folder above it; name a folder inside"
	errSystem    folderError = "the folder is a system folder; name a folder of your own"
)

// Folder checks a folder the user names for downloads and returns it
// cleaned: an absolute path to an existing folder, with no symbolic link
// (or Windows junction) at any level of the path, and neither the file
// system's root, the user's home folder or a folder above it, nor a
// system folder (/etc, /usr, C:\Windows and the like) or one inside it.
func Folder(path string) (string, error) {
	if path == "" || !filepath.IsAbs(path) {
		return "", errNotAbs
	}
	p := filepath.Clean(path)
	if err := noLinks(p); err != nil {
		return "", err
	}
	if filepath.Dir(p) == p {
		return "", errTooHigh
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, h := range homes(home) {
			if same(p, h) || inside(h, p) {
				return "", errTooHigh
			}
		}
	}
	for _, s := range systemFolders() {
		if same(p, s) || inside(p, s) {
			return "", errSystem
		}
	}
	return p, nil
}

// OpenFolder opens a folder that Folder accepts, and checks that the
// folder opened is the one checked (no link swapped in meanwhile).
func OpenFolder(path string) (*Dir, error) {
	p, err := Folder(path)
	if err != nil {
		return nil, err
	}
	d, err := Open(p)
	if err != nil {
		return nil, errNotFolder
	}
	opened, err1 := d.root.Stat(".")
	checked, err2 := os.Lstat(p)
	if err1 != nil || err2 != nil || !os.SameFile(opened, checked) {
		_ = d.Close()
		return nil, errLinked
	}
	return d, nil
}

// noLinks walks the path from its root and refuses a symbolic link or
// junction at any level; the last part must be a folder.
func noLinks(p string) error {
	vol := filepath.VolumeName(p)
	rest := strings.TrimPrefix(p[len(vol):], string(filepath.Separator))
	cur := vol + string(filepath.Separator)
	parts := strings.Split(rest, string(filepath.Separator))
	if rest == "" {
		parts = nil
	}
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		switch {
		case err != nil:
			return errNotFolder
		case fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0:
			return errLinked
		case !fi.IsDir():
			return errNotFolder
		}
	}
	return nil
}

// homes is the home folder as named and by its real path.
func homes(home string) []string {
	out := []string{filepath.Clean(home)}
	if real, err := filepath.EvalSymlinks(home); err == nil && real != out[0] {
		out = append(out, real)
	}
	return out
}

// systemFolders are the folders no download goes into, nor below.
func systemFolders() []string {
	if runtime.GOOS == "windows" {
		var out []string
		for _, env := range []string{"SystemRoot", "windir", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData"} {
			if v := os.Getenv(env); v != "" && filepath.IsAbs(v) {
				out = append(out, filepath.Clean(v))
			}
		}
		return append(out, `C:\Windows`, `C:\Program Files`, `C:\Program Files (x86)`, `C:\ProgramData`)
	}
	return []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/libx32", "/proc", "/run", "/sbin", "/snap",
		"/sys", "/usr", "/var/lib", "/var/log", "/var/cache", "/var/spool", "/System", "/Library", "/private/etc", "/cores"}
}

// same compares two clean paths (without case on Windows and macOS,
// whose file systems usually ignore it).
func same(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// inside tells whether p lies below dir (both clean).
func inside(p, dir string) bool {
	prefix := strings.TrimSuffix(dir, string(filepath.Separator)) + string(filepath.Separator)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return len(p) > len(prefix) && strings.EqualFold(p[:len(prefix)], prefix)
	}
	return strings.HasPrefix(p, prefix)
}
