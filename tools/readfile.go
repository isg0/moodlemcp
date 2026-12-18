// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/moodle"
)

// ToolReadFile reads a course file as text.
const ToolReadFile = "moodle_read_file"

// Limits of moodle_read_file.
const (
	// maxFileBytes is the largest file read (10 MB).
	maxFileBytes = 10 << 20
	// wholeTokens: a file up to this many tokens is answered whole.
	wholeTokens = 2000
	// hintTokens: above this, the answer carries the reading hint.
	hintTokens = 8000
	// maxReadRunes caps the text of one answer (about 4k tokens).
	maxReadRunes = 16_000
	// maxOutline caps the outline entries of one answer.
	maxOutline = 120
	// maxHits caps the hits of a find.
	maxHits = 30
)

// readingHint is the advice on long documents (F-K): delegate skimming,
// read exact parts yourself.
const readingHint = "Long document: let a small, fast model (a subagent, if your client has one) skim or summarize parts with " +
	"page or section references; read the original parts yourself where exactness matters (exercise text, method, notation, " +
	"numbers, formulas, exam rules)."

type readFileIn struct {
	CourseID int64  `json:"courseId"`
	FileURL  string `json:"fileUrl"`
	Mode     string `json:"mode,omitempty"`
	Query    string `json:"query,omitempty"`
	Section  int    `json:"section,omitempty"`
	Pages    string `json:"pages,omitempty"`
	Cells    string `json:"cells,omitempty"`
	Entry    string `json:"entry,omitempty"`
	Continue string `json:"continue,omitempty"`
	Detail   string `json:"detail,omitempty"`
	// As asks for more than the text: the file itself (original), an
	// image downscaled (image), an SVG's markup or a sheet's formulas
	// (source).
	As string `json:"as,omitempty"`
}

type readFileOut struct {
	answerMeta
	CourseID int64  `json:"courseId"`
	File     string `json:"file"`
	Entry    string `json:"entry,omitempty"`
	Kind     string `json:"kind"`
	// Unit names what ranges count (page, slide, sheet, line); Units
	// how many there are.
	Unit  string `json:"unit"`
	Units int    `json:"units"`
	Bytes int    `json:"bytes"`
	// Cost estimates the model tokens of the whole extracted text (the
	// name avoids "token", which the redaction drops).
	Cost int `json:"cost"`
	// Original estimates the original file (a PDF's pages as images and
	// text, an image), sent only with as original or image.
	Original string   `json:"original,omitempty"`
	Partial  bool     `json:"partial,omitempty"`
	Notes    []string `json:"notes,omitempty"`
	Removed  []string `json:"removed,omitempty"`
	TestFile bool     `json:"testFile,omitempty"`
	Hint     string   `json:"readingHint,omitempty"`
	Mode     string   `json:"mode"`

	Outline    []doctext.Section `json:"outline,omitempty"`
	OutlineCut bool              `json:"outlineCut,omitempty"`
	// LittleText and ImageHeavy list pages or slides with little text
	// (a figure, a formula, a scan) or mostly images.
	LittleText []int             `json:"littleText,omitempty"`
	ImageHeavy []int             `json:"imageHeavy,omitempty"`
	Samples    map[string]string `json:"samples,omitempty"`
	Markers    []doctext.Marker  `json:"markers,omitempty"`

	Query string        `json:"query,omitempty"`
	Hits  []doctext.Hit `json:"hits,omitempty"`
	Found *int          `json:"found,omitempty"`

	Text     *string `json:"text,omitempty"`
	From     int     `json:"from,omitempty"`
	To       int     `json:"to,omitempty"`
	Continue string  `json:"continue,omitempty"`

	Image *doctext.Image `json:"image,omitempty"`

	// SentPages and SentBytes: the pages of a PDF sent as a new PDF (as
	// original with pages) and its size.
	SentPages []int `json:"sentPages,omitempty"`
	SentBytes int   `json:"sentBytes,omitempty"`

	// Figures are the saved descriptions of figures on the pages the
	// answer covers (moodle_graph_write op figure).
	Figures []fileFigure `json:"figures,omitempty"`

	// source, sha and modified are the file read: its path on Moodle,
	// the SHA-256 of the bytes ("" for a text kept from an earlier read)
	// and Moodle's time (0 when unknown).
	source   string
	sha      string
	modified int64
	// pagesFrom and pagesTo are the range a read asked for (to 0: the
	// end), 0 without one.
	pagesFrom, pagesTo int
}

