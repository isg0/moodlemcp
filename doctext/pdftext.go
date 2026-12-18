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
	// scripts); script is +1 inside a superscript, -1 inside a
	// subscript; moved: Td, Tm or T* moved the text since the last
	// string.
	lineH  float64
	script int
	moved  bool
	// heights holds the lineH of each line of lines, ys its baseline.
	heights, ys []float64
	// bolds tells for each line of lines whether all of its text is set
	// in a bold face; thin: the current line has text in another face.
	bolds []bool
	thin  bool
	// paths counts the painted paths, segs the segments of the path
	// being built (vector drawings).
	paths, segs  int
	images       int
	known, unkn  int
	ops          int
	stopped      bool
	glyphs       []glyph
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
	p.closeScript()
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
	p.lineH, p.thin = 0, false
}

// closeScript ends a superscript or subscript (an empty one is dropped).
func (p *pageText) closeScript() {
	if p.script == 0 {
		return
	}
	p.script = 0
	s := p.cur.String()
	if t := strings.TrimRight(s, " "); strings.HasSuffix(t, "^{") || strings.HasSuffix(t, "_{") {
		p.cur.Reset()
		p.cur.WriteString(t[:len(t)-2])
		if len(t) < len(s) {
			p.cur.WriteByte(' ')
		}
		return
	}
	// A long run of several words is no script but text set smaller
	// (a note, a caption): it stays plain text after a space.
	if i := max(strings.LastIndex(s, "^{"), strings.LastIndex(s, "_{")); i >= 0 {
		if run := strings.TrimSpace(s[i+2:]); utf8.RuneCountInString(run) > maxScriptRunes && strings.Contains(run, " ") {
			left := strings.TrimRight(s[:i], " ")
			p.cur.Reset()
			p.cur.WriteString(left)
			p.cur.WriteByte(' ')
			p.cur.WriteString(s[i+2:])
			p.shiftRuns(i+2, len(left)+1-(i+2))
			return
		}
	}
	// No spaces inside the braces: "RTT_{EST  }" is "RTT_{EST}".
	i := max(strings.LastIndex(s, "^{"), strings.LastIndex(s, "_{")) + 2
	run := strings.TrimSpace(s[i:])
	p.cur.Reset()
	p.cur.WriteString(s[:i] + run + "}")
	p.shiftRuns(i, len(strings.TrimLeft(s[i:], " "))-len(s[i:]))
	if strings.HasSuffix(s, " ") {
		p.cur.WriteByte(' ')
	}
}

// shiftRuns moves the runs of the current line that start at byte from
// or later by delta bytes: the line's text before them changed.
func (p *pageText) shiftRuns(from, delta int) {
	for i := len(p.runs) - 1; i >= 0 && p.runs[i].line == len(p.lines); i-- {
		if p.runs[i].at >= from {
			p.runs[i].at += delta
		}
	}
}

// scriptBase is whether r can carry a script: not a symbol or emoji (a
// lightning bolt beside a diagram label), nor a private-use glyph.
func scriptBase(r rune) bool {
	return !unicode.In(r, unicode.So, unicode.Sk, unicode.Sc, unicode.Co)
}

// Scripts: text set smaller (at most scriptSize of the line's height)
// and raised by scriptMin to scriptMax of it, or lowered by scriptMin to
// subMax, is a superscript or a subscript of the line when it starts
// right after the text before it (at most scriptGap of the line's height
// away, or overlapping by a little). Deeper lowered text lies below the
// line (a caption under a table cell), and a run of several words over
// maxScriptRunes characters is plain text set smaller.
const (
	scriptSize, scriptMin, scriptMax, subMax = 0.85, 0.12, 0.75, 0.45
	scriptGap                                = 0.3
	maxScriptRunes                           = 4
)

func (p *pageText) space() {
	s := p.cur.String()
	if s != "" && !strings.HasSuffix(s, " ") {
		p.cur.WriteByte(' ')
	}
}

// moveTo sets the text matrix; the next string decides between a new
// line, a script, a word gap and nothing (place).
func (p *pageText) moveTo(m [6]float64) {
	p.tm = m
	p.moved = true
}

// place decides where the text about to be shown goes: a new line (the
// baseline moved by more than about half a line), a superscript or
// subscript (smaller and a little raised or lowered), back from one, a
// word gap after a move, or nothing.
func (p *pageText) place() {
	h := p.fontHeight()
	d := p.onPage(p.tm)
	moved := p.moved
	p.moved = false
	if !p.have {
		p.y, p.have, p.lineH = d[5], true, h
		return
	}
	dy := d[5] - p.y
	base := p.lineH
	switch {
	case base > 0 && h <= base*scriptSize && (p.script != 0 || scriptBase(p.lastRune())) && p.scriptAt(dy, d[4]-p.x, base):
		want := 1
		if dy < 0 {
			want = -1
		}
		if p.script != want {
			p.closeScript()
			if want > 0 {
				p.cur.WriteString("^{")
			} else {
				p.cur.WriteString("_{")
			}
			p.script = want
			return
		}
	case math.Abs(dy) > h*0.6:
		p.newline()
		p.y, p.lineH = d[5], h
		return
	default:
		if p.script != 0 && math.Abs(dy) < base*scriptMin {
			p.closeScript()
		}
		if p.script == 0 {
			p.lineH = max(p.lineH, h)
		}
	}
	if moved && (d[4]-p.x > h*0.15 || p.x-d[4] > h) {
		p.space()
	}
}

// scriptAt tells whether smaller text dy above the line's baseline
// (below when negative) and gap after the text before it is a script of
// a line of height base. Inside a script only the height counts: its
// text goes on where the script's last glyph ended.
func (p *pageText) scriptAt(dy, gap, base float64) bool {
	up := math.Abs(dy)
	if up < base*scriptMin || dy > 0 && up > base*scriptMax || dy < 0 && up > base*subMax {
		return false
	}
	return p.script != 0 || gap >= -base*0.1 && gap <= base*scriptGap
}

// show adds the text of a string and moves past it.
func (p *pageText) show(s []byte) {
	if p.font == nil {
		p.font = &pfont{codeLen: 1, dw: 0.5, spaceCode: 32}
	}
	p.place()
	start, at, h := p.cur.Len(), p.onPage(p.tm), p.fontHeight()
	p.glyphs = p.font.decode(s, p.glyphs[:0])
	if p.pendLig != "" {
		p.resolveLigature()
	}
	if lig := p.font.ligatures(p.glyphs, p.lastRune()); lig != "" {
		p.pendLig, p.pendRaw = lig, p.glyphs[len(p.glyphs)-1].text
	}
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
	}
	if upright(at) {
		p.addRun(start, at[4], at[5], h)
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
		p.y, p.lineH = p.onPage(p.tm)[5], p.fontHeight()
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
