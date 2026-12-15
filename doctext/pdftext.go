// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"math"
	"strings"
)

// maxOps bounds the operators of one page (forms included).
const maxOps = 3_000_000

// maxFormDepth bounds nested form XObjects.
const maxFormDepth = 8

// maxSaveDepth bounds the saved graphics states (q) kept; deeper saves
// are counted so that their Q still pairs up.
const maxSaveDepth = 64

// pageText runs the content of one page and collects its lines.
type pageText struct {
	f     *pdfFile
	fonts map[any]*pfont
	lines []string
	cur   strings.Builder
	// The text state.
	tm, tlm [6]float64
	// ctm is the current transformation matrix; saved holds the ones q
	// saved and over counts the saves beyond maxSaveDepth.
	ctm                 [6]float64
	saved               [][6]float64
	over                int
	font                *pfont
	size, tc, tw, th, l float64
	// y is the baseline of the current line, x where the last text
	// ended (both on the page, after the text and the transformation
	// matrix); have: a line has begun.
	x, y         float64
	have         bool
	images       int
	known, unkn  int
	ops          int
	stopped      bool
	glyphs       []glyph
	visitedForms map[pref]bool
}

func newPageText(f *pdfFile, fonts map[any]*pfont) *pageText {
	return &pageText{f: f, fonts: fonts, th: 1, size: 1, ctm: identity, visitedForms: map[pref]bool{}}
}

var identity = [6]float64{1, 0, 0, 1, 0, 0}

// mul is the matrix product a × b.
func mul(a, b [6]float64) [6]float64 {
	return [6]float64{
		a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3],
		a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3],
		a[4]*b[0] + a[5]*b[2] + b[4], a[4]*b[1] + a[5]*b[3] + b[5],
	}
}

// onPage is the text matrix m placed on the page by the current
// transformation matrix.
func (p *pageText) onPage(m [6]float64) [6]float64 { return mul(m, p.ctm) }

// fontHeight is the size of the current font on the page.
func (p *pageText) fontHeight() float64 {
	d := p.onPage(p.tm)
	h := p.size * math.Hypot(d[2], d[3])
	if h <= 0 || math.IsNaN(h) || math.IsInf(h, 0) {
		return 1
	}
	return h
}

// newline ends the current line.
func (p *pageText) newline() {
	t := strings.TrimSpace(p.cur.String())
	p.cur.Reset()
	if t != "" {
		p.lines = append(p.lines, t)
	}
}

func (p *pageText) space() {
	s := p.cur.String()
	if s != "" && !strings.HasSuffix(s, " ") {
		p.cur.WriteByte(' ')
	}
}

// moveTo sets the text matrix and decides between a new line (the
// baseline moved by more than about half a line), a word gap and
// nothing.
func (p *pageText) moveTo(m [6]float64) {
	p.tm = m
	h := p.fontHeight()
	d := p.onPage(m)
	switch {
	case !p.have:
	case math.Abs(d[5]-p.y) > h*0.6:
		p.newline()
	case d[4]-p.x > h*0.15 || p.x-d[4] > h:
		p.space()
	}
}

// show adds the text of a string and moves past it.
func (p *pageText) show(s []byte) {
	if p.font == nil {
		p.font = &pfont{codeLen: 1, dw: 0.5, spaceCode: 32}
	}
	if y := p.onPage(p.tm)[5]; !p.have || math.Abs(y-p.y) > p.fontHeight()*0.6 {
		if p.have {
			p.newline()
		}
		p.y, p.have = y, true
	}
	p.glyphs = p.font.decode(s, p.glyphs[:0])
	for _, g := range p.glyphs {
		if g.known {
			p.known++
			p.cur.WriteString(g.text)
		} else {
			p.unkn++
		}
		adv := g.code
		w := p.font.width(adv)*p.size + p.tc
		if g.code == p.font.spaceCode && p.font.codeLen == 1 {
			w += p.tw
		}
		p.advance(w * p.th)
	}
}

// advance moves the text matrix by tx (text space).
func (p *pageText) advance(tx float64) {
	p.tm[4] += tx * p.tm[0]
	p.tm[5] += tx * p.tm[1]
	p.x = p.onPage(p.tm)[4]
}

// run interprets a content stream with its resources.
func (p *pageText) run(content []byte, res pdict, depth int) {
	l := &lexer{b: content}
	var st []any
	for !p.stopped {
		if p.ops++; p.ops > maxOps {
			p.stopped = true
			p.f.capped = true
			return
		}
		if p.ops%8192 == 0 && p.f.ctx.Err() != nil {
			p.stopped = true
			return
		}
		v, ok := l.object(0)
		if !ok {
			if l.pos >= len(l.b) {
				return
			}
			st = st[:0]
			continue
		}
		op, isOp := v.(pkeyword)
		if !isOp {
			if len(st) < 64 {
				st = append(st, v)
			}
			continue
		}
		p.op(string(op), st, res, depth, l)
		st = st[:0]
	}
}

func nums(st []any, n int) ([]float64, bool) {
	if len(st) < n {
		return nil, false
	}
	out := make([]float64, n)
	for i, v := range st[len(st)-n:] {
		f, ok := asFloat(v)
		if !ok {
			return nil, false
		}
		out[i] = f
	}
	return out, true
}

