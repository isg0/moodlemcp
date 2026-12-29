// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package datadir writes files into the one data folder the user allows
// (moodlemcp --data-dir): course downloads now, later the graph file and
// the files a hand-in uploads.
//
// Every file operation goes through os.Root, so a name can never leave
// the folder ("..", an absolute name, a symlink that points out). On top
// of that, any symlink inside the folder is refused, whether it points
// in or out: each part of a path is checked with Lstat before it is used.
// A file is written to a temporary file next to it and renamed into
// place only when it is complete, so a cut download never leaves a half
// file under the real name; Create never replaces an existing file.
//
// Names from Moodle are cleaned for every system (CleanName): no control
// or reserved characters, no reserved Windows names, at most MaxNameBytes
// per part and MaxPathRunes per path (Join). Unicode normalization (NFC
// against NFD) is not done: the standard library has none.
package datadir

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of names and paths.
const (
	// MaxNameBytes caps one part of a path (most file systems take 255).
	MaxNameBytes = 120
	// MaxPathRunes caps a relative path, so that it stays below Windows'
	// 260 characters without long paths under a short folder.
	MaxPathRunes = 240
	// maxExtBytes: a longer "extension" is part of the name.
	maxExtBytes = 16
	// shortDirRunes is what Join cuts a folder name to when a path is
	// too long.
	shortDirRunes = 32
)

// ManifestName is the file in which a download remembers what it wrote.
// No name from Moodle can take it (CleanName).
const ManifestName = ".moodlemcp-download.json"

// ownPrefix starts the names of moodlemcp's own files (the manifest and
// temporary files); CleanName keeps other names off it.
const ownPrefix = ".moodlemcp"

// Errors (fixed texts).
var (
	// ErrPath: the path is not a plain relative path inside the folder,
	// or a part of it is not what it must be (a file where a folder
	// belongs).
	ErrPath = errors.New("the path is not a plain path inside the data folder")
	// ErrSymlink: a part of the path is a symbolic link; moodlemcp
	// never follows one in the data folder.
	ErrSymlink = errors.New("the path goes through a symbolic link, which moodlemcp never follows in the data folder")
	// ErrExist: Create found a file of that name.
	ErrExist = errors.New("a file of that name exists")
	// ErrTooLarge: the file is larger than the limit.
	ErrTooLarge = errors.New("the file is larger than the limit")
	// ErrNoDir: the data folder does not exist or is not a folder.
	ErrNoDir = errors.New("the data folder does not exist or is not a folder")
)

// Mode says whether Write may replace a file.
type Mode int

// Write modes.
const (
	// Create writes a new file and never replaces one (ErrExist).
	Create Mode = iota
	// Replace writes a new file or replaces the file of that name.
	Replace
)

// Dir is an opened folder. It holds an open handle: Close it.
type Dir struct{ root *os.Root }

// Open opens an existing folder.
func Open(path string) (*Dir, error) {
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return nil, ErrNoDir
	}
	r, err := os.OpenRoot(path)
	if err != nil {
		return nil, ErrNoDir
	}
	return &Dir{root: r}, nil
}

// Close closes the folder.
func (d *Dir) Close() error { return d.root.Close() }

// Sub opens the folder name inside d (one part), making it when it is
// missing. A symlink is refused.
func (d *Dir) Sub(name string) (*Dir, error) {
	if _, err := split(name); err != nil || strings.Contains(name, "/") {
		return nil, ErrPath
	}
	if err := d.dir(name, true); err != nil {
		return nil, err
	}
	r, err := d.root.OpenRoot(name)
	if err != nil {
		return nil, ErrPath
	}
	return &Dir{root: r}, nil
}

// split checks a relative path (parts separated by "/") and returns its
// parts.
func split(rel string) ([]string, error) {
	if rel == "" || strings.ContainsAny(rel, "\\\x00") || strings.HasPrefix(rel, "/") {
		return nil, ErrPath
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsRune(p, ':') {
			return nil, ErrPath
		}
	}
	return parts, nil
}

