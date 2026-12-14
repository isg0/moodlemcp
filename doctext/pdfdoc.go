// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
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
	if err := f.scanObjects(data); err != nil && len(f.objs) == 0 {
		return nil, ErrBroken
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
		b.d.units[u-1].images = p.images
		for _, t := range joinHyphens(p.lines) {
			b.add(t, u, 0)
		}
		unknown += p.unkn
		known += p.known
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

// page is a page dictionary with its (inherited) resources.
type page struct {
	d   pdict
	res pdict
}

// pages walks the page tree in order; refs maps page object numbers to
// page numbers (for bookmarks). Without a usable tree, every /Type /Page
// object in object order.
func (f *pdfFile) pages() ([]page, map[int64]int) {
	var out []page
	refs := map[int64]int{}
	seen := map[int64]bool{}
	var walk func(v any, res pdict, depth int)
	walk = func(v any, res pdict, depth int) {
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
		kids := f.array(d["Kids"])
		if f.name(d["Type"]) == "Page" || kids == nil && d["Contents"] != nil {
			if r, ok := v.(pref); ok {
				refs[r.n] = len(out) + 1
			}
			out = append(out, page{d: d, res: res})
			return
		}
		for _, k := range kids {
			walk(k, res, depth+1)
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
		walk(root["Pages"], nil, 0)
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
		out = append(out, page{d: d, res: f.dict(d["Resources"])})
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
	out := make([]string, 0, len(ls))
	for i := 0; i < len(ls); i++ {
		l := ls[i]
		for i+1 < len(ls) && reHyphenEnd.MatchString(l) {
			next := ls[i+1]
			r, _ := utf8.DecodeRuneInString(next)
			if !unicode.IsLower(r) {
				break
			}
			word, rest, _ := strings.Cut(next, " ")
			l = l[:len(l)-1] + word
			if rest = strings.TrimSpace(rest); rest != "" {
				out = append(out, l)
				l = rest
			}
			i++
		}
		out = append(out, l)
	}
	return out
}
