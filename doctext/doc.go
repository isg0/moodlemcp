// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package doctext reads the text and the structure of a document held in
// memory: PDF, Word (docx), PowerPoint (pptx), Excel (xlsx), OpenDocument
// text, presentations and spreadsheets (odt, odp, ods), RTF, HTML,
// Markdown, plain text, CSV and source code. Nothing is written to disk
// and nothing is fetched.
//
// Extract turns the bytes into a Doc. A Doc offers three views:
//
//   - Outline: a table of contents (bookmarks, heading styles, slide
//     titles, Markdown and HTML headings, numbered headings, exercises and
//     their subtasks, code declarations; else one entry per page), each
//     entry with its range, a preview and a token estimate.
//   - Find: the places of a phrase or of words, with the section and a
//     short snippet.
//   - Read: one section, a range of pages, slides, sheets or lines, or a
//     cursor from an earlier Read, cut to a size with a cursor to go on.
//
// Every reader is bounded (Limits): archive entries, uncompressed bytes,
// compression ratio, PDF objects and stream sizes, lines and a time
// budget through the context. A document whose encoding defeats the
// reader is answered as far as it goes, with Partial set and a note.
package doctext

import (
	"bytes"
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Errors of Extract. Their texts are fixed and never quote the document.
var (
	// ErrUnsupported: the file is of a type this package does not read.
	ErrUnsupported = errors.New("this file type cannot be read as text")
	// ErrImage: the file is an image; there is no text to read.
	ErrImage = errors.New("this file is an image; there is no text to read")
	// ErrBroken: the file is damaged or not what its name says.
	ErrBroken = errors.New("the file is damaged or not of the type its name says")
	// ErrTooLarge: the file is past a limit (size, entries, compression
	// ratio) before any text could be read.
	ErrTooLarge = errors.New("the file is too large or too deeply compressed to read")
	// ErrEncrypted: the file is encrypted with a password.
	ErrEncrypted = errors.New("the file is protected with a password; its text cannot be read")
)

// Limits bound the work of one Extract.
type Limits struct {
	// MaxEntries caps the entries of an archive (docx, pptx, ...).
	MaxEntries int
	// MaxUncompressed caps the bytes unpacked in all (archive entries,
	// PDF streams).
	MaxUncompressed int64
	// MaxRatio caps the compression ratio of one archive entry.
	MaxRatio int64
	// MaxStream caps one unpacked PDF stream or archive entry.
	MaxStream int64
	// MaxObjects caps the PDF objects read.
	MaxObjects int
	// MaxUnits caps the pages, slides or sheets read.
	MaxUnits int
	// MaxLines caps the lines of text kept.
	MaxLines int
	// MaxText caps the bytes of text kept: the lines, and the cells of
	// sheets, which may have half of it. A repeated row or cell and a
	// shared string count each time they appear, an empty cell kept as
	// padding counts slotCost bytes.
	MaxText int64
}

// DefaultLimits are the limits for files of up to about 10 MB.
func DefaultLimits() Limits {
	return Limits{
		MaxEntries:      4000,
		MaxUncompressed: 96 << 20,
		MaxRatio:        200,
		MaxStream:       32 << 20,
		MaxObjects:      300_000,
		MaxUnits:        3000,
		MaxLines:        200_000,
		MaxText:         32 << 20,
	}
}

// Units of a Doc.
const (
	UnitPage  = "page"
	UnitSlide = "slide"
	UnitSheet = "sheet"
	UnitLine  = "line"
)

// Kinds of a Doc.
const (
	KindPDF      = "pdf"
	KindDocx     = "docx"
	KindPptx     = "pptx"
	KindXlsx     = "xlsx"
	KindOdt      = "odt"
	KindOdp      = "odp"
	KindOds      = "ods"
	KindRTF      = "rtf"
	KindHTML     = "html"
	KindMarkdown = "markdown"
	KindText     = "text"
	KindCSV      = "csv"
	KindCode     = "code"
)

// Notes of a partial Doc (fixed texts).
const (
	NoteFonts     = "some fonts could not be decoded; parts of the text are missing or garbled"
	NoteFilter    = "some parts use a compression this reader does not support; their text is missing"
	NoteCapped    = "the file is larger than the reader's limits; only its first part was read"
	NoteTimeout   = "reading took too long; only the first part was read"
	NoteNoText    = "no text found: the file may be scanned or made of images"
	NoteBroken    = "parts of the file are damaged; their text is missing"
	NoteEncrypted = "the file is encrypted; its text could not be read"
)

// line is one line of the extracted text.
type line struct {
	text string
	// unit is the page, slide or sheet (1-based); for line documents
	// the line's own number.
	unit int
	// level > 0 marks a heading of that level from the file's own
	// structure (heading styles, slide titles, Markdown or HTML
	// headings, code declarations).
	level int
	// region is where on its page the line is, if known.
	region region
	// emph: the line stands out from its page's body text (a larger
	// font, or bold where the body is not), as headings do in a PDF.
	emph bool
}

// region is the part of a page a line is in.
type region int8

// Regions of a line (regionUnknown: the page's size is not known).
const (
	regionUnknown region = iota
	regionTop
	regionMiddle
	regionBottom
)

// unitStat is what is known of one page, slide or sheet.
type unitStat struct {
	chars  int
	images int
	// drawings counts the painted vector paths (lines, curves, boxes)
	// of a PDF page.
	drawings int
	// title is a heading of the unit itself (a slide title, a sheet
	// name), if the format names one.
	title string
	// head is the line of a PDF page set in a larger font than the
	// rest (its title), if one stands out.
	head string
	// overlay is the page that shows this page's text, which it repeats
	// (overlays, animation steps); overlayFrom on that page is the first
	// page whose text it shows.
	overlay, overlayFrom int
}

// figure tells whether a unit shows an image or a vector drawing.
func (u unitStat) figure() bool { return u.images > 0 || u.drawings >= drawingPaths }

// drawingPaths: a page with this many painted paths shows a drawing (a
// diagram), not only rules and boxes around text.
const drawingPaths = 12

// mark is a heading placed by the format at a unit (a PDF bookmark).
type mark struct {
	title string
	level int
	unit  int
}

// Doc is an extracted document. It is read-only after Extract and safe
// for use by several goroutines.
type Doc struct {
	// Kind is the document type (KindPDF, ...).
	Kind string
	// Unit is what ranges count: pages, slides, sheets or lines.
	Unit string
	// Partial: the text is incomplete; Notes say why.
	Partial bool
	Notes   []string
	// Removed names the noise left out once each: repeated page
	// headers and footers, page numbers, license headers.
	Removed []string

	lines []line
	units []unitStat
	marks []mark
	secs  []Section
	// titles, when set, makes the title of a heading line (LaTeX: the
	// text in the braces).
	titles func(string) string
	// source: a line document whose units are the lines of its source
	// file (text, code), kept when blank lines are dropped.
	source bool
	// sheets are the cells of a spreadsheet, per sheet (Cells).
	sheets []grid
	// landscape counts the PDF pages wider than high.
	landscape int
	// running holds the headers and footers (edgeKey) that recur in the
	// top or bottom tenth of several pages of a book without being on
	// most of them, such as a chapter's name atop each of its pages:
	// never a page's title.
	running map[string]bool
}

// Units is the number of pages, slides or sheets; for a line document the
// number of lines.
func (d *Doc) Units() int {
	if d.Unit == UnitLine {
		if len(d.lines) == 0 {
			return 0
		}
		return d.lines[len(d.lines)-1].unit
	}
	return len(d.units)
}

// Chars is the number of characters of the text.
func (d *Doc) Chars() int {
	n := 0
	for _, l := range d.lines {
		n += utf8.RuneCountInString(l.text) + 1
	}
	return n
}

// Tokens estimates the model tokens of the whole text.
func (d *Doc) Tokens() int { return EstimateTokens(d.Chars()) }

// EstimateTokens is a rough token count for n characters of text (about
// four characters a token for English and German prose).
func EstimateTokens(n int) int { return (n + 3) / 4 }

// UnitInfo is what is known of one page, slide or sheet.
type UnitInfo struct {
	N     int `json:"n"`
	Chars int `json:"chars"`
	// ImageHeavy: the unit shows images and holds little text.
	ImageHeavy bool `json:"imageHeavy,omitempty"`
	// LittleText: the unit holds little text: a figure, a formula or a
	// scanned page.
	LittleText bool `json:"littleText,omitempty"`
}

// Thresholds of UnitInfo.
const (
	littleText = 80
	imageText  = 300
)

// UnitInfos describes the pages, slides or sheets (none for a line
// document).
func (d *Doc) UnitInfos() []UnitInfo {
	if d.Unit == UnitLine {
		return nil
	}
	out := make([]UnitInfo, len(d.units))
	for i, u := range d.units {
		out[i] = UnitInfo{N: i + 1, Chars: u.chars, ImageHeavy: u.figure() && u.chars < imageText, LittleText: u.chars < littleText}
	}
	return out
}

func (d *Doc) note(n string) {
	d.Partial = true
	for _, have := range d.Notes {
		if have == n {
			return
		}
	}
	d.Notes = append(d.Notes, n)
}

// removed names a kind of noise left out, once.
func (d *Doc) removed(what string) {
	for _, have := range d.Removed {
		if have == what {
			return
		}
	}
	d.Removed = append(d.Removed, what)
}

// builder collects the lines of a document.
type builder struct {
	d   *Doc
	lim Limits
	ctx context.Context
	// full: MaxLines or MaxText was reached; cellsFull: the cells used
	// their half of MaxText.
	full, cellsFull bool
	// text counts the bytes of text kept (MaxText).
	text int64
	// src is the source line being added (line documents read from
	// source text keep its line numbers), base the lines before it.
	src, base int
}

func newBuilder(ctx context.Context, kind, unit string, lim Limits) *builder {
	return &builder{d: &Doc{Kind: kind, Unit: unit}, lim: lim, ctx: ctx}
}

// reLatexitTag: the tags around a LaTeXiT payload, which figure programs
// (draw.io, Keynote, Inkscape) write as text into a formula's label:
// <latexit sha1_base64="...">AAAB...</latexit>.
var reLatexitTag = regexp.MustCompile(`<latexit\b[^>]*>|</latexit>`)

// minPayloadRun is the shortest run of the base64 alphabet without a
// space read as an embedded payload: 120 characters are 90 bytes, longer
// than any digest a text prints (SHA-512 is 88 characters in base64, 128
// in hex, and hex has no mixed case) and than a line of a PEM key (64),
// while a LaTeXiT or data-URI payload runs to hundreds.
const minPayloadRun = 120

// rePayloadRun is such a run (padding included).
var rePayloadRun = regexp.MustCompile(`[A-Za-z0-9+/]{` + strconv.Itoa(minPayloadRun) + `,}={0,2}`)

// dropPayloads removes from a line of extracted text the LaTeXiT tags and
// the runs of base64 (minPayloadRun) that mix capitals, small letters and
// digits, as encoded binary does and words, hex digests and numbers do
// not; dropped tells whether it removed any. Other text stays, invisible
// text included: a scanned page carries its recognized text that way.
func dropPayloads(s string) (out string, dropped bool) {
	if len(s) < minPayloadRun && !strings.Contains(s, "latexit") {
		return s, false
	}
	out = reLatexitTag.ReplaceAllString(s, "")
	out = rePayloadRun.ReplaceAllStringFunc(out, func(run string) string {
		if strings.ContainsAny(run, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") && strings.ContainsAny(run, "abcdefghijklmnopqrstuvwxyz") &&
			strings.ContainsAny(run, "0123456789") {
			return ""
		}
		return run
	})
	if out == s {
		return s, false
	}
	return strings.Join(strings.Fields(out), " "), true
}

// maxLineRunes is the longest line kept whole; longer ones are wrapped.
const maxLineRunes = 1000

// add appends text as lines of a unit (0 for line documents: each line
// is its own unit), the first line a heading of level when level > 0.
// A PDF's lines lose embedded payloads (dropPayloads); a line that held
// nothing else goes.
func (b *builder) add(text string, unit, level int) {
	for i, t := range strings.Split(text, "\n") {
		lv := level
		if i > 0 {
			lv = 0
		}
		if b.d.Kind == KindPDF {
			var dropped bool
			if t, dropped = dropPayloads(t); dropped && strings.TrimSpace(t) == "" {
				continue
			}
		}
		for _, part := range wrap(cleanLine(t)) {
			b.addOne(part, unit, lv)
			lv = 0
		}
	}
}

func (b *builder) addOne(t string, unit, level int) {
	if b.full {
		return
	}
	if b.lim.MaxLines > 0 && len(b.d.lines) >= b.lim.MaxLines || b.lim.MaxText > 0 && b.text+int64(len(t)) > b.lim.MaxText {
		b.full = true
		b.d.note(NoteCapped)
		return
	}
	b.text += int64(len(t))
	if b.d.Unit == UnitLine {
		unit = len(b.d.lines) + 1
		if b.d.source {
			unit = b.src
		}
	} else if unit >= 1 && unit <= len(b.d.units) {
		b.d.units[unit-1].chars += utf8.RuneCountInString(strings.TrimSpace(t))
	}
	b.d.lines = append(b.d.lines, line{text: t, unit: unit, level: level})
}

// unit starts a new page, slide or sheet and returns its number.
func (b *builder) unit(title string) int {
	b.d.units = append(b.d.units, unitStat{title: title})
	return len(b.d.units)
}

// slotCost is what a cell kept in a sheet costs of MaxText besides its
// text.
const slotCost = 16

// cells charges n bytes of sheet cells to MaxText; false (and a note)
// when the cells' half of it is used up.
func (b *builder) cells(n int) bool {
	if b.cellsFull {
		return false
	}
	if n < 0 {
		// A negative charge would pay the budget back: it comes only
		// from counts a reader failed to bound, so reading stops.
		b.cellsFull = true
		b.d.note(NoteBroken)
		return false
	}
	if b.lim.MaxText > 0 && b.text+int64(n) > b.lim.MaxText/2 {
		b.cellsFull = true
		b.d.note(NoteCapped)
		return false
	}
	b.text += int64(n)
	return true
}

// stop tells whether the time budget ran out (and notes it) or the text
// budget is used up.
func (b *builder) stop() bool {
	if b.ctx.Err() != nil {
		b.d.note(NoteTimeout)
		return true
	}
	return b.full || b.cellsFull
}

// finish computes the outline.
func (b *builder) finish() *Doc {
	d := b.d
	d.dropRepeats()
	d.trimBlank()
	if d.Kind == KindPDF {
		d.collapseOverlays()
	}
	if d.Chars() <= len(d.lines) && (d.Kind == KindPDF || d.Unit != UnitLine) {
		d.note(NoteNoText)
	}
	d.secs = outline(d)
	return d
}

// rePageNumber is a line that only numbers its page or slide, also in
// lower-case roman numerals (front matter).
var rePageNumber = regexp.MustCompile(`(?i)^(?:(?:seite|page|folie|slide|s\.|p\.)?\s*\d{1,4}(?:\s*(?:/|of|von|aus)\s*\d{1,4})?|(?-i:[ivxlc]{1,7}))$`)

// reDigits are the numbers a repeated header or footer changes per page.
var reDigits = regexp.MustCompile(`\d+`)

// edge is how many lines at the top and bottom of a unit are looked at
// for headers and footers.
const edgeTop, edgeBottom = 2, 3

// reTrailingNumber is the page number at the end of a header or footer
// ("... · 12", "... 3/40").
var reTrailingNumber = regexp.MustCompile(`[\s\-–—·•|:,.]*\d+(?:\s*(?:/|of|von)\s*\d+)?[\s\-–—·•|]*$`)

// runningPages: a header or footer on this many pages (and fewer than
// most) is a book's running header.
const runningPages = 3

// edgeKey is how a header or footer line is compared across pages: folded,
// and at the bottom without its numbers and trailing separators (a footer
// with and without its page number is one).
func edgeKey(s string, bottom bool) string {
	s = fold(s)
	if bottom {
		s = strings.TrimRight(reDigits.ReplaceAllString(s, ""), " \t-–—·•|:,./")
	}
	return "b" + strconv.FormatBool(bottom) + strings.Join(strings.Fields(s), " ")
}

// isRunning tells whether a line is one of the document's running
// headers or footers.
func (d *Doc) isRunning(s string) bool {
	return len(d.running) > 0 && (d.running[edgeKey(s, false)] || d.running[edgeKey(s, true)])
}

// dropRepeats removes the headers and footers of pages and slides: a line
// at the top or bottom of most units, and bare page numbers there.
// Where a PDF page's size is known, top and bottom are the top and
// bottom tenth of the page, wherever the line comes in the content
// stream (office programs often write the footer first, or between the
// labels of a diagram); else the first edgeTop and last edgeBottom
// lines. A header must repeat exactly ("Thema 1", "Thema 2" are titles);
// a footer's numbers do not count, and its page number may be missing.
// Headings stay. What was removed is named once, without its number.
func (d *Doc) dropRepeats() {
	if d.Unit == UnitLine || len(d.units) < 2 {
		return
	}
	norm := edgeKey
	byUnit := map[int][]int{}
	for i, l := range d.lines {
		if strings.TrimSpace(l.text) != "" {
			byUnit[l.unit] = append(byUnit[l.unit], i)
		}
	}
	edges := map[int]string{}
	// count: on how many units a header or footer is; placed: on how
	// many it lies in the page's top or bottom tenth.
	count, placed := map[string]int{}, map[string]int{}
	for _, idx := range byUnit {
		seen := map[string]bool{}
		for k, i := range idx {
			var top, bottom bool
			switch d.lines[i].region {
			case regionUnknown:
				bottom = k >= max(len(idx)-edgeBottom, edgeTop)
				top = k < edgeTop
			case regionTop:
				top = true
			case regionBottom:
				bottom = true
			case regionMiddle:
			}
			if !top && !bottom {
				continue
			}
			n := norm(d.lines[i].text, bottom)
			edges[i] = n
			if !seen[n] {
				seen[n] = true
				count[n]++
				if d.lines[i].region != regionUnknown {
					placed[n]++
				}
			}
		}
	}
	need := max(3, len(byUnit)*6/10)
	d.markRunning(count, placed, need)
	out := d.lines[:0]
	named := map[string]bool{}
	for i, l := range d.lines {
		t := strings.TrimSpace(l.text)
		n, isEdge := edges[i]
		if isEdge && l.level == 0 && t != "" {
			pageNo := rePageNumber.MatchString(t)
			if pageNo || len(byUnit) >= 3 && count[n] >= need {
				if pageNo {
					n = "page numbers"
				}
				if !named[n] {
					named[n] = true
					d.Removed = append(d.Removed, removedEdge(t, n, pageNo))
				}
				if l.unit >= 1 && l.unit <= len(d.units) {
					d.units[l.unit-1].chars -= utf8.RuneCountInString(t)
				}
				continue
			}
		}
		out = append(out, l)
	}
	d.lines = out
}

// markRunning keeps the running headers and footers of a PDF book
// (portrait pages): those placed at a page edge on at least runningPages
// pages and found on fewer than need, the share dropRepeats removes.
func (d *Doc) markRunning(count, placed map[string]int, need int) {
	if d.Kind != KindPDF || d.landscape*2 > len(d.units) {
		return
	}
	for n, c := range placed {
		if c >= runningPages && count[n] < need {
			if d.running == nil {
				d.running = map[string]bool{}
			}
			d.running[n] = true
		}
	}
}

// removedEdge names a removed header or footer t (its edgeKey n) for
// Removed: page numbers, the text without a footer's page number, or a
// line without words as such.
func removedEdge(t, n string, pageNo bool) string {
	if pageNo {
		return "page numbers"
	}
	shown := t
	if strings.HasPrefix(n, "btrue") {
		shown = cmpOr(strings.TrimSpace(reTrailingNumber.ReplaceAllString(t, "")), t)
	}
	if strings.IndexFunc(shown, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
		return "repeated header or footer without words"
	}
	return "repeated header or footer: " + clip(shown, 80)
}

// collapseOverlays shows the text of consecutive pages that repeat it
// once: a page whose lines all recur on the next page (Beamer overlays,
// the steps of an animation) gives its text up to that page, which is
// marked with the range of pages it stands for.
func (d *Doc) collapseOverlays() {
	type span struct{ start, end int }
	at := map[int]span{}
	for i, l := range d.lines {
		s, ok := at[l.unit]
		if !ok {
			s.start = i
		}
		s.end = i + 1
		at[l.unit] = s
	}
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	within := func(a, b span) bool {
		have := map[string]int{}
		for _, l := range d.lines[b.start:b.end] {
			have[norm(l.text)]++
		}
		n := 0
		for _, l := range d.lines[a.start:a.end] {
			t := norm(l.text)
			if t == "" {
				continue
			}
			if have[t] == 0 {
				return false
			}
			have[t]--
			n += utf8.RuneCountInString(t)
		}
		return n >= 20
	}
	folded := map[int]bool{}
	for u := len(d.units) - 1; u >= 1; u-- {
		a, ok1 := at[u]
		b, ok2 := at[u+1]
		if !ok1 || !ok2 || !within(a, b) {
			continue
		}
		folded[u] = true
		holder := u + 1
		if h := d.units[u].overlay; h > 0 {
			holder = h
		}
		d.units[u-1].overlay = holder
		d.units[holder-1].overlayFrom = u
	}
	if len(folded) == 0 {
		return
	}
	d.lines = slices.DeleteFunc(d.lines, func(l line) bool { return folded[l.unit] })
	d.removed("text repeated on the next page (overlays, animation steps): shown once, on the last of those pages")
}

// trimBlank drops runs of blank lines (keeping one) of line documents and
// blank lines at the edges of units.
func (d *Doc) trimBlank() {
	out := d.lines[:0]
	for i, l := range d.lines {
		blank := strings.TrimSpace(l.text) == ""
		if blank {
			if len(out) == 0 || strings.TrimSpace(out[len(out)-1].text) == "" || out[len(out)-1].unit != l.unit && d.Unit != UnitLine {
				continue
			}
			if i+1 < len(d.lines) && d.Unit != UnitLine && d.lines[i+1].unit != l.unit {
				continue
			}
		}
		out = append(out, l)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1].text) == "" {
		out = out[:len(out)-1]
	}
	if d.Unit == UnitLine && !d.source {
		for i := range out {
			out[i].unit = i + 1
		}
	}
	d.lines = out
}

// cleanLine drops control characters and folds ligatures and the
// spacing accents of old TeX fonts into letters.
func cleanLine(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	s = ligatures.Replace(s)
	s = composeAccents(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte(' ')
		case unicode.IsControl(r), r == '\ufeff', r == '�', r >= '' && r <= '':
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimRight(b.String(), " \t\r")
}

var ligatures = strings.NewReplacer("ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl",
	"ﬅ", "st", "ﬆ", "st", "‐", "-", "‑", "-", "\u00ad", "")

// accents are the spacing accents an old TeX font prints next to a
// letter, with what they make of it.
var accents = map[rune]map[rune]rune{
	'¨': {'a': 'ä', 'o': 'ö', 'u': 'ü', 'A': 'Ä', 'O': 'Ö', 'U': 'Ü', 'e': 'ë', 'i': 'ï', 'ı': 'ï', 'y': 'ÿ', 'E': 'Ë', 'I': 'Ï'},
	'´': {'a': 'á', 'e': 'é', 'i': 'í', 'ı': 'í', 'o': 'ó', 'u': 'ú', 'E': 'É', 'A': 'Á', 'O': 'Ó', 'U': 'Ú'},
	'`': {'a': 'à', 'e': 'è', 'i': 'ì', 'ı': 'ì', 'o': 'ò', 'u': 'ù', 'E': 'È', 'A': 'À'},
	'ˆ': {'a': 'â', 'e': 'ê', 'i': 'î', 'ı': 'î', 'o': 'ô', 'u': 'û'},
}

// composeAccents joins a spacing accent with the letter after or before
// it ("¨a" and "a¨" are "ä").
func composeAccents(s string) string {
	if !strings.ContainsAny(s, "¨´`ˆ") {
		return s
	}
	rs := []rune(s)
	out := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		m, ok := accents[rs[i]]
		if !ok {
			out = append(out, rs[i])
			continue
		}
		if i+1 < len(rs) {
			if c, ok := m[rs[i+1]]; ok {
				out = append(out, c)
				i++
				continue
			}
		}
		if n := len(out); n > 0 {
			if c, ok := m[out[n-1]]; ok {
				out[n-1] = c
				continue
			}
		}
		out = append(out, rs[i])
	}
	return string(out)
}

// wrap cuts a line longer than maxLineRunes at spaces. The parts share
// the memory of s.
func wrap(s string) []string {
	if len(s) <= maxLineRunes {
		return []string{s}
	}
	var out []string
	// at holds the byte offsets of the first runes of s.
	var at [maxLineRunes + 1]int
	for {
		n := 0
		for i := range s {
			if n > maxLineRunes {
				break
			}
			at[n] = i
			n++
		}
		if n <= maxLineRunes {
			if s != "" {
				out = append(out, s)
			}
			return out
		}
		cut := maxLineRunes
		for i := maxLineRunes; i > maxLineRunes*3/4; i-- {
			if s[at[i]] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, s[:at[cut]])
		s = strings.TrimLeft(s[at[cut]:], " ")
	}
}

// collapseSpace is strings.Join(strings.Fields(s), " "): runs of white
// space as one space, none at the ends. Text that is so already is
// returned as it is, without a copy (a shared string named by many cells
// stays one string).
func collapseSpace(s string) string {
	prevSpace := true
	for _, r := range s {
		space := unicode.IsSpace(r)
		if space && (r != ' ' || prevSpace) {
			return strings.Join(strings.Fields(s), " ")
		}
		prevSpace = space
	}
	if s != "" && prevSpace {
		return strings.TrimRight(s, " ")
	}
	return s
}

// Kind detection

// Detect names the kind of a file from its name, MIME type and first
// bytes; "" for a type this package does not read, "image" for an image.
func Detect(name, mime string, data []byte) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	switch {
	case len(data) >= 5 && string(data[:5]) == "%PDF-":
		return KindPDF
	case ext == "pdf" || mime == "application/pdf":
		return KindPDF
	case bytes.HasPrefix(data, []byte(`{\rtf`)):
		return KindRTF
	}
	if k, ok := byExt[ext]; ok {
		return k
	}
	if _, ok := codeExt[ext]; ok {
		return KindCode
	}
	if k, ok := byMIME[mime]; ok {
		return k
	}
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "text/"):
		return KindText
	}
	return ""
}