// dir checks (and with create, makes) one folder of a path: it must be a
// folder, never a symlink.
func (d *Dir) dir(p string, create bool) error {
	fi, err := d.root.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) && create {
		err = d.root.Mkdir(p, 0o750)
		if err == nil || errors.Is(err, fs.ErrExist) {
			fi, err = d.root.Lstat(p)
		}
	}
	switch {
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink != 0:
		return ErrSymlink
	case !fi.IsDir():
		return ErrPath
	}
	return nil
}

// parents checks the folders of a path, making missing ones with create.
func (d *Dir) parents(parts []string, create bool) error {
	for i := range len(parts) - 1 {
		if err := d.dir(strings.Join(parts[:i+1], "/"), create); err != nil {
			return err
		}
	}
	return nil
}

// file checks a path to a file: its folders, and the file itself when
// it exists (a regular file, never a symlink). fi is nil when it does
// not exist.
func (d *Dir) file(rel string, create bool) (fs.FileInfo, error) {
	parts, err := split(rel)
	if err != nil {
		return nil, err
	}
	if err := d.parents(parts, create); err != nil {
		return nil, err
	}
	fi, err := d.root.Lstat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	case fi.Mode()&fs.ModeSymlink != 0:
		return nil, ErrSymlink
	case !fi.Mode().IsRegular():
		return nil, ErrPath
	}
	return fi, nil
}

// Exists tells whether a regular file exists at rel. A missing folder on
// the way is "no"; a symlink or a folder at rel is an error.
func (d *Dir) Exists(rel string) (bool, error) {
	fi, err := d.file(rel, false)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return fi != nil, err
}

// Hash returns the SHA-256 (hex) and size of the file at rel.
func (d *Dir) Hash(rel string) (string, int64, error) {
	fi, err := d.file(rel, false)
	if err != nil {
		return "", 0, err
	}
	if fi == nil {
		return "", 0, fs.ErrNotExist
	}
	f, err := d.root.Open(rel)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// OpenFile opens the file at rel for reading and returns its size.
func (d *Dir) OpenFile(rel string) (io.ReadCloser, int64, error) {
	fi, err := d.file(rel, false)
	if err != nil {
		return nil, 0, err
	}
	if fi == nil {
		return nil, 0, fs.ErrNotExist
	}
	f, err := d.root.Open(rel)
	if err != nil {
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

// ReadFile reads the file at rel, at most limit bytes (ErrTooLarge
// beyond).
func (d *Dir) ReadFile(rel string, limit int64) ([]byte, error) {
	fi, err := d.file(rel, false)
	if err != nil {
		return nil, err
	}
	if fi == nil {
		return nil, fs.ErrNotExist
	}
	f, err := d.root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrTooLarge
	}
	return b, nil
}

// Remove removes the file at rel (never a folder or a symlink's target).
func (d *Dir) Remove(rel string) error {
	fi, err := d.file(rel, false)
	if err != nil {
		return err
	}
	if fi == nil {
		return fs.ErrNotExist
	}
	return d.root.Remove(rel)
}

// Written is what Write wrote.
type Written struct {
	Bytes  int64
	SHA256 string
}

// Write copies r into the file rel, at most limit bytes, making the
// folders on the way. The bytes go to a temporary file in the same
// folder first, which is renamed into place once complete: an error
// (a cut stream, ErrTooLarge) leaves no file behind. Create refuses an
// existing file (ErrExist), also one made while it wrote; Replace
// replaces a regular file. Symlinks are refused on the whole path.
func (d *Dir) Write(rel string, r io.Reader, limit int64, mode Mode) (Written, error) {
	fi, err := d.file(rel, true)
	if err != nil {
		return Written{}, err
	}
	if fi != nil && mode == Create {
		return Written{}, ErrExist
	}
	tmp := ownPrefix + "-" + strings.ToLower(rand.Text()) + ".part"
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		tmp = rel[:i+1] + tmp
	}
	f, err := d.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Written{}, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, limit+1))
	if err == nil && n > limit {
		err = ErrTooLarge
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = d.place(tmp, rel, mode)
	}
	if err != nil {
		_ = d.root.Remove(tmp)
		return Written{}, err
	}
	return Written{Bytes: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// place moves the complete temporary file to rel. Create links it there,
// which fails when a file appeared meanwhile; where the file system has
// no hard links it checks and renames.
func (d *Dir) place(tmp, rel string, mode Mode) error {
	if mode == Create {
		err := d.root.Link(tmp, rel)
		if err == nil {
			_ = d.root.Remove(tmp)
			return nil
		}
		if errors.Is(err, fs.ErrExist) {
			return ErrExist
		}
	}
	fi, err := d.root.Lstat(rel)
	switch {
	case err == nil && fi.Mode()&fs.ModeSymlink != 0:
		return ErrSymlink
	case err == nil && !fi.Mode().IsRegular():
		return ErrPath
	case err == nil && mode == Create:
		return ErrExist
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return d.root.Rename(tmp, rel)
}

// CleanName makes one part of a path from a name Moodle gives (a course,
// section, activity or file name) that is valid on every system and stays
// the same when cleaned again: invalid UTF-8, control characters and
// <>:"|? and * are dropped, / and \ become - ("WiSe 2026/27" is
// "WiSe 2026-27"), spaces at both ends and dots at the end go,
// an empty name or a dot name is "_", a reserved Windows name (CON, PRN,
// AUX, NUL, COM0-9, LPT0-9, CONIN$, CONOUT$, also with an extension) and a
// name of moodlemcp's own files get "_" in front, and a name longer than
// MaxNameBytes is cut, keeping its extension.
func CleanName(s string) string {
	s = strings.ToValidUTF8(s, "_")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\':
			return '-'
		case unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r):
			return -1
		}
		return r
	}, s)
	s = trimName(s)
	if s == "" {
		return "_"
	}
	if Reserved(s) || strings.HasPrefix(strings.ToLower(s), ownPrefix) {
		s = "_" + s
	}
	if len(s) <= MaxNameBytes {
		return s
	}
	stem, ext := splitExt(s)
	stem = trimName(cutBytes(stem, MaxNameBytes-len(ext)))
	if stem == "" {
		stem = "_"
	}
	return stem + ext
}

