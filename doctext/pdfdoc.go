// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxBookmarks bounds the bookmarks read.
const maxBookmarks = 3000

// readPDF reads a PDF: the text of every page in content order (columns
// stay whole), the images per page and the bookmarks.
func readPDF(ctx context.Context, data []byte, lim Limits) (*Doc, error) {
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, ErrBroken
	}
	f := &pdfFile{objs: map[int64]any{}, lim: lim, ctx: ctx}
	_ = f.scanObjects(data)
	// A deadline is not damage: say which it was, as pageTree does.
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(f.objs) == 0 {
		return nil, ErrBroken
	}
	if f.trailer["Encrypt"] != nil {
		if err := f.setupCrypt(); err != nil {
			return nil, ErrEncrypted
		}
	}
	f.loadObjectStreams()
	pages, refs := f.pages()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(pages) == 0 {
		return nil, ErrBroken
	}
	b := newBuilder(ctx, KindPDF, UnitPage, lim)
	if lim.MaxUnits > 0 && len(pages) > lim.MaxUnits {
		pages = pages[:lim.MaxUnits]
		b.d.note(NoteCapped)
	}
	fonts := map[any]*pfont{}
	unknown, known := 0, 0
	for _, pg := range pages {
		if b.stop() {
			break
		}
		u := b.unit("")
		p := newPageText(f, fonts)
		p.run(f.contents(pg.d), pg.res, 0)
		p.newline()
		p.applyBars()
		p.applyLimits()
		st := &b.d.units[u-1]
		st.images, st.drawings, st.head = p.images, p.paths, largestLine(p.lines, p.heights)
		if w, h, ok := f.boxSize(pg.box); ok && w > h {
			b.d.landscape++
		}
		box, hasBox := f.box(pg.box)
		regions, emph := pageRegions(p.ys, box, hasBox), emphasized(p.lines, p.heights, p.bolds)
		tags := make([]lineTag, len(p.lines))
		for i := range tags {
			if i < len(regions) {
				tags[i].region = regions[i]
			}
			tags[i].emph = emph[i]
		}
		lines, tags := joinHyphensTagged(p.lines, tags)
		for i, t := range lines {
			from := len(b.d.lines)
			b.add(t, u, 0)
			for k := from; k < len(b.d.lines); k++ {
				b.d.lines[k].region, b.d.lines[k].emph = tags[i].region, tags[i].emph
			}
		}
		unknown += p.unkn
		known += p.known
	}
	// A deadline inside a page (its content filters or its operators)
	// leaves that page short without stopping the loop: the text is
	// then partial, and the reader must be told.
	if ctx.Err() != nil {
		b.d.note(NoteTimeout)
	}
	if unknown > 20 && unknown*10 > known {
		b.d.note(NoteFonts)
	}
	switch {
	case f.filterMissing:
		b.d.note(NoteFilter)
	case f.capped:
		b.d.note(NoteCapped)
	case f.broken:
		b.d.note(NoteBroken)
	}
	b.d.marks = f.bookmarks(refs)
	return b.finish(), nil
}

// page is a page dictionary with its (inherited) resources and media
// box.
type page struct {
	d   pdict
	res pdict
	box any
}

// box is a media box as x0, y0, x1, y1 (lower left, upper right).
func (f *pdfFile) box(v any) (b [4]float64, ok bool) {
	a := f.array(v)
	if len(a) != 4 {
		return b, false
	}
	n, ok := nums(resolveAll(f, a), 4)
	if !ok {
		return b, false
	}
	return [4]float64{min(n[0], n[2]), min(n[1], n[3]), max(n[0], n[2]), max(n[1], n[3])}, true
}

// boxSize is the width and height of a media box.
func (f *pdfFile) boxSize(v any) (w, h float64, ok bool) {
	b, ok := f.box(v)
	return b[2] - b[0], b[3] - b[1], ok
}

func resolveAll(f *pdfFile, a []any) []any {
	out := make([]any, len(a))
	for i, v := range a {
		out[i] = f.resolve(v)
	}
	return out
}

// largestLine is the line set in the largest font of a page, when that
// stands out (at least titleScale of the font most of the text has) and
// is short: a slide's title, wherever the content stream puts it.
func largestLine(lines []string, heights []float64) string {
	if len(lines) < 2 || len(heights) != len(lines) {
		return ""
	}
	// The body size: the height that carries the most characters.
	weight := map[float64]int{}
	best, at := 0.0, -1
	for i, l := range lines {
		h := math.Round(heights[i]*2) / 2
		weight[h] += utf8.RuneCountInString(l)
		if heights[i] > best && utf8.RuneCountInString(l) <= 100 {
			best, at = heights[i], i
		}
	}
	body, most := 0.0, -1
	for h, n := range weight {
		if n > most || n == most && h < body {
			body, most = h, n
		}
	}
	if at < 0 || body <= 0 || best < body*titleScale {
		return ""
	}
	return lines[at]
}

