// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
)

// Errors of PDFPages. Their texts are fixed and never quote the document.
var (
	// ErrManyPages: more pages were asked for than one subset may hold.
	ErrManyPages = errors.New("more pages were asked for than are sent at once")
	// ErrPagesTooLarge: the chosen pages make a PDF past the size limit.
	ErrPagesTooLarge = errors.New("the chosen pages make a PDF larger than the most sent at once")
)

// PageRange is a range of pages, counted from 1; To 0 is the last page.
type PageRange struct{ From, To int }

// PageSet is a PDF made of some pages of another.
type PageSet struct {
	// Data is the new PDF.
	Data []byte
	// Pages are the pages of the original it holds, in order.
	Pages []int
	// Total is the number of pages of the original.
	Total int
}

// PDFPages writes a new PDF of the chosen pages of a PDF (at most
// maxPages, at most maxBytes): each page with its size, rotation,
// content and the resources the content names (fonts, images, forms,
// patterns), nothing else. The rest of the file stays behind: the
// document catalog with its outline, forms, names and open action,
// annotations (links, form fields), actions and JavaScript anywhere,
// embedded files, metadata. Streams are copied as they are, without
// unpacking (an encrypted file that opens without a password is
// decrypted); the file is read with the same limits as text extraction.
func PDFPages(ctx context.Context, data []byte, ranges []PageRange, maxPages, maxBytes int, lim Limits) (*PageSet, error) {
	t, err := pageTree(ctx, data, lim)
	if err != nil {
		return nil, err
	}
	f, direct, pages, refs := t.f, t.direct, t.pages, t.refs
	chosen, err := choosePages(ranges, len(pages), maxPages)
	if err != nil {
		return nil, err
	}
	nums := make(map[int]int64, len(refs))
	for n, p := range refs {
		nums[p] = n
	}
	w := &subsetWriter{f: f, direct: direct, ids: map[int64]int64{}, maxBytes: maxBytes}
	w.next = int64(3 + len(chosen))
	var kids []any
	for i, p := range chosen {
		pg := pages[p-1]
		ref := pref{n: nums[p]}
		w.objs = append(w.objs, subsetObj{n: int64(3 + i), v: w.page(pg, ref)})
		kids = append(kids, pref{n: int64(3 + i)})
	}
	if err := w.copyAll(); err != nil {
		return nil, err
	}
	out, err := w.write(kids)
	if err != nil {
		return nil, err
	}
	return &PageSet{Data: out, Pages: chosen, Total: len(pages)}, nil
}

// PDFPageCount is the number of pages of a PDF, from its page tree
// alone (no page's content is read), with the same limits as text
// extraction.
func PDFPageCount(ctx context.Context, data []byte, lim Limits) (int, error) {
	t, err := pageTree(ctx, data, lim)
	if err != nil {
		return 0, err
	}
	return len(t.pages), nil
}

// openTree is a PDF opened up to its pages: the file, its objects as
// they stand in the file (direct), the pages and their object numbers.
type openTree struct {
	f      *pdfFile
	direct map[int64]bool
	pages  []page
	refs   map[int64]int
}

// pageTree opens a PDF up to its pages.
func pageTree(ctx context.Context, data []byte, lim Limits) (*openTree, error) {
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, ErrBroken
	}
	f := &pdfFile{objs: map[int64]any{}, lim: lim, ctx: ctx}
	_ = f.scanObjects(data)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(f.objs) == 0 {
		return nil, ErrBroken
	}
	direct := make(map[int64]bool, len(f.objs))
	for n := range f.objs {
		direct[n] = true
	}
	if f.trailer["Encrypt"] != nil {
		if err := f.setupCrypt(); err != nil {
			return nil, ErrEncrypted
		}
	}
	f.loadObjectStreams()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	pages, refs := f.pages()
	if len(pages) == 0 {
		return nil, ErrBroken
	}
	return &openTree{f: f, direct: direct, pages: pages, refs: refs}, nil
}

