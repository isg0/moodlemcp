// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"strings"
	"unicode"
)

// textRun is the text one string showed: where it lies on the page and
// in the page's lines.
type textRun struct {
	// line is the index of its line in pageText.lines (-1: a line that
	// stayed empty), at its byte offset there, text its text.
	line, at int
	text     string
	// x0 and x1 are where it starts and ends, y its baseline and h its
	// font height, all on the page.
	x0, x1, y, h float64
	// bot and top are its glyphs' extent below and above (both 0: not
	// known yet, estimated from its text: runBox).
	bot, top float64
	// used: a drawn bar has taken it into a group (a fraction or an
	// overlined text), which is a run of its own from then on.
	used bool
	// hang: a glyph of a math extension font, shown at its top (y is no
	// baseline: pfont.hang).
	hang bool
	// cuts are where its glyphs end inside it (splitRun).
	cuts []runCut
}

// runCut is the end of a glyph inside a run: the byte offset in its text
// where the next glyph starts and the x where it ends.
type runCut struct {
	at int
	x  float64
}

// bar is a thin straight line the page draws, as a filled rectangle or
// a stroked segment: its box on the page.
type bar struct {
	x0, y0, x1, y1 float64
}

func (b bar) width() float64  { return b.x1 - b.x0 }
func (b bar) height() float64 { return b.y1 - b.y0 }

// horizontal: a bar much wider than high; vertical the reverse.
func (b bar) horizontal() bool { return b.width() > 2*b.height() }
func (b bar) vertical() bool   { return b.height() > 2*b.width() }

// maxRuns and maxBars bound what one page keeps for drawn bars.
const (
	maxRuns = 20_000
	maxBars = 4_000
)

// upright tells whether a text matrix on the page is neither rotated
// nor mirrored.
func upright(m [6]float64) bool {
	return m[0] > 0 && m[3] > 0 && math.Abs(m[1]) <= 1e-6*m[0] && math.Abs(m[2]) <= 1e-6*m[3]
}

// addRun keeps the text the current string wrote to the line from byte
// start on, shown from x0 at baseline y in a font of height h.
func (p *pageText) addRun(start int, x0, y, h float64, hang bool) {
	s := p.cur.String()
	if start > len(s) || len(p.runs) >= maxRuns {
		return
	}
	t := s[start:]
	trimmed := strings.TrimLeftFunc(t, unicode.IsSpace)
	start += len(t) - len(trimmed)
	if trimmed = strings.TrimRightFunc(trimmed, unicode.IsSpace); trimmed == "" {
		return
	}
	var cuts []runCut
	for _, c := range p.ends {
		if c.at > start && c.at < start+len(trimmed) {
			cuts = append(cuts, runCut{c.at - start, c.x})
		}
	}
	p.runs = append(p.runs, textRun{line: len(p.lines), at: start, text: trimmed, x0: min(x0, p.x), x1: max(x0, p.x), y: y, h: h, hang: hang, cuts: cuts})
}

// splitRun splits run i where its glyphs end nearest to x, when that is
// within slack of x and inside the run: a bar over part of a string ("3"
// of "3i" under a root's vinculum) then lies over runs of its own. It
// tells whether it split.
func (p *pageText) splitRun(i int, x, slack float64) bool {
	r := &p.runs[i]
	k := -1
	for j, c := range r.cuts {
		if math.Abs(c.x-x) <= slack && (k < 0 || math.Abs(c.x-x) < math.Abs(r.cuts[k].x-x)) {
			k = j
		}
	}
	if k < 0 || r.x1 <= r.x0 {
		return false
	}
	c := r.cuts[k]
	left := strings.TrimRightFunc(r.text[:c.at], unicode.IsSpace)
	right := strings.TrimLeftFunc(r.text[c.at:], unicode.IsSpace)
	if left == "" || right == "" {
		return false
	}
	rest := *r
	rest.at, rest.text, rest.x0 = r.at+len(r.text)-len(right), right, c.x
	rest.cuts = nil
	for _, d := range r.cuts[k+1:] {
		if off := d.at - (len(r.text) - len(right)); off > 0 {
			rest.cuts = append(rest.cuts, runCut{off, d.x})
		}
	}
	r.text, r.x1, r.cuts = left, c.x, r.cuts[:k]
	p.runs = append(p.runs, rest)
	return true
}

