// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"compress/flate"
	"compress/lzw"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"math"
	"slices"
	"unicode/utf16"
)

// pdfFile is a parsed PDF: its objects found by a scan of the file (not
// the cross-reference table, which is often wrong), the trailer and the
// unpacking budget.
type pdfFile struct {
	objs    map[int64]any
	trailer pdict
	lim     Limits
	ctx     context.Context
	// used counts the bytes unpacked so far.
	used int64
	// filterMissing, capped, broken: what went wrong while unpacking.
	filterMissing, capped, broken bool
	crypt                         *pdfCrypt
}

// errCapped: a limit stopped the reader.
var errCapped = errors.New("capped")

// scanObjects finds every "N G obj ... endobj" of the file in order (a
// later definition replaces an earlier one, as incremental updates do)
// and the last trailer dictionary (a trailer or a cross-reference
// stream's). The scan is linear: an object is read only up to the next
// "endobj", a failed one is skipped past it, a trailer that fails is
// skipped as far as it was read, and the context is checked as it goes.
func (f *pdfFile) scanObjects(data []byte) error {
	l := &lexer{b: data}
	for pos, n := 0, 0; ; n++ {
		if n%scanCheck == 0 && f.ctx.Err() != nil {
			return f.ctx.Err()
		}
		t := bytes.Index(data[pos:], []byte("trailer"))
		if t < 0 {
			break
		}
		l.pos = pos + t + len("trailer")
		if d, ok := l.object(0); ok {
			if dd, isDict := d.(pdict); isDict {
				f.mergeTrailer(dd)
			}
		}
		pos = max(pos+t+1, l.pos)
	}
	ends := endFinder{data: data}
	pos := 0
	for n := 0; ; n++ {
		if n%scanCheck == 0 && f.ctx.Err() != nil {
			return f.ctx.Err()
		}
		i := bytes.Index(data[pos:], []byte("obj"))
		if i < 0 {
			return nil
		}
		at := pos + i
		pos = at + 3
		num, gen, ok := objHeader(data, at)
		if !ok || at+3 < len(data) && !isSpace(data[at+3]) && !isDelim(data[at+3]) {
			continue
		}
		if f.lim.MaxObjects > 0 && len(f.objs) >= f.lim.MaxObjects {
			f.capped = true
			return nil
		}
		end := ends.after(at + 3)
		l := &lexer{b: data, pos: at + 3}
		if end >= 0 {
			l.b = data[:end]
		}
		v, ok := l.object(0)
		if !ok {
			f.broken = true
			if end < 0 {
				// No endobj follows: nothing after can be told apart.
				return nil
			}
			pos = end + len("endobj")
			continue
		}
		if d, isDict := v.(pdict); isDict {
			save := l.pos
			l.skip()
			if bytes.HasPrefix(data[l.pos:], []byte("stream")) {
				raw, end := streamData(data, l.pos+len("stream"), d)
				s := &pstream{dict: d, raw: raw, ref: pref{n: num, g: gen}}
				v = s
				l.pos = end
				if t, _ := d["Type"].(pname); t == "XRef" {
					f.mergeTrailer(d)
				}
			} else {
				l.pos = save
			}
		}
		f.objs[num] = v
		pos = max(pos, l.pos)
	}
}

// scanCheck is how many steps of a scan run between checks of the
// context.
const scanCheck = 1024

// endFinder finds the next "endobj" of a file, searching each part of the
// file once.
type endFinder struct {
	data []byte
	// at is the last one found (-1: none yet), none that there is no
	// more.
	at   int
	none bool
	init bool
}

// after is the position of the first "endobj" at or after from, or -1.
func (e *endFinder) after(from int) int {
	if e.none {
		return -1
	}
	if e.init && e.at >= from {
		return e.at
	}
	i := bytes.Index(e.data[from:], []byte("endobj"))
	if i < 0 {
		e.none = true
		return -1
	}
	e.at, e.init = from+i, true
	return e.at
}

// mergeTrailer keeps the keys of the newest trailer, filling in the
// others from older ones.
func (f *pdfFile) mergeTrailer(d pdict) {
	if f.trailer == nil {
		f.trailer = pdict{}
	}
	for k, v := range d {
		f.trailer[k] = v
	}
}