// titleScale: a title is set at least this much larger than the body.
const titleScale = 1.25

// emphasized tells for each line of a page whether it stands out from
// the page's body text: set at least emphScale larger, or all in a bold
// face while most of the page's text is not.
func emphasized(lines []string, heights []float64, bolds []bool) []bool {
	out := make([]bool, len(lines))
	if len(heights) != len(lines) || len(bolds) != len(lines) {
		return out
	}
	weight := map[float64]int{}
	boldChars, all := 0, 0
	for i, l := range lines {
		n := utf8.RuneCountInString(l)
		weight[math.Round(heights[i]*2)/2] += n
		all += n
		if bolds[i] {
			boldChars += n
		}
	}
	body, most := 0.0, -1
	for h, n := range weight {
		if n > most || n == most && h < body {
			body, most = h, n
		}
	}
	for i := range lines {
		out[i] = body > 0 && heights[i] >= body*emphScale || bolds[i] && boldChars*2 < all
	}
	return out
}

// emphScale: a line set at least this much larger than the body text
// stands out (a heading in a larger font).
const emphScale = 1.15

// lineTag is what a line of a PDF page carries besides its text.
type lineTag struct {
	region region
	emph   bool
}

// pages walks the page tree in order; refs maps page object numbers to
// page numbers (for bookmarks). Without a usable tree, every /Type /Page
// object in object order.
func (f *pdfFile) pages() ([]page, map[int64]int) {
	var out []page
	refs := map[int64]int{}
	seen := map[int64]bool{}
	var walk func(v any, res pdict, box any, depth int)
	walk = func(v any, res pdict, box any, depth int) {
		if depth > 64 || f.lim.MaxUnits > 0 && len(out) > f.lim.MaxUnits {
			return
		}
		if r, ok := v.(pref); ok {
			if seen[r.n] {
				return
			}
			seen[r.n] = true
		}
		d := f.dict(v)
		if d == nil {
			return
		}
		if r := f.dict(d["Resources"]); r != nil {
			res = r
		}
		if d["MediaBox"] != nil {
			box = d["MediaBox"]
		}
		kids := f.array(d["Kids"])
		if f.name(d["Type"]) == "Page" || kids == nil && d["Contents"] != nil {
			if r, ok := v.(pref); ok {
				refs[r.n] = len(out) + 1
			}
			out = append(out, page{d: d, res: res, box: box})
			return
		}
		for _, k := range kids {
			walk(k, res, box, depth+1)
		}
	}
	root := f.dict(f.trailer["Root"])
	if root == nil || root["Pages"] == nil {
		root = nil
		for _, v := range f.objs {
			if d, ok := v.(pdict); ok && f.name(d["Type"]) == "Catalog" {
				root = d
				break
			}
		}
	}
	if root != nil {
		walk(root["Pages"], nil, nil, 0)
	}
	if len(out) > 0 {
		return out, refs
	}
	nums := make([]int64, 0)
	for n, v := range f.objs {
		if d, ok := v.(pdict); ok && f.name(d["Type"]) == "Page" {
			nums = append(nums, n)
		}
	}
	slices.Sort(nums)
	for _, n := range nums {
		d := f.objs[n].(pdict)
		refs[n] = len(out) + 1
		out = append(out, page{d: d, res: f.dict(d["Resources"]), box: d["MediaBox"]})
	}
	return out, refs
}

// contents joins the content streams of a page.
func (f *pdfFile) contents(d pdict) []byte {
	v := f.resolve(d["Contents"])
	var parts []any
	switch c := v.(type) {
	case *pstream:
		parts = []any{c}
	case []any:
		parts = c
	}
	var out []byte
	for _, p := range parts {
		s, ok := f.resolve(p).(*pstream)
		if !ok {
			continue
		}
		data, err := f.decode(s)
		if err != nil {
			continue
		}
		out = append(out, data...)
		out = append(out, '\n')
	}
	return out
}

// bookmarks reads the outline tree (titles, levels, target pages).
func (f *pdfFile) bookmarks(refs map[int64]int) []mark {
	root := f.dict(f.trailer["Root"])
	if root == nil {
		return nil
	}
	outlines := f.dict(root["Outlines"])
	if outlines == nil {
		return nil
	}
	names := f.namedDests(root)
	var out []mark
	seen := map[int64]bool{}
	var walk func(v any, level int)
	walk = func(v any, level int) {
		for v != nil && len(out) < maxBookmarks && level <= 12 {
			r, isRef := v.(pref)
			if isRef {
				if seen[r.n] {
					return
				}
				seen[r.n] = true
			}
			d := f.dict(v)
			if d == nil {
				return
			}
			title := cleanLine(textString(f.str(d["Title"], r)))
			if pg := f.destPage(d, refs, names); pg > 0 && title != "" {
				out = append(out, mark{title: title, level: level, unit: pg})
			}
			if d["First"] != nil {
				walk(d["First"], level+1)
			}
			v = d["Next"]
		}
	}
	walk(outlines["First"], 1)
	return out
}