// op runs one operator.
func (p *pageText) op(op string, st []any, res pdict, depth int, l *lexer) {
	switch op {
	case "BT":
		p.tm, p.tlm = identity, identity
	case "q":
		if len(p.saved) < maxSaveDepth {
			p.saved = append(p.saved, p.ctm)
		} else {
			p.over++
		}
	case "Q":
		switch {
		case p.over > 0:
			p.over--
		case len(p.saved) > 0:
			p.ctm = p.saved[len(p.saved)-1]
			p.saved = p.saved[:len(p.saved)-1]
		}
	case "cm":
		if n, ok := nums(st, 6); ok {
			p.ctm = mul([6]float64{n[0], n[1], n[2], n[3], n[4], n[5]}, p.ctm)
		}
	case "Tf":
		if len(st) >= 2 {
			if n, ok := st[len(st)-2].(pname); ok {
				p.font = p.f.font(p.f.dict(res["Font"])[n], p.fonts)
			}
			if s, ok := asFloat(st[len(st)-1]); ok {
				p.size = s
			}
		}
	case "Tc", "Tw", "Tz", "TL":
		if n, ok := nums(st, 1); ok {
			switch op {
			case "Tc":
				p.tc = n[0]
			case "Tw":
				p.tw = n[0]
			case "Tz":
				p.th = n[0] / 100
			default:
				p.l = n[0]
			}
		}
	case "Td", "TD":
		if n, ok := nums(st, 2); ok {
			if op == "TD" {
				p.l = -n[1]
			}
			p.tlm = mul([6]float64{1, 0, 0, 1, n[0], n[1]}, p.tlm)
			p.moveTo(p.tlm)
		}
	case "Tm":
		if n, ok := nums(st, 6); ok {
			p.tlm = [6]float64{n[0], n[1], n[2], n[3], n[4], n[5]}
			p.moveTo(p.tlm)
		}
	case "T*":
		p.nextLine()
	case "Tj":
		if len(st) > 0 {
			if s, ok := st[len(st)-1].(pstring); ok {
				p.show(s)
			}
		}
	case "'", "\"":
		p.nextLine()
		if len(st) > 0 {
			if s, ok := st[len(st)-1].(pstring); ok {
				if op == "\"" {
					if n, ok := nums(st[:len(st)-1], 2); ok {
						p.tw, p.tc = n[0], n[1]
					}
				}
				p.show(s)
			}
		}
	case "TJ":
		if len(st) > 0 {
			arr, _ := st[len(st)-1].([]any)
			p.showArray(arr)
		}
	case "Do":
		if len(st) > 0 {
			if n, ok := st[len(st)-1].(pname); ok {
				p.xobject(p.f.dict(res["XObject"])[n], res, depth)
			}
		}
	case "BI":
		p.images++
		skipInlineImage(l)
	}
}

// nextLine is T*: the start of the next line.
func (p *pageText) nextLine() {
	p.tlm = mul([6]float64{1, 0, 0, 1, 0, -p.l}, p.tlm)
	p.tm = p.tlm
	if p.have {
		p.newline()
		p.y = p.onPage(p.tm)[5]
	}
}

// showArray is TJ: strings, and numbers that move back (a big one is a
// word gap).
func (p *pageText) showArray(arr []any) {
	for _, v := range arr {
		switch x := v.(type) {
		case pstring:
			p.show(x)
		case int64, float64:
			n, _ := asFloat(x)
			if n < -180 {
				p.space()
			}
			p.advance(-n / 1000 * p.size * p.th)
		}
	}
}

// xobject runs a form or counts an image.
func (p *pageText) xobject(v any, res pdict, depth int) {
	s, ok := p.f.resolve(v).(*pstream)
	if !ok {
		return
	}
	switch p.f.name(s.dict["Subtype"]) {
	case "Image":
		p.images++
	case "Form":
		r, isRef := v.(pref)
		if depth >= maxFormDepth || isRef && p.visitedForms[r] {
			return
		}
		if isRef {
			p.visitedForms[r] = true
			defer delete(p.visitedForms, r)
		}
		data, err := p.f.decode(s)
		if err != nil {
			return
		}
		fres := p.f.dict(s.dict["Resources"])
		if fres == nil {
			fres = res
		}
		// A form runs in a saved graphics state, with its /Matrix
		// added to the transformation matrix.
		saveTm, saveTlm := p.tm, p.tlm
		saveCtm, saved, over := p.ctm, p.saved, p.over
		p.saved, p.over = nil, 0
		if a := p.f.array(s.dict["Matrix"]); len(a) == 6 {
			if m, ok := nums(a, 6); ok {
				p.ctm = mul([6]float64{m[0], m[1], m[2], m[3], m[4], m[5]}, p.ctm)
			}
		}
		p.run(data, fres, depth+1)
		p.tm, p.tlm = saveTm, saveTlm
		p.ctm, p.saved, p.over = saveCtm, saved, over
	}
}

// skipInlineImage passes the data of an inline image (after BI ... ID)
// up to its EI.
func skipInlineImage(l *lexer) {
	i := bytes.Index(l.b[l.pos:], []byte("ID"))
	if i < 0 {
		l.pos = len(l.b)
		return
	}
	p := l.pos + i + 3
	for p < len(l.b) {
		k := bytes.Index(l.b[p:], []byte("EI"))
		if k < 0 {
			l.pos = len(l.b)
			return
		}
		at := p + k
		if isSpace(l.b[at-1]) && (at+2 == len(l.b) || isSpace(l.b[at+2])) {
			l.pos = at + 2
			return
		}
		p = at + 2
	}
	l.pos = len(l.b)
}