var byExt = map[string]string{
	"docx": KindDocx, "docm": KindDocx, "pptx": KindPptx, "pptm": KindPptx, "ppsx": KindPptx, "xlsx": KindXlsx, "xlsm": KindXlsx,
	"odt": KindOdt, "odp": KindOdp, "ods": KindOds, "rtf": KindRTF, "html": KindHTML, "htm": KindHTML, "xhtml": KindHTML, "md": KindMarkdown,
	"markdown": KindMarkdown, "txt": KindText, "text": KindText, "log": KindText, "csv": KindCSV, "tsv": KindCSV,
	"tex": KindLaTeX, "sty": KindLaTeX, "cls": KindLaTeX, "bib": KindBibTeX, "ipynb": KindNotebook, "json": KindData,
	"yaml": KindData, "yml": KindData, "svg": KindSVG, "zip": KindArchive, "tar": KindArchive, "tgz": KindArchive,
	"gz": KindArchive, "xml": KindText,
	"png": "image", "jpg": "image", "jpeg": "image", "gif": "image", "webp": "image", "bmp": "image",
}

var byMIME = map[string]string{
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   KindDocx,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": KindPptx,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         KindXlsx,
	"application/vnd.oasis.opendocument.text":                                   KindOdt,
	"application/vnd.oasis.opendocument.presentation":                           KindOdp,
	"application/vnd.oasis.opendocument.spreadsheet":                            KindOds,
	"application/rtf": KindRTF, "text/rtf": KindRTF,
	"text/html": KindHTML, "application/xhtml+xml": KindHTML, "text/markdown": KindMarkdown, "text/csv": KindCSV,
	"text/plain": KindText, "application/json": KindData, "image/svg+xml": KindSVG, "application/zip": KindArchive,
	"application/x-tar": KindArchive, "application/gzip": KindArchive, "application/x-ipynb+json": KindNotebook, "application/xml": KindText, "text/xml": KindText,
}

