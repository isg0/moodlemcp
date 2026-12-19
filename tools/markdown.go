// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/moodle"
)

// moodle_download writes a Markdown sidecar next to each PDF, pptx and
// docx it keeps: "<file>.md" (Blatt03.pdf.md), the text a client can grep
// and read without parsing the file again. The manifest entry of the file
// records the sidecar (the generator version, the SHA-256 of the file it
// was made from and its own), so a sidecar is written again only when
// the file changed, the generator changed or the sidecar is missing, and
// never replaces a file moodlemcp did not write.

const (
	// markdownVersion is the generator version, bumped whenever the
	// extracted text or the sidecar layout changes; a sidecar of an
	// older one is written again, and a sync reads the outlines of
	// files read under an older one again (outlineVersion).
	markdownVersion = 10
	// maxMarkdownBytes caps a sidecar (the reader keeps at most 32 MB of
	// text).
	maxMarkdownBytes = 64 << 20
	// markdownTimeout bounds the reading of one file.
	markdownTimeout = 30 * time.Second
	// maxMarkdownSkippedConcise caps the skipped lines of an answer
	// without detail full.
	maxMarkdownSkippedConcise = 10
)

// markdownExts are the files that get a sidecar.
var markdownExts = []string{".pdf", ".pptx", ".docx"}

// sidecarEntry is what the manifest keeps of a file's sidecar.
type sidecarEntry struct {
	Version int `json:"version"`
	// From is the SHA-256 of the file the sidecar was made from.
	From   string `json:"from"`
	SHA256 string `json:"sha256"`
}