func (k *kit) readFileTool() *Tool {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	t := readTool(k, ToolReadFile, "Read a course file",
		"Read a course file as text: PDF, Office, slides with notes, sheets, text, code, LaTeX, notebooks, SVG, zip. "+
			"Small files come whole, larger ones as an outline with ranges and token estimates; then read a section or pages, "+
			"or find words; follow continue. as: original (the file; with pages only those PDF pages, at most 10), image (1024 px), source (SVG markup, formulas).",
		obj(map[string]any{
			"courseId": courseIDProp,
			"fileUrl":  str("file link from a moodlemcp answer"),
			"mode":     map[string]any{"type": "string", "enum": []string{"outline", "find", "read"}},
			"query":    str("find these words"),
			"section":  intProp("outline index", 1, 0),
			"pages":    str("range, e.g. 3-10 (read, outline); with as original also a list, 4,9,12-14"),
			"cells":    str("sheet cells, e.g. 2!B2:D40"),
			"entry":    str("zip entry"),
			"continue": str("from the last answer"),
			"as":       map[string]any{"type": "string", "enum": []string{"original", "image", "source"}},
			"detail":   detailProp(),
		}, "courseId", "fileUrl"),
		[]string{moodle.FnContents},
		func(c *call, in readFileIn) (any, error) {
			var gate, decodes *fileGate
			if k.reg != nil {
				gate, decodes = k.reg.files, k.reg.decodes
			}
			return c.readFile(k.reg, gate, decodes, in)
		})
	t.OutputSchema = outSchema[readFileOut]()
	// The answer's attachments ride in the value (fileAnswer) through
	// readTool; here they move to the result.
	inner := t.Handler
	t.Handler = func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
		res, err := inner(ctx, s, p, r)
		if res != nil {
			if fa, ok := res.Value.(fileAnswer); ok {
				res.Value, res.Attachments = fa.out, fa.attachments
			}
			if out, ok := res.Value.(readFileOut); ok {
				k.readFigures(ctx, &out)
				res.Value = out
			}
		}
		return res, err
	}
	return t
}

// fileAnswer is an answer of moodle_read_file with binary content.
type fileAnswer struct {
	out         readFileOut
	attachments []Attachment
}

// Errors of moodle_read_file (fixed texts).
var (
	errFileNotInCourse = inputError("this file is not part of the course's contents; use a file link from moodle_course_contents " +
		"or another moodlemcp answer for this course")
	errNeedQuery    = inputError("mode find needs a query")
	errPages        = inputError("pages must look like 3, 3-10 or 3-")
	errEntryArchive = inputError("entry works only for zip and tar archives")
	errAsImage      = inputError("only images can be sent as an image; use as \"original\" for the file itself")
	errSVGImage     = inputError("an SVG drawing is never sent as an image; as \"source\" gives its markup, the default its words")
	errAsSource     = inputError("as \"source\" works for SVG drawings and spreadsheets (formulas)")
	errFilesBusy    = inputError("other file reads use this server's budget for files at the moment; try again in a minute")
	errTooLargeSend = inputError("the file is larger than 5 MB, the most sent as a file or image; read its text instead")
)

// findNote tells how to find more when the words of a query are not
// found together.
const findNote = "no place holds all these words within three lines; try one word"

// formulasNote tells that a sheet has formulas and how to see them.
const formulasNote = "cells show the computed values; cells with as \"source\" show the formulas"