// objHeader reads "N G " before the "obj" at at.
func objHeader(data []byte, at int) (num, gen int64, ok bool) {
	p := at - 1
	digits := func() (int64, bool) {
		for p >= 0 && isSpace(data[p]) {
			p--
		}
		end := p + 1
		for p >= 0 && data[p] >= '0' && data[p] <= '9' {
			p--
		}
		if end-(p+1) == 0 || end-(p+1) > 10 {
			return 0, false
		}
		n, kind := number(data[p+1 : end])
		return int64(n), kind == 1
	}
	if p < 0 || !isSpace(data[p]) {
		return 0, 0, false
	}
	gen, ok = digits()
	if !ok || p < 0 || !isSpace(data[p]) {
		return 0, 0, false
	}
	num, ok = digits()
	if !ok || p >= 0 && !isSpace(data[p]) && !isDelim(data[p]) {
		return 0, 0, false
	}
	return num, gen, true
}

// streamData reads the bytes of a stream that starts after the keyword
// "stream" at pos: /Length when it is direct and ends at "endstream",
// else up to the next "endstream". end is past "endstream".
func streamData(data []byte, pos int, d pdict) (raw []byte, end int) {
	if pos < len(data) && data[pos] == '\r' {
		pos++
	}
	if pos < len(data) && data[pos] == '\n' {
		pos++
	}
	if n, ok := d["Length"].(int64); ok && n >= 0 && int64(pos)+n <= int64(len(data)) {
		e := pos + int(n)
		k := e
		for k < len(data) && isSpace(data[k]) {
			k++
		}
		if bytes.HasPrefix(data[k:], []byte("endstream")) {
			return data[pos:e], k + len("endstream")
		}
	}
	i := bytes.Index(data[pos:], []byte("endstream"))
	if i < 0 {
		return data[pos:], len(data)
	}
	raw = bytes.TrimRight(data[pos:pos+i], "\r\n")
	return raw, pos + i + len("endstream")
}

// loadObjectStreams adds the objects packed in object streams (PDF 1.5),
// unless the file defines them directly.
func (f *pdfFile) loadObjectStreams() {
	direct := make(map[int64]bool, len(f.objs))
	var streams []*pstream
	for n, v := range f.objs {
		direct[n] = true
		if s, ok := v.(*pstream); ok {
			if t, _ := s.dict["Type"].(pname); t == "ObjStm" {
				streams = append(streams, s)
			}
		}
	}
	for _, s := range streams {
		if f.ctx.Err() != nil {
			return
		}
		data, err := f.decode(s)
		if err != nil {
			continue
		}
		count, _ := asInt(s.dict["N"])
		first, _ := asInt(s.dict["First"])
		if first < 0 || first > int64(len(data)) || count < 0 || count > int64(len(data)) {
			f.broken = true
			continue
		}
		type entry struct{ num, off int64 }
		var entries []entry
		l := &lexer{b: data[:first]}
		for range count {
			nv, ok1 := l.object(0)
			ov, ok2 := l.object(0)
			num, isN := nv.(int64)
			off, isO := ov.(int64)
			if !ok1 || !ok2 || !isN || !isO {
				break
			}
			if direct[num] || off < 0 || first+off >= int64(len(data)) {
				continue
			}
			entries = append(entries, entry{num, first + off})
		}
		// Each object is read only up to where the next one starts, and
		// an offset named twice is read once: hostile offsets cannot make
		// the reading quadratic.
		offs := make([]int64, 0, len(entries))
		for _, e := range entries {
			offs = append(offs, e.off)
		}
		slices.Sort(offs)
		offs = slices.Compact(offs)
		read := map[int64]any{}
		for i, e := range entries {
			if i%scanCheck == 0 && f.ctx.Err() != nil {
				return
			}
			if f.lim.MaxObjects > 0 && len(f.objs) >= f.lim.MaxObjects {
				f.capped = true
				return
			}
			v, seen := read[e.off]
			if !seen {
				end := int64(len(data))
				if k, _ := slices.BinarySearch(offs, e.off); k+1 < len(offs) {
					end = offs[k+1]
				}
				ol := &lexer{b: data[:end], pos: int(e.off)}
				if obj, ok := ol.object(0); ok {
					v = obj
				}
				read[e.off] = v
			}
			if v != nil {
				f.objs[e.num] = v
			}
		}
	}
}

// resolve follows references (a few hops at most).
func (f *pdfFile) resolve(v any) any {
	for range 8 {
		r, ok := v.(pref)
		if !ok {
			return v
		}
		v = f.objs[r.n]
	}
	return nil
}

func (f *pdfFile) dict(v any) pdict {
	switch d := f.resolve(v).(type) {
	case pdict:
		return d
	case *pstream:
		return d.dict
	}
	return nil
}

func (f *pdfFile) array(v any) []any {
	a, _ := f.resolve(v).([]any)
	return a
}

func (f *pdfFile) name(v any) pname {
	n, _ := f.resolve(v).(pname)
	return n
}