type markdownCounts struct {
	Written   int `json:"written"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
}

// markdownSkip is a file without a sidecar and why.
type markdownSkip struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// sidecars writes the sidecars of the files the download keeps, with
// the figures saved for them (figs, nil without a graph), and records
// them in the manifest; wrote tells whether it wrote one.
func (c *call) sidecars(k *kit, dl *datadir.Dir, man *manifest, items []*dlItem, shown func(string) string, full bool,
	out *downloadOut, figs *figureGraph,
) (wrote bool) {
	counts := markdownCounts{}
	lines := maxMarkdownSkippedConcise
	if full {
		lines = maxDownloadLines
	}
	for _, it := range items {
		if it.status != dlNew && it.status != dlUpdated && it.status != dlUnchanged && it.status != dlKept {
			continue
		}
		rel := it.rel
		if it.sibling != "" {
			rel = it.sibling
		}
		e, ok := man.Files[rel]
		if !ok || !slices.Contains(markdownExts, strings.ToLower(path.Ext(rel))) {
			continue
		}
		done, reason := c.sidecar(k, dl, man, rel, e, it.course, figs)
		switch {
		case reason != "":
			counts.Skipped++
			if len(out.MarkdownSkipped) < lines {
				out.MarkdownSkipped = append(out.MarkdownSkipped, markdownSkip{Path: shown(rel), Reason: reason})
			}
		case done:
			counts.Written++
			wrote = true
		default:
			counts.Unchanged++
		}
	}
	out.Markdown = &counts
	return wrote
}

// sidecar writes the sidecar of one file when it is missing or out of
// date (done); reason says why it did not.
func (c *call) sidecar(k *kit, dl *datadir.Dir, man *manifest, rel string, e manifestEntry, course int64, figs *figureGraph) (done bool,
	reason string,
) {
	md := rel + ".md"
	if _, taken := man.Files[md]; taken {
		return false, "a file from Moodle has the name of its Markdown file"
	}
	if utf8.RuneCountInString(md) > datadir.MaxPathRunes {
		return false, "the path of its Markdown file would be too long; use a shorter into"
	}
	if c.ctx.Err() != nil {
		return false, "time ran out; call again to write the rest"
	}
	exists, err := dl.Exists(md)
	if err != nil {
		return false, diskReason(err)
	}
	s := e.Markdown
	if exists && s != nil && s.Version == markdownVersion && s.From == e.SHA256 {
		return false, ""
	}
	mode := datadir.Create
	if exists {
		h, _, err := dl.Hash(md)
		switch {
		case err != nil:
			return false, diskReason(err)
		case s == nil || h != s.SHA256:
			return false, "a file of its Markdown file's name is there that moodlemcp did not write; it is left as it is"
		}
		mode = datadir.Replace
	}
	data, err := dl.ReadFile(rel, maxFileBytes)
	switch {
	case errors.Is(err, datadir.ErrTooLarge):
		return false, "larger than the " + strconv.Itoa(maxFileBytes>>20) + " MB moodlemcp reads as text"
	case err != nil:
		return false, diskReason(err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != e.SHA256 {
		return false, "the file was changed here; its Markdown file is left as it is"
	}
	d, reason := extractLocal(c.ctx, k.reg.files, data, path.Base(rel))
	if reason != "" {
		return false, reason
	}
	text := sidecarText(d, path.Base(rel), e, course, c.ws.Base.String()+moodle.FileScript+(&url.URL{Path: e.Source}).EscapedPath())
	text = sidecarFigures(text, figs.of(e.Source), e.SHA256)
	w, err := dl.Write(md, strings.NewReader(text), maxMarkdownBytes, mode)
	if err != nil {
		return false, diskReason(err)
	}
	e.Markdown = &sidecarEntry{Version: markdownVersion, From: e.SHA256, SHA256: w.SHA256}
	man.Files[rel] = e
	return true, ""
}

// extractLocal reads a file of the folder as text within the registry's
// budget of file reads and markdownTimeout.
func extractLocal(ctx context.Context, gate *fileGate, data []byte, name string) (*doctext.Doc, string) {
	ctx, cancel := context.WithTimeout(ctx, markdownTimeout)
	defer cancel()
	n := int64(len(data))
	if gate.acquire(ctx, n) != nil {
		return nil, "time ran out while other file reads used the budget for files; call again"
	}
	defer gate.release(n)
	d, err := doctext.Extract(ctx, data, name, "", doctext.DefaultLimits())
	switch {
	case err != nil:
		return nil, PublicError(docError(err))
	case slices.Contains(d.Notes, doctext.NoteTimeout):
		return nil, "reading took too long; call again to try once more"
	}
	return d, ""
}

// sidecarText is a sidecar: a header (the file, its SHA-256, its pages,
// where to fetch it), then the text (doctext.Markdown), with a line on
// how to see each page that is mostly a figure. sidecarFigures then
// quotes the figures saved for its pages.
func sidecarText(d *doctext.Doc, name string, e manifestEntry, course int64, fileURL string) string {
	units := d.Unit + "s"
	var b strings.Builder
	b.WriteString("# " + name + "\n\n")
	b.WriteString("- Source: " + name + ", the file next to this one (SHA-256 " + e.SHA256 + ")\n")
	b.WriteString("- " + strings.ToUpper(units[:1]) + units[1:] + ": " + strconv.Itoa(d.Units()) + "\n")
	b.WriteString("- Moodle: courseId " + strconv.FormatInt(course, 10) + ", fileUrl " + fileURL + "\n")
	b.WriteString("- Generated from the file by moodlemcp (Markdown version " + strconv.Itoa(markdownVersion) +
		"); the file is the source: check exact wording, formulas and figures there.\n")
	if len(d.Notes) > 0 {
		b.WriteString("- Notes: " + strings.Join(d.Notes, "; ") + "\n")
	}
	b.WriteString("\n")
	b.WriteString(d.Markdown(func(n int) string {
		args := struct {
			CourseID int64  `json:"courseId"`
			FileURL  string `json:"fileUrl"`
			As       string `json:"as"`
			Pages    string `json:"pages,omitempty"`
		}{course, fileURL, "original", ""}
		how := "fetch the file"
		if d.Kind == doctext.KindPDF {
			args.Pages, how = strconv.Itoa(n), "fetch it as a PDF"
		}
		j, _ := json.Marshal(args) // strings and numbers only: it cannot fail
		return "> " + strings.ToUpper(d.Unit[:1]) + d.Unit[1:] + " " + strconv.Itoa(n) + " is mostly a figure: " + how +
			" with " + ToolReadFile + " " + string(j) + hintSave
	}))
	return b.String()
}