func (c *call) readFile(reg *Registry, gate, decodes *fileGate, in readFileIn) (any, error) {
	if err := c.allowed(in.CourseID); err != nil {
		return nil, err
	}
	path, err := moodle.FilePath(c.ws.Base, in.FileURL)
	if err != nil {
		return nil, err
	}
	if in.Mode == "find" && strings.TrimSpace(in.Query) == "" {
		return nil, errNeedQuery
	}
	meta, err := c.checkedFileInCourse(reg, in.CourseID, path)
	if err != nil {
		return nil, err
	}
	// The text of a file read lately (by this user, at this version of
	// the file) is answered without fetching the file again.
	textKey, cacheable := "", false
	if in.As == "" && meta.size > 0 {
		textKey, cacheable = c.cacheKey(reg, "text-cache", path, in.Entry, meta.modified, meta.size)
	}
	if cacheable {
		if ct, ok := reg.texts.get(textKey); ok {
			out := readFileOut{CourseID: in.CourseID, File: ct.name, Bytes: ct.bytes, TestFile: doctext.IsTestFile(ct.name),
				source: path, modified: meta.modified}
			if in.Entry != "" {
				out.Entry, out.TestFile = in.Entry, doctext.IsTestFile(in.Entry)
			}
			return docAnswer(out, ct.doc, in)
		}
	}
	// The registry's budget of file reads at once (SEC 3), held until
	// the answer is made.
	if gate.acquire(c.ctx, maxFileBytes) != nil {
		return nil, errFilesBusy
	}
	defer gate.release(maxFileBytes)
	f, err := c.ws.File(c.ctx, path, maxFileBytes)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(f.Data)
	out := readFileOut{CourseID: in.CourseID, File: f.Name, Bytes: len(f.Data), TestFile: doctext.IsTestFile(f.Name),
		source: path, sha: hex.EncodeToString(sum[:]), modified: meta.modified}
	kind := doctext.Detect(f.Name, f.MIME, f.Data)
	switch {
	case kind == "image":
		return imageAnswer(c.ctx, decodes, out, f, in.As)
	case in.As == "original" && strings.TrimSpace(in.Pages) != "":
		return c.pagesAnswer(out, f, kind, in.Pages)
	case in.As == "original":
		return c.originalAnswer(out, f, kind)
	case in.As == "image" && kind == doctext.KindSVG:
		return nil, errSVGImage
	case in.As == "image":
		return nil, errAsImage
	case in.As == "source" && kind == doctext.KindSVG && in.Entry == "":
		d, err := doctext.SVGSource(c.ctx, f.Data, doctext.DefaultLimits())
		if err != nil {
			return nil, docError(err)
		}
		in.Mode = cmp.Or(in.Mode, "read")
		ans, err := docAnswer(out, d, in)
		if a, ok := ans.(readFileOut); ok && a.Mode == "read" {
			a.Mode = "source"
			return a, err
		}
		return ans, err
	}
	var d *doctext.Doc
	switch {
	case in.Entry != "" && kind != doctext.KindArchive:
		return nil, errEntryArchive
	case in.Entry != "":
		out.Entry = in.Entry
		d, err = doctext.ExtractEntry(c.ctx, f.Data, f.Name, in.Entry, doctext.DefaultLimits())
		out.TestFile = doctext.IsTestFile(in.Entry)
	default:
		d, err = doctext.Extract(c.ctx, f.Data, f.Name, f.MIME, doctext.DefaultLimits())
	}
	if err != nil {
		return nil, docError(err)
	}
	if in.As == "source" && d.Unit != doctext.UnitSheet {
		return nil, errAsSource
	}
	if cacheable {
		reg.texts.put(textKey, cachedText{doc: d, name: f.Name, bytes: len(f.Data)}, d.Size())
	}
	return docAnswer(out, d, in)
}

// checkedFileInCourse is fileInCourse, its result kept for a minute
// (a file is often read in several calls in a row); only a file found
// in the course is kept.
func (c *call) checkedFileInCourse(reg *Registry, courseID int64, path string) (fileMeta, error) {
	key, ok := c.cacheKey(reg, "course-file", courseID, path)
	if ok {
		if m, hit := reg.checks.get(key); hit {
			return m, nil
		}
	}
	m, err := c.fileInCourse(courseID, path)
	if err == nil && ok {
		reg.checks.put(key, m, 1)
	}
	return m, err
}

// originalAnswer sends the file itself, its estimate in the value (a
// PDF's pages are counted when its text can be read).
func (c *call) originalAnswer(out readFileOut, f moodle.FileData, kind string) (any, error) {
	if len(f.Data) > MaxAttachmentBytes {
		return nil, errTooLargeSend
	}
	out.Kind, out.Mode = cmp.Or(kind, "file"), "original"
	if kind == doctext.KindPDF {
		if d, err := doctext.Extract(c.ctx, f.Data, f.Name, f.MIME, doctext.DefaultLimits()); err == nil {
			out.Unit, out.Units, out.Cost = d.Unit, d.Units(), d.Tokens()
			out.Original = pdfEstimate(out.Units)
		}
	}
	mime := f.MIME
	if kind == doctext.KindPDF {
		mime = "application/pdf"
	}
	return fileAnswer{out: out, attachments: []Attachment{{MIME: cmp.Or(mime, "application/octet-stream"), Data: f.Data, Name: f.Name}}}, nil
}