// Extract reads a document. name and mime pick the reader (Detect); the
// context bounds the time. An image answers ErrImage, an unknown type
// ErrUnsupported.
func Extract(ctx context.Context, data []byte, name, mime string, lim Limits) (*Doc, error) {
	kind := Detect(name, mime, data)
	switch kind {
	case KindPDF:
		return readPDF(ctx, data, lim)
	case KindDocx, KindPptx, KindXlsx, KindOdt, KindOdp, KindOds:
		return readZip(ctx, kind, data, lim)
	case KindRTF:
		return readRTF(ctx, data, lim)
	case KindHTML:
		return readHTML(ctx, toUTF8(data), lim), nil
	case KindMarkdown:
		return readMarkdown(ctx, toUTF8(data), lim), nil
	case KindText, KindCSV:
		return readText(ctx, kind, toUTF8(data), lim), nil
	case KindCode:
		return readCode(ctx, strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")), toUTF8(data), lim), nil
	case KindLaTeX:
		return readLaTeX(ctx, toUTF8(data), lim), nil
	case KindBibTeX:
		return readBibTeX(ctx, toUTF8(data), lim), nil
	case KindNotebook:
		return readNotebook(ctx, data, lim)
	case KindData:
		return readData(ctx, strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")), data, lim), nil
	case KindSVG:
		return readSVG(ctx, data, lim)
	case KindArchive:
		return readArchive(ctx, data, name, lim)
	case "image":
		return nil, ErrImage
	}
	return nil, ErrUnsupported
}

// toUTF8 reads text as UTF-8 (a BOM dropped), UTF-16 with a BOM, or
// Latin-1 when it is not valid UTF-8.
func toUTF8(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xef && b[1] == 0xbb && b[2] == 0xbf:
		b = b[3:]
	case len(b) >= 2 && (b[0] == 0xfe && b[1] == 0xff || b[0] == 0xff && b[1] == 0xfe):
		return utf16Text(b[2:], b[0] == 0xfe)
	}
	if utf8.Valid(b) {
		return string(b)
	}
	rs := make([]rune, len(b))
	for i, c := range b {
		rs[i] = latin1(c)
	}
	return string(rs)
}

// latin1 is a byte of Windows-1252 text.
func latin1(c byte) rune {
	if c >= 0x80 && c < 0xa0 {
		if r := winAnsi[c]; r != 0 {
			return r
		}
	}
	return rune(c)
}

func utf16Text(b []byte, bigEndian bool) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if bigEndian {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
		}
	}
	return string(utf16Decode(u))
}

func itoa(n int) string { return strconv.Itoa(n) }

// Size estimates the bytes a Doc holds in memory: its text, the cells of
// its sheets and a little per line and cell (a cache bounds its total).
func (d *Doc) Size() int64 {
	n := int64(len(d.units)) * 64
	for _, l := range d.lines {
		n += int64(len(l.text)) + 40
	}
	for _, g := range d.sheets {
		for _, row := range g.cells {
			for _, c := range row {
				n += int64(len(c)) + slotCost
			}
		}
		for _, f := range g.formulas {
			n += int64(len(f)) + 48
		}
	}
	return n
}