// trimName drops spaces at both ends and dots and spaces at the end (so
// a dot name is empty).
func trimName(s string) string {
	return strings.TrimRightFunc(strings.TrimSpace(s), func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
}

// splitExt splits a name into its stem and a short extension (".pdf"; at
// most maxExtBytes, never the whole name).
func splitExt(s string) (string, string) {
	i := strings.LastIndexByte(s, '.')
	if i <= 0 || len(s)-i > maxExtBytes || len(s)-i < 2 {
		return s, ""
	}
	return s[:i], s[i:]
}

// cutBytes cuts s to at most n bytes (n >= 0) on a rune boundary.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutRunes cuts s, which is longer, to n runes.
func cutRunes(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

// Reserved tells a name Windows reserves for a device: CON, PRN, AUX,
// NUL, COM0-9, LPT0-9 (also with the superscript digits ¹²³), CONIN$ and
// CONOUT$, in any case, also with an extension or spaces before it.
func Reserved(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	for _, dev := range []string{"COM", "LPT"} {
		if rest, ok := strings.CutPrefix(base, dev); ok {
			r, size := utf8.DecodeRuneInString(rest)
			if size == len(rest) && size > 0 && (r >= '0' && r <= '9' || r == '¹' || r == '²' || r == '³') {
				return true
			}
		}
	}
	return false
}

// Join joins cleaned parts into a relative path of at most MaxPathRunes:
// a longer one has its folder names cut, then the file name's stem. ok is
// false when even that does not fit.
func Join(parts ...string) (string, bool) {
	p := strings.Join(parts, "/")
	if utf8.RuneCountInString(p) <= MaxPathRunes {
		return p, true
	}
	cut := make([]string, len(parts))
	for i, s := range parts {
		cut[i] = s
		if i < len(parts)-1 {
			cut[i] = cleanCut(s, shortDirRunes)
		}
	}
	last := len(cut) - 1
	dirs := utf8.RuneCountInString(strings.Join(cut[:last], "/")) + 1
	if len(cut) == 1 {
		dirs = 0
	}
	stem, ext := splitExt(cut[last])
	room := MaxPathRunes - dirs - utf8.RuneCountInString(ext)
	if room < 8 {
		return "", false
	}
	cut[last] = cleanCut(stem, room) + ext
	p = strings.Join(cut, "/")
	return p, utf8.RuneCountInString(p) <= MaxPathRunes
}

// cleanCut cuts a name to n runes and cleans the end again.
func cleanCut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if c := trimName(cutRunes(s, n)); c != "" {
		return c
	}
	return "_"
}

// Namer gives each file and folder of one run a name that no other one
// takes in its folder, compared without case (Windows and macOS do not
// tell A.pdf from a.PDF): the first keeps its name, a later one gets the
// stable suffix " [id]" before its extension, so a second run maps every
// file to the same path. It is not safe for concurrent use.
type Namer struct {
	taken       map[string]map[string]string
	open, close string
}

// NewNamer returns an empty Namer.
func NewNamer() *Namer { return &Namer{taken: map[string]map[string]string{}, open: " [", close: "]"} }

// NewLinkNamer returns an empty Namer whose suffix is " (id)": names that
// stand in links (Obsidian and Markdown refuse [ and ] in a link
// target).
func NewLinkNamer() *Namer {
	return &Namer{taken: map[string]map[string]string{}, open: " (", close: ")"}
}

// Name returns the name of the entry id called name in folder dir.
func (n *Namer) Name(dir, name, id string) string {
	in := n.taken[dir]
	if in == nil {
		in = map[string]string{}
		n.taken[dir] = in
	}
	key := strings.ToLower(name)
	if prev, ok := in[key]; !ok || prev == id {
		in[key] = id
		return name
	}
	stem, ext := splitExt(name)
	suffix := n.open + id + n.close
	name = trimName(cutBytes(stem, MaxNameBytes-len(ext)-len(suffix))) + suffix + ext
	in[strings.ToLower(name)] = id
	return name
}

// mimeExts are the extensions of the MIME types course files come in.
var mimeExts = map[string]string{
	"application/pdf":    ".pdf",
	"application/msword": ".doc",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   ".docx",
	"application/vnd.ms-powerpoint":                                             ".ppt",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": ".pptx",
	"application/vnd.ms-excel":                                                  ".xls",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         ".xlsx",
	"application/vnd.oasis.opendocument.text":                                   ".odt",
	"application/vnd.oasis.opendocument.presentation":                           ".odp",
	"application/vnd.oasis.opendocument.spreadsheet":                            ".ods",
	"application/rtf": ".rtf", "text/rtf": ".rtf", "application/zip": ".zip", "application/x-zip-compressed": ".zip",
	"application/gzip": ".gz", "application/x-tar": ".tar", "application/x-7z-compressed": ".7z", "application/vnd.rar": ".rar",
	"application/json": ".json", "application/xml": ".xml", "text/xml": ".xml", "application/x-ipynb+json": ".ipynb",
	"application/epub+zip": ".epub", "application/x-tex": ".tex", "text/x-tex": ".tex",
	"text/plain": ".txt", "text/markdown": ".md", "text/csv": ".csv", "text/html": ".html", "text/x-python": ".py", "text/x-java": ".java",
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/svg+xml": ".svg", "image/bmp": ".bmp",
	"audio/mpeg": ".mp3", "audio/mp4": ".m4a", "audio/wav": ".wav", "video/mp4": ".mp4", "video/webm": ".webm", "video/quicktime": ".mov",
}

// WithExt gives a file name without an extension the one of its MIME
// type ("Skript", application/pdf: "Skript.pdf"), so the system opens it.
// A name with a known extension, or of an unknown type, stays as it is.
func WithExt(name, mime string) string {
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	ext, ok := mimeExts[mime]
	if !ok {
		return name
	}
	_, have := splitExt(name)
	have = strings.ToLower(have)
	if have == ext || have == ".jpeg" && ext == ".jpg" || have == ".htm" && ext == ".html" {
		return name
	}
	for _, e := range mimeExts {
		if have == e {
			return name
		}
	}
	return name + ext
}
