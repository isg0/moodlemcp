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

// ErrFolder means a folder named for a download (moodle_download's to)
// is not one moodlemcp writes to. Every refusal of Folder matches it with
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
			if same(p, h, foldCase) || inside(h, p, filepath.Separator, foldCase) {
				return "", errTooHigh
			}
		}
	}
	for _, s := range systemFolders(runtime.GOOS) {
		if same(p, s, foldCase) || inside(p, s, filepath.Separator, foldCase) {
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
	if resolved, err := filepath.EvalSymlinks(home); err == nil && resolved != out[0] {
		out = append(out, resolved)
	}
	return out
}

// systemFolders are the folders no download goes into, nor below, on
// the system goos.
func systemFolders(goos string) []string {
	if goos != "windows" {
		return []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/libx32", "/proc", "/run", "/sbin", "/snap",
			"/sys", "/usr", "/var/lib", "/var/log", "/var/cache", "/var/spool", "/System", "/Library", "/private/etc", "/cores"}
	}
	out := []string{`C:\Windows`, `C:\Program Files`, `C:\Program Files (x86)`, `C:\ProgramData`}
	for _, env := range []string{"SystemRoot", "windir", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData"} {
		if v := os.Getenv(env); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// foldCase: the file systems of Windows and macOS usually ignore case.
var foldCase = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// norm is a clean path as compared (lower case where case is ignored).
func norm(p string, fold bool) string {
	if fold {
		return strings.ToLower(p)
	}
	return p
}

// same compares two clean paths.
func same(a, b string, fold bool) bool { return norm(a, fold) == norm(b, fold) }

// inside tells whether p lies below dir (both clean), with separator sep.
func inside(p, dir string, sep byte, fold bool) bool {
	prefix := strings.TrimSuffix(dir, string(sep)) + string(sep)
	return strings.HasPrefix(norm(p, fold), norm(prefix, fold))
}