// endRuns places the runs of the line just ended: lead bytes were
// trimmed from its start; kept tells whether it became a line.
func (p *pageText) endRuns(lead int, kept bool) {
	cur := len(p.lines)
	if kept {
		cur--
	}
	for i := len(p.runs) - 1; i >= 0 && p.runs[i].line == cur; i-- {
		if !kept {
			p.runs[i].line = -1
			continue
		}
		p.runs[i].at -= lead
	}
}

// path ops: the segments and rectangles of the path being built, in
// page space.
type pathState struct {
	cx, cy float64
	segs   [][4]float64
	rects  [][4]float64
}

// pt is a point of user space on the page.
func (p *pageText) pt(x, y float64) (float64, float64) {
	c := p.ctm
	return x*c[0] + y*c[2] + c[4], x*c[1] + y*c[3] + c[5]
}

// pathOp adds a path construction operator to the path being built.
func (p *pageText) pathOp(op string, st []any) {
	switch op {
	case "m", "l":
		n, ok := nums(st, 2)
		if !ok {
			return
		}
		x, y := p.pt(n[0], n[1])
		if op == "l" && len(p.path.segs) < maxBars {
			p.path.segs = append(p.path.segs, [4]float64{p.path.cx, p.path.cy, x, y})
		}
		p.path.cx, p.path.cy = x, y
	case "re":
		n, ok := nums(st, 4)
		if !ok || len(p.path.rects) >= maxBars {
			return
		}
		x0, y0 := p.pt(n[0], n[1])
		x1, y1 := p.pt(n[0]+n[2], n[1]+n[3])
		p.path.rects = append(p.path.rects, [4]float64{x0, y0, x1, y1})
		p.path.cx, p.path.cy = x0, y0
	case "c", "v", "y":
		// A curve is no bar; only its end point matters.
		if n, ok := nums(st, 2); ok {
			p.path.cx, p.path.cy = p.pt(n[0], n[1])
		}
	}
}