// str is a string object, decrypted when the file is encrypted.
func (f *pdfFile) str(v any, owner pref) []byte {
	s, ok := f.resolve(v).(pstring)
	if !ok {
		return nil
	}
	if f.crypt != nil && owner.n > 0 {
		return f.crypt.decryptAs(owner, s, false)
	}
	return s
}

// decode unpacks a stream through its filters, within the limits.
func (f *pdfFile) decode(s *pstream) ([]byte, error) {
	data := s.raw
	if f.crypt != nil {
		if t, _ := s.dict["Type"].(pname); t != "XRef" {
			data = f.crypt.decrypt(s.ref, data)
		}
	}
	filters := []any{f.resolve(s.dict["Filter"])}
	if a, ok := filters[0].([]any); ok {
		filters = a
	}
	parms := []any{f.resolve(s.dict["DecodeParms"])}
	if a, ok := parms[0].([]any); ok {
		parms = a
	}
	if len(filters) > maxFilters {
		f.capped = true
		return nil, errCapped
	}
	for i, fl := range filters {
		if f.ctx.Err() != nil {
			return nil, f.ctx.Err()
		}
		var p pdict
		if i < len(parms) {
			p = f.dict(parms[i])
		}
		var err error
		data, err = f.filter(f.name(fl), p, data)
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

// maxFilters caps the filters of one stream; real files chain two or
// three.
const maxFilters = 8

// errFilter: a filter this reader does not support.
var errFilter = errors.New("unsupported filter")

func (f *pdfFile) filter(name pname, p pdict, data []byte) ([]byte, error) {
	var r io.Reader
	switch name {
	case "":
		return data, nil
	case "FlateDecode", "Fl":
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			r = flate.NewReader(bytes.NewReader(data))
		} else {
			r = zr
		}
	case "LZWDecode", "LZW":
		if e, ok := asInt(p["EarlyChange"]); ok && e == 0 {
			f.filterMissing = true
			return nil, errFilter
		}
		r = lzw.NewReader(bytes.NewReader(data), lzw.MSB, 8)
	case "ASCIIHexDecode", "AHx":
		return f.count(asciiHex(data, f.room()))
	case "ASCII85Decode", "A85":
		return f.count(ascii85(data, f.room()))
	case "RunLengthDecode", "RL":
		return f.count(runLength(data, f.room()))
	default:
		f.filterMissing = true
		return nil, errFilter
	}
	out, err := f.unpack(r)
	if err != nil {
		return nil, err
	}
	if pred, _ := asInt(p["Predictor"]); pred >= 10 {
		cols, _ := asInt(p["Columns"])
		colors, _ := asInt(p["Colors"])
		bpc, _ := asInt(p["BitsPerComponent"])
		return f.count(pngUnpredict(out, int(max(cols, 1)), int(max(colors, 1)), int(max(bpc, 8))), true)
	} else if pred == 2 {
		f.filterMissing = true
		return nil, errFilter
	}
	return out, nil
}

// room is how many bytes the next filter may put out: what is left of
// MaxUncompressed, at most MaxStream (a limit of 0 is none).
func (f *pdfFile) room() int64 {
	limit := f.lim.MaxStream
	if limit <= 0 {
		limit = math.MaxInt64
	}
	if f.lim.MaxUncompressed > 0 {
		limit = min(limit, f.lim.MaxUncompressed-f.used)
	}
	return max(limit, 0)
}

// count charges the output of a filter written within room to the total;
// output that did not fit caps the stream.
func (f *pdfFile) count(out []byte, fit bool) ([]byte, error) {
	f.used += int64(len(out))
	if !fit {
		f.capped = true
		return nil, errCapped
	}
	return out, nil
}

// unpack reads a decompressor within the stream and total limits; a cut
// short stream (a common fault) keeps what came out.
func (f *pdfFile) unpack(r io.Reader) ([]byte, error) {
	limit := f.room()
	if limit <= 0 {
		f.capped = true
		return nil, errCapped
	}
	var buf bytes.Buffer
	_, err := io.Copy(&buf, io.LimitReader(r, limit+1))
	f.used += int64(buf.Len())
	if int64(buf.Len()) > limit {
		f.capped = true
		return nil, errCapped
	}
	if err != nil && buf.Len() == 0 {
		f.broken = true
		return nil, err
	}
	return buf.Bytes(), nil
}

// The filters below write at most limit bytes (a negative limit is
// none); fit is false when the output would be longer.

// bounded is the output of a filter within its limit.
type bounded struct {
	out   []byte
	limit int64
}

// room tells whether n more bytes fit, and makes room for them: the
// buffer doubles (never past the limit), so a long output is copied
// about once.
func (o *bounded) room(n int) bool {
	need := int64(len(o.out)) + int64(n)
	if o.limit >= 0 && need > o.limit {
		return false
	}
	if need > int64(cap(o.out)) {
		size := max(need, 2*int64(cap(o.out)), 512)
		if o.limit >= 0 {
			size = min(size, o.limit)
		}
		grown := make([]byte, len(o.out), size)
		copy(grown, o.out)
		o.out = grown
	}
	return true
}

func asciiHex(data []byte, limit int64) (out []byte, fit bool) {
	o := bounded{limit: limit}
	hi, have := byte(0), false
	for _, c := range data {
		if c == '>' {
			break
		}
		v, ok := hexVal(c)
		if !ok {
			continue
		}
		if have {
			if !o.room(1) {
				return o.out, false
			}
			o.out = append(o.out, hi<<4|v)
		} else {
			hi = v
		}
		have = !have
	}
	if have {
		if !o.room(1) {
			return o.out, false
		}
		o.out = append(o.out, hi<<4)
	}
	return o.out, true
}

func ascii85(data []byte, limit int64) (out []byte, fit bool) {
	o := bounded{limit: limit}
	var group [5]byte
	n := 0
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte("<~"))
	for _, c := range data {
		switch {
		case c == '~':
			goto end
		case c == 'z' && n == 0:
			if !o.room(4) {
				return o.out, false
			}
			o.out = append(o.out, 0, 0, 0, 0)
			continue
		case c < '!' || c > 'u':
			continue
		}
		group[n] = c - '!'
		n++
		if n == 5 {
			if !o.room(4) {
				return o.out, false
			}
			o.out = append(o.out, a85group(group, 4)...)
			n = 0
		}
	}
end:
	if n > 1 {
		for i := n; i < 5; i++ {
			group[i] = 84
		}
		if !o.room(n - 1) {
			return o.out, false
		}
		o.out = append(o.out, a85group(group, n-1)...)
	}
	return o.out, true
}