// pdfEstimate is the token estimate of a PDF of n pages as text and
// images: about 1.5-3k text and 1-1.6k image tokens per page (F-A UPDATE).
func pdfEstimate(n int) string {
	return "about " + strconv.Itoa(n*2500) + "-" + strconv.Itoa(n*4600) + " tokens as a PDF (" + strconv.Itoa(n) +
		" pages as text and images)"
}

// fileInCourse checks that a file belongs to the course: its context is
// one of the course's activities, or the course's contents link it (a
// section summary, a description) and the link stays inside the course:
// an activity context of the course, or a section file (course/section)
// of one of the course's sections (SEC 9). A link into another course's
// context is refused like a file that is not linked at all.
// It returns what the contents say of the file's version.
func (c *call) fileInCourse(courseID int64, path string) (fileMeta, error) {
	res, err := c.one(moodle.ContentsReq(courseID, 0))
	if err != nil {
		return fileMeta{}, err
	}
	var secs []struct {
		ID      int64 `json:"id"`
		Modules []struct {
			ContextID int64 `json:"contextid"`
			Contents  []struct {
				FileURL      string `json:"fileurl"`
				FileSize     int64  `json:"filesize"`
				TimeModified int64  `json:"timemodified"`
			} `json:"contents"`
		} `json:"modules"`
	}
	_ = json.Unmarshal(res.Raw, &secs)
	ctx := moodle.FileContext(path)
	ownSection := false
	for _, s := range secs {
		for _, m := range s.Modules {
			if m.ContextID > 0 && m.ContextID == ctx {
				var meta fileMeta
				for _, f := range m.Contents {
					if p, err := moodle.FilePath(c.ws.Base, f.FileURL); err == nil && p == path {
						meta = fileMeta{modified: f.TimeModified, size: f.FileSize}
					}
				}
				return meta, nil
			}
		}
		if id, ok := sectionFile(path); ok && id == s.ID {
			ownSection = true
		}
	}
	if !ownSection {
		return fileMeta{}, errFileNotInCourse
	}
	found := false
	walkStrings(res.Raw, func(s string) {
		for _, u := range reFileLink.FindAllString(s, 50) {
			if p, err := moodle.FilePath(c.ws.Base, u); err == nil && p == path {
				found = true
			}
		}
	})
	if !found {
		return fileMeta{}, errFileNotInCourse
	}
	return fileMeta{}, nil
}

// sectionFile reads the section id of a section summary's file
// ("/<course context>/course/section/<section id>/...": Moodle's
// core_course_get_contents formats a section summary in the course
// context, component course, file area section, item the section id).
func sectionFile(path string) (int64, bool) {
	parts := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 5)
	if len(parts) < 5 || parts[1] != "course" || parts[2] != "section" {
		return 0, false
	}
	id, err := strconv.ParseInt(parts[3], 10, 64)
	return id, err == nil && id > 0
}

// reFileLink is a file link inside a text of an answer.
var reFileLink = regexp.MustCompile(`https?://[^\s"'<>]+pluginfile\.php/[^\s"'<>]+`)

// walkStrings calls fn with every string of a JSON document.
func walkStrings(raw []byte, fn func(string)) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		if s, ok := tok.(string); ok && strings.Contains(s, "pluginfile.php") {
			fn(s)
		}
	}
}

// docError turns a reader's error into a public one (its texts are
// fixed).
func docError(err error) error {
	// ErrImageFormat first: it is an ErrUnsupported too, with a more precise text.
	for _, known := range []error{doctext.ErrImageFormat, doctext.ErrUnsupported, doctext.ErrBroken, doctext.ErrTooLarge, doctext.ErrEncrypted,
		doctext.ErrImage, doctext.ErrNoEntry, doctext.ErrNoSection, doctext.ErrRange, doctext.ErrCursor, doctext.ErrNoSheet,
		doctext.ErrCells} {
		if errors.Is(err, known) {
			return inputError(known.Error())
		}
	}
	return err
}

