// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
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
	x, y float64
	have bool
	// lineH is the font height of the current line's own text (not its
	// scripts); levels are the scripts open, innermost last; hung: a
	// glyph of an extension font began the line, so y is that glyph's
	// top and the baseline is not known yet; hangBase is the last such
	// glyph while its scripts may follow, pendHang the one being shown;
	// moved: Td, Tm or T* moved the text since the last string.
	lineH    float64
	levels   []scriptLevel
	hung     bool
	hangBase *hangGlyph
	pendHang *hangGlyph
	moved    bool
	// hang: the string being shown hangs below its point (pfont.hang).
	hang bool
	// heights holds the lineH of each line of lines, ys its baseline.
	heights, ys []float64
	// bolds tells for each line of lines whether all of its text is set
	// in a bold face; thin: the current line has text in another face.
	bolds []bool
	thin  bool
	// paths counts the painted paths, segs the segments of the path
	// being built (vector drawings).
	paths, segs int
	images      int
	known, unkn int
	ops         int
	stopped     bool
	glyphs      []glyph
	// ends are where each glyph of the string being shown ends: its
	// offset in cur and x on the page (runCut).
	ends         []runCut
	visitedForms map[pref]bool
	// pendLig is the ligature a glyph that ended the last string may
	// stand for, pendRaw that glyph's text (pfont.ligatures).
	pendLig, pendRaw string
	// runs are the strings shown, bars the thin lines drawn, path the
	// path being built and lw the line width, savedLW the widths q
	// saved (fraction bars and overlines: applyBars).
	runs    []textRun
	bars    []bar
	path    pathState
	lw      float64
	savedLW []float64
	// edited are the lines a bar changed (their spaces are made
	// single).
	edited map[int]bool
}

func newPageText(f *pdfFile, fonts map[any]*pfont) *pageText {
	return &pageText{f: f, fonts: fonts, th: 1, size: 1, ctm: identity, lw: 1, visitedForms: map[pref]bool{}}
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
	p.closeTo(0)
	raw := negate(p.cur.String())
	t := strings.TrimSpace(raw)
	p.cur.Reset()
	if t != "" {
		p.lines = append(p.lines, t)
		p.heights = append(p.heights, p.lineH)
		p.ys = append(p.ys, p.y)
		p.bolds = append(p.bolds, !p.thin)
	}
	p.endRuns(len(raw)-len(strings.TrimLeftFunc(raw, unicode.IsSpace)), t != "")
	p.lineH, p.thin, p.hung, p.hangBase = 0, false, false, nil
}

// show adds the text of a string and moves past it.
func (p *pageText) show(s []byte) {
	if p.font == nil {
		p.font = &pfont{codeLen: 1, dw: 0.5, spaceCode: 32}
	}
	p.glyphs = p.font.decode(s, p.glyphs[:0])
	// TeX's radical sign hangs below the point it is shown at, as the
	// glyphs of an extension font do.
	p.hang = p.font.hang || p.font.texMath && len(p.glyphs) == 1 && p.glyphs[0].text == "√"
	p.place()
	start, at, h := p.cur.Len(), p.onPage(p.tm), p.fontHeight()
	if p.pendLig != "" {
		p.resolveLigature()
	}
	if lig := p.font.ligatures(p.glyphs, p.lastRune()); lig != "" {
		p.pendLig, p.pendRaw = lig, p.glyphs[len(p.glyphs)-1].text
	}
	p.ends = p.ends[:0]
	for _, g := range p.glyphs {
		if g.known {
			p.known++
			p.cur.WriteString(g.text)
			if !p.font.bold && strings.TrimSpace(g.text) != "" {
				p.thin = true
			}
		} else {
			p.unkn++
		}
		adv := g.code
		w := p.font.width(adv)*p.size + p.tc
		if g.code == p.font.spaceCode && p.font.codeLen == 1 {
			w += p.tw
		}
		p.advance(w * p.th)
		p.ends = append(p.ends, runCut{p.cur.Len(), p.x})
	}
	if g := p.pendHang; g != nil {
		g.x1, p.hangBase, p.pendHang = p.x, g, nil
		if len(p.glyphs) > 0 {
			r, _ := utf8.DecodeRuneInString(p.glyphs[0].text)
			g.opens = unicode.Is(unicode.Ps, r)
		}
	}
	if upright(at) {
		p.addRun(start, at[4], at[5], h, p.hang)
	}
}

// resolveLigature reads the glyph that ended the last string as its
// ligature when the line still ends with it and the new string goes on
// with a lower-case letter.
func (p *pageText) resolveLigature() {
	lig, raw := p.pendLig, p.pendRaw
	p.pendLig, p.pendRaw = "", ""
	if len(p.glyphs) == 0 {
		return
	}
	if r, _ := utf8.DecodeRuneInString(p.glyphs[0].text); !unicode.IsLower(r) {
		return
	}
	s := p.cur.String()
	if raw == "" || !strings.HasSuffix(s, raw) {
		return
	}
	p.cur.Reset()
	p.cur.WriteString(s[:len(s)-len(raw)])
	p.cur.WriteString(lig)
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
		p.save()
	case "Q":
		p.restore()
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
	case "w":
		if n, ok := nums(st, 1); ok {
			p.lw = n[0]
		}
	case "m", "l", "c", "v", "y", "re":
		p.segs++
		p.pathOp(op, st)
	case "S", "s", "f", "F", "f*", "B", "B*", "b", "b*":
		if p.segs > 0 {
			p.paths++
		}
		p.segs = 0
		p.paint(op != "S" && op != "s", strings.ContainsAny(op, "SsBb"))
	case "n":
		p.segs = 0
		p.path.segs, p.path.rects = p.path.segs[:0], p.path.rects[:0]
	}
}

// save is q: it saves the transformation matrix and the line width.
func (p *pageText) save() {
	if len(p.saved) < maxSaveDepth {
		p.saved = append(p.saved, p.ctm)
		p.savedLW = append(p.savedLW, p.lw)
	} else {
		p.over++
	}
}

// restore is Q: it restores what the matching q saved.
func (p *pageText) restore() {
	switch {
	case p.over > 0:
		p.over--
	case len(p.saved) > 0:
		n := len(p.saved) - 1
		p.ctm, p.saved = p.saved[n], p.saved[:n]
		p.lw, p.savedLW = p.savedLW[n], p.savedLW[:n]
	}
}

// nextLine is T*: the start of the next line.
func (p *pageText) nextLine() {
	p.tlm = mul([6]float64{1, 0, 0, 1, 0, -p.l}, p.tlm)
	p.tm = p.tlm
	if p.have {
		p.newline()
		p.startLine(p.onPage(p.tm)[5], p.fontHeight(), false)
	}
}

// lastRune is the last character of the current line (0: none).
func (p *pageText) lastRune() rune {
	s := p.cur.String()
	if s == "" {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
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
		saveCtm, saved, over, savedLW, lw := p.ctm, p.saved, p.over, p.savedLW, p.lw
		p.saved, p.over, p.savedLW = nil, 0, nil
		if a := p.f.array(s.dict["Matrix"]); len(a) == 6 {
			if m, ok := nums(a, 6); ok {
				p.ctm = mul([6]float64{m[0], m[1], m[2], m[3], m[4], m[5]}, p.ctm)
			}
		}
		p.run(data, fres, depth+1)
		p.tm, p.tlm = saveTm, saveTlm
		p.ctm, p.saved, p.over, p.savedLW, p.lw = saveCtm, saved, over, savedLW, lw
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