// paint ends the path: a fill keeps its thin rectangles as bars, a
// stroke its straight axis-parallel segments and the edges of its
// rectangles, as wide as the line width.
func (p *pageText) paint(fill, stroke bool) {
	defer func() { p.path.segs, p.path.rects = p.path.segs[:0], p.path.rects[:0] }()
	axis := math.Abs(p.ctm[1]) <= 1e-6*math.Abs(p.ctm[0]) && math.Abs(p.ctm[2]) <= 1e-6*math.Abs(p.ctm[3]) ||
		math.Abs(p.ctm[0]) <= 1e-6*math.Abs(p.ctm[1]) && math.Abs(p.ctm[3]) <= 1e-6*math.Abs(p.ctm[2])
	if !axis {
		return
	}
	half := p.lw * math.Sqrt(math.Abs(p.ctm[0]*p.ctm[3]-p.ctm[1]*p.ctm[2])) / 2
	add := func(b bar) {
		if len(p.bars) < maxBars && (b.horizontal() || b.vertical()) {
			p.bars = append(p.bars, b)
		}
	}
	line := func(x0, y0, x1, y1 float64) {
		switch {
		case y0 == y1:
			add(bar{min(x0, x1), y0 - half, max(x0, x1), y0 + half})
		case x0 == x1:
			add(bar{x0 - half, min(y0, y1), x0 + half, max(y0, y1)})
		}
	}
	for _, r := range p.path.rects {
		x0, x1, y0, y1 := min(r[0], r[2]), max(r[0], r[2]), min(r[1], r[3]), max(r[1], r[3])
		if fill {
			add(bar{x0, y0, x1, y1})
		}
		if stroke {
			line(x0, y0, x1, y0)
			line(x0, y1, x1, y1)
			line(x0, y0, x0, y1)
			line(x1, y0, x1, y1)
		}
	}
	if stroke {
		for _, s := range p.path.segs {
			line(s[0], s[1], s[2], s[3])
		}
	}
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// joined tells whether a horizontal bar meets a vertical one at an end
// (a table's or a box's edge).
func (p *pageText) joined(b bar) bool {
	tol := max(b.height(), 0.5)
	for _, v := range p.bars {
		if !v.vertical() || v.y0 > b.y1+tol || v.y1 < b.y0-tol {
			continue
		}
		for _, x := range []float64{b.x0, b.x1} {
			if x >= v.x0-tol && x <= v.x1+tol {
				return true
			}
		}
	}
	return false
}

// unwrapScript widens [s, e) over the script braces around it when the
// script has no base (a space, the line's start or a root sign before
// it, which takes no scripts: its radicand follows it): parts of an
// inline fraction are set raised and lowered, which reads as a script.
func unwrapScript(t string, s, e int) (int, int) {
	if s >= 2 && (t[s-2:s] == "^{" || t[s-2:s] == "_{") && e < len(t) && t[e] == '}' &&
		(s == 2 || t[s-3] == ' ' || strings.HasSuffix(t[:s-2], "√")) {
		return s - 2, e + 1
	}
	return s, e
}

// markEdited notes that a bar changed a line: its spaces are made
// single at the end.
func (p *pageText) markEdited(line int) {
	if p.edited == nil {
		p.edited = map[int]bool{}
	}
	p.edited[line] = true
}

// markUsed marks runs as taken by a bar.
func (p *pageText) markUsed(groups ...[]int) {
	for _, g := range groups {
		for _, i := range g {
			p.runs[i].used = true
		}
	}
}

// findRuns finds runs in the lines: their line and the bytes [s, e) from
// the first to the last, widened over the script braces they open or
// close; ok is false when they are not all on one line or not found, or
// when other text lies between them.
func (p *pageText) findRuns(is []int) (line, s, e int, ok bool) {
	line, s, e = -1, math.MaxInt, -1
	for _, i := range is {
		l, a, found := p.locate(i)
		if !found || line >= 0 && l != line {
			return 0, 0, 0, false
		}
		line, s, e = l, min(s, a), max(e, a+len(p.runs[i].text))
	}
	if line < 0 {
		return 0, 0, 0, false
	}
	t := p.lines[line]
	// Only spaces and script braces between the runs.
	inside := t[s:e]
	for _, i := range is {
		inside = strings.Replace(inside, p.runs[i].text, "", 1)
	}
	if strings.Trim(inside, " ^_{}") != "" {
		return 0, 0, 0, false
	}
	open, unmatched := 0, 0
	for _, c := range t[s:e] {
		switch c {
		case '{':
			open++
		case '}':
			if open > 0 {
				open--
			} else {
				unmatched++
			}
		}
	}
	if unmatched > 0 && s >= 2 && (t[s-2:s] == "^{" || t[s-2:s] == "_{") {
		s -= 2
		unmatched--
	}
	if open > 0 && e < len(t) && t[e] == '}' {
		e++
		open--
	}
	if unmatched > 0 || open > 0 {
		return 0, 0, 0, false
	}
	return line, s, e, true
}

// locate finds a run in its line: at its offset, else as the only
// occurrence of its text.
func (p *pageText) locate(i int) (line, at int, ok bool) {
	r := &p.runs[i]
	if r.line < 0 || r.line >= len(p.lines) {
		return 0, 0, false
	}
	t := p.lines[r.line]
	if r.at >= 0 && r.at+len(r.text) <= len(t) && t[r.at:r.at+len(r.text)] == r.text {
		return r.line, r.at, true
	}
	if strings.Count(t, r.text) == 1 {
		r.at = strings.Index(t, r.text)
		return r.line, r.at, true
	}
	return 0, 0, false
}

// edit replaces the bytes [s, e) of a line and moves the runs after them.
func (p *pageText) edit(line, s, e int, with string) {
	t := p.lines[line]
	left, right := t[:s], t[e:]
	if with == "" {
		left = strings.TrimRight(left, " ")
		if left != "" && right != "" && !strings.HasPrefix(right, " ") {
			left += " "
		}
	}
	p.lines[line] = left + with + right
	p.markEdited(line)
	shift := len(left) + len(with) - e
	for i := range p.runs {
		r := &p.runs[i]
		if r.line != line {
			continue
		}
		switch {
		case r.at >= e:
			r.at += shift
		case r.at+len(r.text) > s:
			r.used = true
		}
	}
}

// joinAround joins the line that holds only a fraction with the lines
// before and after it whose baselines lie between the fraction's parts
// (lo and hi): the text it stands in ("x =" before it, "+ 1" after).
func (p *pageText) joinAround(line int, lo, hi float64) {
	between := func(i int) bool {
		return i >= 0 && i < len(p.lines) && i < len(p.ys) && p.ys[i] >= lo && p.ys[i] < hi
	}
	prev := line - 1
	for prev >= 0 && strings.TrimSpace(p.lines[prev]) == "" {
		prev--
	}
	next := line + 1
	for next < len(p.lines) && strings.TrimSpace(p.lines[next]) == "" {
		next++
	}
	target := line
	if between(prev) {
		p.move(line, prev)
		target = prev
	}
	if between(next) {
		p.move(next, target)
	}
}

// move appends line from to line to, after a space, and empties it.
func (p *pageText) move(from, to int) {
	off := len(p.lines[to]) + 1
	p.lines[to] += " " + strings.TrimSpace(p.lines[from])
	p.markEdited(to)
	lead := len(p.lines[from]) - len(strings.TrimLeft(p.lines[from], " "))
	p.lines[from] = ""
	for i := range p.runs {
		if p.runs[i].line == from {
			p.runs[i].line, p.runs[i].at = to, p.runs[i].at+off-lead
		}
	}
}

// dropEmptyLines removes the lines bars emptied, with their heights,
// baselines and faces, and makes the single spaces of the lines they
// changed; the runs follow their lines.
func (p *pageText) dropEmptyLines() {
	keep := 0
	to := make([]int, len(p.lines))
	for i, t := range p.lines {
		to[i] = -1
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		if p.edited[i] {
			t = p.singleSpaces(i)
		}
		to[i] = keep
		p.lines[keep] = t
		if i < len(p.heights) && i < len(p.ys) && i < len(p.bolds) {
			p.heights[keep], p.ys[keep], p.bolds[keep] = p.heights[i], p.ys[i], p.bolds[i]
		}
		keep++
	}
	p.lines = p.lines[:keep]
	for i := range p.runs {
		if r := &p.runs[i]; r.line >= 0 && r.line < len(to) {
			r.line = to[r.line]
		}
	}
	p.edited = nil
	p.heights, p.ys, p.bolds = p.heights[:min(keep, len(p.heights))], p.ys[:min(keep, len(p.ys))], p.bolds[:min(keep, len(p.bolds))]
}

// singleSpaces is line i's text with its spaces made single and
// trimmed (strings.Fields); its runs move with their text.
func (p *pageText) singleSpaces(i int) string {
	raw := p.lines[i]
	var b strings.Builder
	to := make([]int, len(raw)+1)
	space := false
	for k, c := range raw {
		to[k] = b.Len()
		if unicode.IsSpace(c) {
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			to[k] = b.Len()
			space = false
		}
		b.WriteRune(c)
	}
	to[len(raw)] = b.Len()
	for k := range p.runs {
		if r := &p.runs[k]; r.line == i && r.at >= 0 && r.at <= len(raw) {
			r.at = to[r.at]
		}
	}
	return b.String()
}

// wrapPart is a fraction's part or an overlined text: as it is when it
// is one token (letters, digits, primes, scripts, after overline marks)
// or already in parentheses that enclose all of it, else in parentheses.
func wrapPart(s string) string {
	s = strings.TrimSpace(s)
	if enclosed(s) {
		return s
	}
	for _, r := range strings.TrimLeft(s, "‾") {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("′'^_{}.", r) {
			return "(" + s + ")"
		}
	}
	return s
}

// enclosed tells whether s is "(…)" with the first parenthesis closed
// by the last.
func enclosed(s string) bool {
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return false
	}
	depth := 0
	for i, c := range s {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i < len(s)-1 {
				return false
			}
		}
	}
	return depth == 0
}