// imageAnswer describes an image: format, size and the token estimate of
// sending it (downscaled to 1024 pixels on the long side); with as image
// it sends it so, with as original as it is. decodes lets one picture be
// shrunk at a time.
func imageAnswer(ctx context.Context, decodes *fileGate, out readFileOut, f moodle.FileData, as string) (any, error) {
	if as == "source" {
		return nil, errAsSource
	}
	info, err := doctext.ImageInfo(f.Data)
	if err != nil {
		return nil, docError(err)
	}
	out.Kind, out.Mode, out.Image = "image", "info", &info
	w, h := info.Width, info.Height
	if long := max(w, h); long > 1024 {
		w, h = w*1024/long, h*1024/long
	}
	out.Original = "about " + strconv.Itoa(doctext.ImageTokens(w, h)) + " tokens as an image of " + strconv.Itoa(w) + "×" +
		strconv.Itoa(h) + " pixels"
	switch as {
	case "original":
		if len(f.Data) > MaxAttachmentBytes {
			return nil, errTooLargeSend
		}
		out.Mode = "original"
		return fileAnswer{out: out, attachments: []Attachment{{MIME: cmp.Or(f.MIME, "image/"+info.Format), Data: f.Data, Name: f.Name}}}, nil
	case "image":
		if decodes.acquire(ctx, 1) != nil {
			return nil, errFilesBusy
		}
		data, mime, _, _, err := doctext.DownscaleContext(ctx, f.Data, 1024)
		decodes.release(1)
		if err != nil {
			return nil, docError(err)
		}
		if len(data) > MaxAttachmentBytes {
			return nil, errTooLargeSend
		}
		out.Mode = "image"
		return fileAnswer{out: out, attachments: []Attachment{{MIME: mime, Data: data, Name: f.Name}}}, nil
	}
	return out, nil
}

// docAnswer answers a document by mode.
func docAnswer(out readFileOut, d *doctext.Doc, in readFileIn) (any, error) {
	out.Kind, out.Unit, out.Units, out.Cost = d.Kind, d.Unit, d.Units(), d.Tokens()
	out.Partial, out.Notes, out.Removed = d.Partial, d.Notes, d.Removed
	if d.Kind == doctext.KindPDF {
		out.Original = pdfEstimate(out.Units)
	}
	if d.HasFormulas() {
		out.Notes = append(slices.Clone(out.Notes), formulasNote)
	}
	for _, u := range d.UnitInfos() {
		if u.LittleText {
			out.LittleText = append(out.LittleText, u.N)
		}
		if u.ImageHeavy {
			out.ImageHeavy = append(out.ImageHeavy, u.N)
		}
	}
	if h := visualPages(out); h != "" {
		out.Notes = append(slices.Clone(out.Notes), h)
	}
	if d.Kind == doctext.KindCode || d.Kind == doctext.KindNotebook || d.Kind == doctext.KindLaTeX {
		out.Markers = d.Markers(40)
	}
	mode := in.Mode
	if mode == "" {
		switch {
		case in.Query != "":
			mode = "find"
		case strings.HasPrefix(in.Continue, cursorOutline):
			mode = "outline"
		case in.Section > 0 || in.Pages != "" || in.Cells != "" || in.Continue != "" || out.Cost <= wholeTokens:
			mode = "read"
		default:
			mode = "outline"
		}
	}
	out.Mode = mode
	switch mode {
	case "outline":
		// The hint helps to plan the reading of a long document, once.
		if out.Cost > hintTokens {
			out.Hint = readingHint
		}
		sel, err := outlineSelection(in)
		if err != nil {
			return nil, err
		}
		var next int
		out.Outline, out.OutlineCut, next = d.OutlinePart(sel, maxOutline)
		if next > 0 {
			out.Continue = cursorOutline + strconv.Itoa(next)
			if in.Pages != "" {
				out.Continue += " pages " + strings.TrimSpace(in.Pages)
			}
		}
		if !wantsFull(in.Detail) {
			for i := range out.Outline {
				out.Outline[i].Preview = ""
			}
		}
		if d.Unit == doctext.UnitSheet {
			out.Samples = map[string]string{}
			for _, sec := range out.Outline[:min(len(out.Outline), 5)] {
				if c, err := d.Cells(sec.From, "1:6", 1500); err == nil {
					out.Samples[strconv.Itoa(sec.From)] = c.Text
				}
			}
		}
	case "find":
		if strings.TrimSpace(in.Query) == "" {
			return nil, errNeedQuery
		}
		hits, total := d.Find(in.Query, maxHits)
		out.Query, out.Hits, out.Found = in.Query, hits, &total
		if total == 0 && len(strings.Fields(in.Query)) > 1 {
			out.Notes = append(slices.Clone(out.Notes), findNote)
		}
	default:
		return readPart(out, d, in)
	}
	return out, nil
}