// destPage finds the page of a bookmark: /Dest or a GoTo action's /D,
// an explicit array or a named destination.
func (f *pdfFile) destPage(d pdict, refs map[int64]int, names map[string]any) int {
	dest := d["Dest"]
	if dest == nil {
		if a := f.dict(d["A"]); a != nil && f.name(a["S"]) == "GoTo" {
			dest = a["D"]
		}
	}
	for range 4 {
		switch x := f.resolve(dest).(type) {
		case []any:
			if len(x) == 0 {
				return 0
			}
			if r, ok := x[0].(pref); ok {
				return refs[r.n]
			}
			if n, ok := asInt(x[0]); ok && n >= 0 {
				return int(n) + 1
			}
			return 0
		case pdict:
			dest = x["D"]
		case pname:
			dest = names[string(x)]
		case pstring:
			dest = names[string(x)]
		default:
			return 0
		}
	}
	return 0
}

// namedDests collects the named destinations (the catalog's /Dests and
// the /Names /Dests name tree).
func (f *pdfFile) namedDests(root pdict) map[string]any {
	out := map[string]any{}
	for k, v := range f.dict(root["Dests"]) {
		out[string(k)] = v
	}
	seen := map[int64]bool{}
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if r, ok := v.(pref); ok {
			if seen[r.n] {
				return
			}
			seen[r.n] = true
		}
		d := f.dict(v)
		if d == nil || depth > 32 || len(out) > 50_000 {
			return
		}
		arr := f.array(d["Names"])
		for i := 0; i+1 < len(arr); i += 2 {
			if s, ok := f.resolve(arr[i]).(pstring); ok {
				out[string(s)] = arr[i+1]
			}
		}
		for _, k := range f.array(d["Kids"]) {
			walk(k, depth+1)
		}
	}
	if n := f.dict(root["Names"]); n != nil {
		walk(n["Dests"], 0)
	}
	return out
}

// reHyphenEnd is a line that ends in a word cut by a hyphen.
var reHyphenEnd = regexp.MustCompile(`\p{Ll}-$`)

// joinHyphens joins a word hyphenated at the end of a line with its
// rest on the next line when that starts in lower case ("Lösun-" and
// "gen finden" make "Lösungen" and "finden").
func joinHyphens(ls []string) []string {
	out, _ := joinHyphensTagged[lineTag](ls, nil)
	return out
}

// joinHyphensTagged is joinHyphens of lines with a tag each (nil: none):
// a joined line keeps the tag of its first part, the rest of a line its
// own.
func joinHyphensTagged[T any](ls []string, tags []T) ([]string, []T) {
	out := make([]string, 0, len(ls))
	var outTags []T
	tag := func(i int) T {
		if i < len(tags) {
			return tags[i]
		}
		var zero T
		return zero
	}
	for i := 0; i < len(ls); i++ {
		l, t := ls[i], tag(i)
		for i+1 < len(ls) && reHyphenEnd.MatchString(l) {
			next := ls[i+1]
			r, _ := utf8.DecodeRuneInString(next)
			if !unicode.IsLower(r) {
				break
			}
			word, rest, _ := strings.Cut(next, " ")
			l = l[:len(l)-1] + word
			if rest = strings.TrimSpace(rest); rest != "" {
				out, outTags = append(out, l), append(outTags, t)
				l, t = rest, tag(i+1)
			}
			i++
		}
		out, outTags = append(out, l), append(outTags, t)
	}
	return out, outTags
}

// pageRegions tells for each line (by its baseline) whether it lies in
// the top or bottom edgeShare of the page, or between (none when the
// page's size is not known).
func pageRegions(ys []float64, box [4]float64, ok bool) []region {
	if !ok || box[3] <= box[1] {
		return nil
	}
	h := box[3] - box[1]
	out := make([]region, len(ys))
	for i, y := range ys {
		switch {
		case y >= box[3]-h*edgeShare:
			out[i] = regionTop
		case y <= box[1]+h*edgeShare:
			out[i] = regionBottom
		default:
			out[i] = regionMiddle
		}
	}
	return out
}

// edgeShare is the part of a page's height at the top and at the bottom
// where headers and footers are.
const edgeShare = 0.1