func a85group(g [5]byte, keep int) []byte {
	var v uint32
	for _, c := range g {
		v = v*85 + uint32(c)
	}
	b := []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
	return b[:keep]
}

func runLength(data []byte, limit int64) (out []byte, fit bool) {
	o := bounded{limit: limit}
	for i := 0; i < len(data); {
		n := int(data[i])
		i++
		switch {
		case n == 128:
			return o.out, true
		case n < 128:
			end := min(i+n+1, len(data))
			if !o.room(end - i) {
				return o.out, false
			}
			o.out = append(o.out, data[i:end]...)
			i = end
		default:
			if i < len(data) {
				if !o.room(257 - n) {
					return o.out, false
				}
				for range 257 - n {
					o.out = append(o.out, data[i])
				}
				i++
			}
		}
	}
	return o.out, true
}

// pngUnpredict undoes PNG row predictors.
func pngUnpredict(data []byte, cols, colors, bpc int) []byte {
	bpp := max(colors*bpc/8, 1)
	row := (cols*colors*bpc + 7) / 8
	if row <= 0 || row > 1<<20 {
		return data
	}
	var out []byte
	prev := make([]byte, row)
	for i := 0; i+row < len(data)+1 && i < len(data); i += row + 1 {
		ft := data[i]
		end := min(i+1+row, len(data))
		cur := make([]byte, row)
		copy(cur, data[i+1:end])
		for x := range row {
			var a, b, c byte
			if x >= bpp {
				a = cur[x-bpp]
				c = prev[x-bpp]
			}
			b = prev[x]
			switch ft {
			case 1:
				cur[x] += a
			case 2:
				cur[x] += b
			case 3:
				cur[x] += byte((int(a) + int(b)) / 2) //nolint:gosec // G115: PNG predictor arithmetic is modulo 256.
			case 4:
				cur[x] += paeth(a, b, c)
			}
		}
		out = append(out, cur...)
		prev = cur
	}
	return out
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// textString decodes a PDF text string: UTF-16BE or UTF-8 with a byte
// order mark, else PDFDocEncoding (read as Windows-1252, nearly the same
// for text).
func textString(b []byte) string {
	switch {
	case len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff:
		return utf16Text(b[2:], true)
	case len(b) >= 3 && b[0] == 0xef && b[1] == 0xbb && b[2] == 0xbf:
		return string(b[3:])
	}
	rs := make([]rune, len(b))
	for i, c := range b {
		rs[i] = latin1(c)
	}
	return string(rs)
}

func utf16Decode(u []uint16) []rune { return utf16.Decode(u) }