// readPart is mode read: cells, a section, a range, a cursor or the
// start of the document.
func readPart(out readFileOut, d *doctext.Doc, in readFileIn) (any, error) {
	var ch doctext.Chunk
	var err error
	switch {
	case in.Cells != "":
		sheet, rng, ok := parseSheetCells(in.Cells)
		if !ok {
			return nil, docError(doctext.ErrNoSheet)
		}
		formulas := in.As == "source"
		if formulas {
			ch, err = d.Formulas(sheet, rng, maxReadRunes)
		} else {
			ch, err = d.Cells(sheet, rng, maxReadRunes)
		}
		ch.Continue = sheetCursor(ch.Continue, sheet)
	case strings.HasPrefix(in.Continue, cursorCells), strings.HasPrefix(in.Continue, cursorFormulas):
		cells, formulas := parseCellsCursor(in.Continue)
		next := readFileIn{Cells: cells}
		if formulas {
			next.As = "source"
		}
		return readPart(out, d, next)
	default:
		sel := doctext.Selection{Section: in.Section, Cursor: in.Continue}
		if in.Pages != "" {
			if sel.From, sel.To, err = parsePages(in.Pages); err != nil {
				return nil, err
			}
			out.pagesFrom, out.pagesTo = sel.From, cmp.Or(sel.To, d.Units())
		}
		ch, err = d.Read(sel, maxReadRunes)
	}
	if err != nil {
		return nil, docError(err)
	}
	out.Text, out.From, out.To, out.Continue = &ch.Text, ch.From, ch.To, ch.Continue
	return out, nil
}

// Prefixes of the continue value of a cell range ("cells 2!A7:A50",
// "formulas 2!A7:A50"; doctext's cursor syntax) and of an outline that
// goes on ("outline 121", "outline 121 pages 40-90").
const (
	cursorCells    = "cells "
	cursorFormulas = "formulas "
	cursorOutline  = "outline "
)

// outlineSelection is the part of the outline asked for: pages, and the
// entry an outline's continue value goes on from (with the pages it
// carries).
func outlineSelection(in readFileIn) (doctext.OutlineSelection, error) {
	var sel doctext.OutlineSelection
	pages := in.Pages
	if in.Continue != "" {
		rest, ok := strings.CutPrefix(in.Continue, cursorOutline)
		first, p, hasPages := strings.Cut(rest, " pages ")
		n, err := strconv.Atoi(first)
		if !ok || err != nil || n < 1 {
			return sel, docError(doctext.ErrCursor)
		}
		sel.First = n
		if hasPages && pages == "" {
			pages = p
		}
	}
	if pages != "" {
		var err error
		if sel.From, sel.To, err = parsePages(pages); err != nil {
			return sel, err
		}
	}
	return sel, nil
}

// parseCellsCursor splits a cell range's continue value into its cells
// ("2!A7:A50") and whether it reads formulas.
func parseCellsCursor(cursor string) (cells string, formulas bool) {
	if rest, ok := strings.CutPrefix(cursor, cursorFormulas); ok {
		return rest, true
	}
	return strings.TrimPrefix(cursor, cursorCells), false
}

// parseSheetCells reads "2!B2:D40" (sheet 2) or "B2:D40" (sheet 1).
func parseSheetCells(s string) (sheet int, rng string, ok bool) {
	name, rest, found := strings.Cut(s, "!")
	if !found {
		return 1, s, true
	}
	n, err := strconv.Atoi(strings.TrimSpace(name))
	if err != nil {
		return 0, "", false
	}
	return n, rest, true
}

// sheetCursor names the sheet in a cell range's continue value when the
// reader left it out, so the next part stays on that sheet (F-FILE 5).
func sheetCursor(cursor string, sheet int) string {
	for _, pre := range []string{cursorCells, cursorFormulas} {
		if rest, ok := strings.CutPrefix(cursor, pre); ok && !strings.Contains(rest, "!") {
			return pre + strconv.Itoa(sheet) + "!" + rest
		}
	}
	return cursor
}

// parsePages reads "3", "3-10" or "3-" (to the end).
func parsePages(s string) (from, to int, err error) {
	a, b, isRange := strings.Cut(strings.TrimSpace(s), "-")
	from, err1 := strconv.Atoi(strings.TrimSpace(a))
	if err1 != nil || from < 1 {
		return 0, 0, errPages
	}
	switch {
	case !isRange:
		return from, from, nil
	case strings.TrimSpace(b) == "":
		return from, 0, nil
	}
	to, err2 := strconv.Atoi(strings.TrimSpace(b))
	if err2 != nil || to < from {
		return 0, 0, errPages
	}
	return from, to, nil
}