// choosePages turns ranges into the pages asked for, in order and each
// once.
func choosePages(ranges []PageRange, total, maxPages int) ([]int, error) {
	var out []int
	for _, r := range ranges {
		to := r.To
		if to == 0 {
			to = total
		}
		if r.From < 1 || to < r.From {
			return nil, ErrRange
		}
		if to-r.From+1 > maxPages {
			return nil, ErrManyPages
		}
		if to > total {
			return nil, ErrRange
		}
		for p := r.From; p <= to; p++ {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) == 0 {
		return nil, ErrRange
	}
	if len(out) > maxPages {
		return nil, ErrManyPages
	}
	return out, nil
}

// subsetObj is an object of the new file under its new number.
type subsetObj struct {
	n int64
	v any
}

// subsetWriter copies objects into the new file, numbering them anew.
type subsetWriter struct {
	f *pdfFile
	// direct: the objects defined in the file itself (not in an object
	// stream), whose strings an encrypted file encrypts.
	direct map[int64]bool
	// ids maps an old object number to its new one; queue holds the
	// old references still to copy.
	ids   map[int64]int64
	queue []pref
	next  int64
	objs  []subsetObj
	// size counts the stream bytes copied so far.
	size     int
	maxBytes int
}

// Page entries kept; Resources, MediaBox, CropBox and Rotate are
// inherited from the page tree when the page lacks them.
var (
	pageKeys    = []pname{"MediaBox", "CropBox", "BleedBox", "TrimBox", "ArtBox", "Rotate", "UserUnit", "Group", "Contents"}
	inheritKeys = []pname{"Resources", "MediaBox", "CropBox", "Rotate"}
)

// page is the new page dictionary of a page.
func (w *subsetWriter) page(pg page, ref pref) pdict {
	out := pdict{"Type": pname("Page"), "Parent": pref{n: 2}}
	for _, k := range pageKeys {
		if c := w.conv(pg.d[k], ref, 0); c != nil {
			out[k] = c
		}
	}
	// The inherited entries: from the page itself, else up its parents.
	node, owner := pg.d, ref
	seen := map[int64]bool{}
	for depth := 0; node != nil && depth <= maxDepth; depth++ {
		for _, k := range inheritKeys {
			if _, have := out[k]; have {
				continue
			}
			var c any
			if k == "Resources" {
				c = w.resources(node[k], owner, pg.d)
			} else {
				c = w.conv(node[k], owner, 0)
			}
			if c != nil {
				out[k] = c
			}
		}
		p, ok := node["Parent"].(pref)
		if !ok || seen[p.n] {
			break
		}
		seen[p.n] = true
		node, owner = w.f.dict(p), p
	}
	if out["Resources"] == nil && pg.res != nil {
		out["Resources"] = w.resources(pg.res, pref{}, pg.d)
	}
	if out["MediaBox"] == nil {
		out["MediaBox"] = []any{int64(0), int64(0), int64(612), int64(792)}
	}
	return out
}

// resourceKinds are the resource categories whose entries a page names
// in its content.
var resourceKinds = []pname{"Font", "XObject", "ExtGState", "ColorSpace", "Pattern", "Shading", "Properties"}

// resources copies a page's resources, keeping in each category only the
// names its content mentions (a file may give every page the resources
// of all), when the content could be read.
func (w *subsetWriter) resources(v any, owner pref, pg pdict) any {
	res := w.f.dict(v)
	if res == nil {
		return nil
	}
	if r, ok := v.(pref); ok {
		owner = r
	}
	used, ok := w.contentNames(pg)
	if !ok {
		return w.conv(res, owner, 0)
	}
	out := pdict{}
	for k, rv := range res {
		if !slices.Contains(resourceKinds, k) {
			if c := w.conv(rv, owner, 0); c != nil {
				out[k] = c
			}
			continue
		}
		cat := w.f.dict(rv)
		catOwner := owner
		if r, isRef := rv.(pref); isRef {
			catOwner = r
		}
		kept := pdict{}
		for name, x := range cat {
			if used[name] {
				if c := w.conv(x, catOwner, 0); c != nil {
					kept[name] = c
				}
			}
		}
		out[k] = kept
	}
	return out
}

// contentNames are the words after a slash in a page's content streams;
// ok is false when a stream could not be read.
func (w *subsetWriter) contentNames(pg pdict) (map[pname]bool, bool) {
	var parts []any
	switch c := w.f.resolve(pg["Contents"]).(type) {
	case *pstream:
		parts = []any{c}
	case []any:
		parts = c
	}
	names := map[pname]bool{}
	for _, p := range parts {
		s, isStream := w.f.resolve(p).(*pstream)
		if !isStream {
			continue
		}
		data, err := w.f.decode(s)
		if err != nil {
			return nil, false
		}
		for i := 0; i < len(data); i++ {
			if data[i] != '/' {
				continue
			}
			j := i + 1
			for j < len(data) && !isSpace(data[j]) && !isDelim(data[j]) {
				j++
			}
			names[pname(unescapeName(data[i+1:j]))] = true
			i = j - 1
		}
	}
	return names, true
}

// Keys dropped from every dictionary copied: actions, JavaScript,
// annotations, forms, files, links back into the page tree and the
// document, metadata.
var droppedKeys = map[pname]bool{
	"AA": true, "OpenAction": true, "JS": true, "JavaScript": true, "A": true, "Annots": true, "AcroForm": true,
	"Names": true, "Outlines": true, "EmbeddedFiles": true, "EF": true, "Parent": true, "Dest": true, "URI": true,
	"Next": true, "P": true, "Metadata": true, "PieceInfo": true, "Thumb": true, "StructParent": true, "StructParents": true,
}

// Dictionary types never copied, and the action types (/S) that mark a
// dictionary without /Type as an action.
var (
	droppedTypes = map[pname]bool{
		"Action": true, "Annot": true, "Filespec": true, "EmbeddedFile": true, "EmbeddedFiles": true, "Page": true,
		"Pages": true, "Catalog": true, "Outlines": true, "XRef": true, "ObjStm": true, "Sig": true, "Encrypt": true,
	}
	actionTypes = map[pname]bool{
		"GoTo": true, "GoToR": true, "GoToE": true, "Launch": true, "Thread": true, "URI": true, "Sound": true, "Movie": true,
		"Hide": true, "Named": true, "SubmitForm": true, "ResetForm": true, "ImportData": true, "JavaScript": true,
		"SetOCGState": true, "Rendition": true, "Trans": true, "GoTo3DView": true, "RichMediaExecute": true,
	}
)

// unsafeDict tells whether a dictionary is one never copied.
func (w *subsetWriter) unsafeDict(d pdict) bool {
	if t, ok := d["Type"].(pname); ok && droppedTypes[t] {
		return true
	}
	s, _ := d["S"].(pname)
	return actionTypes[s]
}

// conv is a value for the new file: references renumbered (and queued
// for copying), strings decrypted, unsafe dictionaries and stray
// keywords null.
func (w *subsetWriter) conv(v any, owner pref, depth int) any {
	if depth > maxDepth {
		return nil
	}
	switch x := v.(type) {
	case pref:
		return w.ref(x)
	case pdict:
		if w.unsafeDict(x) {
			return nil
		}
		out := make(pdict, len(x))
		for k, e := range x {
			if droppedKeys[k] {
				continue
			}
			// A null entry is the same as none.
			if c := w.conv(e, owner, depth+1); c != nil {
				out[k] = c
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = w.conv(e, owner, depth+1)
		}
		return out
	case pstring:
		if w.f.crypt != nil && owner.n > 0 && w.direct[owner.n] {
			return pstring(w.f.crypt.decryptAs(owner, x, false))
		}
		return x
	case nil, bool, int64, float64, pname:
		return x
	}
	return nil
}

// ref is the new reference of an object, queued for copying on first
// sight; a missing or unsafe object is null.
func (w *subsetWriter) ref(r pref) any {
	if n, ok := w.ids[r.n]; ok {
		if n == 0 {
			return nil
		}
		return pref{n: n}
	}
	v, ok := w.f.objs[r.n]
	if !ok || !w.copyable(v) {
		w.ids[r.n] = 0
		return nil
	}
	w.ids[r.n] = w.next
	w.next++
	w.queue = append(w.queue, r)
	return pref{n: w.ids[r.n]}
}

// copyable tells whether an object may go into the new file.
func (w *subsetWriter) copyable(v any) bool {
	switch x := v.(type) {
	case pdict:
		return !w.unsafeDict(x)
	case *pstream:
		if w.unsafeDict(x.dict) {
			return false
		}
		filters := []any{w.f.resolve(x.dict["Filter"])}
		if a, ok := filters[0].([]any); ok {
			filters = a
		}
		for _, fl := range filters {
			if w.f.name(fl) == "Crypt" {
				return false
			}
		}
	}
	return true
}

// copyAll copies the queued objects and what they reference.
func (w *subsetWriter) copyAll() error {
	// The queue grows while it is copied (each object once).
	for done := 0; len(w.queue) > 0; done++ {
		if done%scanCheck == 0 && w.f.ctx.Err() != nil {
			return w.f.ctx.Err()
		}
		r := w.queue[0]
		w.queue = w.queue[1:]
		n := w.ids[r.n]
		switch x := w.f.objs[r.n].(type) {
		case *pstream:
			raw := x.raw
			if w.f.crypt != nil && w.direct[r.n] {
				raw = w.f.crypt.decrypt(x.ref, raw)
			}
			w.size += len(raw)
			if w.size > w.maxBytes {
				return ErrPagesTooLarge
			}
			d, _ := w.conv(x.dict, x.ref, 0).(pdict)
			if d == nil {
				d = pdict{}
			}
			// Length is set anew; F, FFilter and FDecodeParms would take
			// the data from another file.
			for _, k := range []pname{"Length", "F", "FFilter", "FDecodeParms", "DL"} {
				delete(d, k)
			}
			w.objs = append(w.objs, subsetObj{n: n, v: &pstream{dict: d, raw: raw}})
		default:
			w.objs = append(w.objs, subsetObj{n: n, v: w.conv(x, r, 0)})
		}
	}
	return nil
}

// write serializes the new file: catalog (1), page tree (2), pages, the
// copied objects, a cross-reference table and the trailer.
func (w *subsetWriter) write(kids []any) ([]byte, error) {
	w.objs = append(w.objs,
		subsetObj{n: 1, v: pdict{"Type": pname("Catalog"), "Pages": pref{n: 2}}},
		subsetObj{n: 2, v: pdict{"Type": pname("Pages"), "Kids": kids, "Count": int64(len(kids))}})
	slices.SortFunc(w.objs, func(a, b subsetObj) int { return int(a.n - b.n) })
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offs := make([]int, len(w.objs)+1)
	for _, o := range w.objs {
		if o.n >= int64(len(offs)) {
			continue
		}
		offs[o.n] = b.Len()
		b.WriteString(strconv.FormatInt(o.n, 10))
		b.WriteString(" 0 obj\n")
		if s, ok := o.v.(*pstream); ok {
			s.dict["Length"] = int64(len(s.raw))
			writeObj(&b, s.dict, 0)
			b.WriteString("\nstream\n")
			b.Write(s.raw)
			b.WriteString("\nendstream")
		} else {
			writeObj(&b, o.v, 0)
		}
		b.WriteString("\nendobj\n")
		if b.Len() > w.maxBytes {
			return nil, ErrPagesTooLarge
		}
	}
	xref := b.Len()
	b.WriteString("xref\n0 ")
	b.WriteString(strconv.Itoa(len(offs)))
	b.WriteString("\n0000000000 65535 f \n")
	for _, off := range offs[1:] {
		b.WriteString(pad10(off))
		b.WriteString(" 00000 n \n")
	}
	b.WriteString("trailer\n<< /Size ")
	b.WriteString(strconv.Itoa(len(offs)))
	b.WriteString(" /Root 1 0 R >>\nstartxref\n")
	b.WriteString(strconv.Itoa(xref))
	b.WriteString("\n%%EOF\n")
	if b.Len() > w.maxBytes {
		return nil, ErrPagesTooLarge
	}
	return b.Bytes(), nil
}

// pad10 writes n in ten digits, as a cross-reference entry wants.
func pad10(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 10 {
		s = "0" + s
	}
	return s
}

// writeObj serializes a value (dictionary keys sorted, strings in hex).
func writeObj(b *bytes.Buffer, v any, depth int) {
	if depth > maxDepth+2 {
		b.WriteString("null")
		return
	}
	switch x := v.(type) {
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			x = 0
		}
		b.WriteString(strconv.FormatFloat(x, 'f', -1, 64))
	case pname:
		writeName(b, x)
	case pstring:
		b.WriteByte('<')
		const digits = "0123456789abcdef"
		for _, c := range x {
			b.WriteByte(digits[c>>4])
			b.WriteByte(digits[c&15])
		}
		b.WriteByte('>')
	case pref:
		b.WriteString(strconv.FormatInt(x.n, 10))
		b.WriteString(" 0 R")
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(' ')
			}
			writeObj(b, e, depth+1)
		}
		b.WriteByte(']')
	case pdict:
		keys := make([]pname, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		b.WriteString("<<")
		for _, k := range keys {
			writeName(b, k)
			b.WriteByte(' ')
			writeObj(b, x[k], depth+1)
		}
		b.WriteString(">>")
	default:
		b.WriteString("null")
	}
}

// writeName writes a name, escaping what is not a regular character.
func writeName(b *bytes.Buffer, n pname) {
	b.WriteByte('/')
	const digits = "0123456789ABCDEF"
	for i := range len(n) {
		c := n[i]
		if c < 0x21 || c > 0x7e || c == '#' || isDelim(c) {
			b.WriteByte('#')
			b.WriteByte(digits[c>>4])
			b.WriteByte(digits[c&15])
			continue
		}
		b.WriteByte(c)
	}
}
