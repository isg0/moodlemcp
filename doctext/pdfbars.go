// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"slices"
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
	// used: a drawn bar has taken it.
	used bool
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

// Drawn bars between or above text, by the font height h of that text:
// a fraction bar or an overline is at most barThick·h thick and at most
// barFracLen·h (barOverLen·h for an overline) long; text counts as above
// it when its baseline is barAboveMin·h to barAbove·h above, and as below
// when the bar is barBelowMin·h to barBelowMax·h above its baseline
// (barOverMax·h for an overline). Closer above its baseline the bar
// strikes the text through; closer below it underlines it (an underline
// lies about 0.1 to 0.14 of the font size below the baseline, in TeX and
// in the usual fonts' metrics, while a numerator sits at least about 0.18
// of its own size above the bar).
// The text above and below lies within barSlack·h of the bar's ends,
// centered on it within barCenter of its length (plus barSlack·h), and
// the wider part spans it but for at most barSlack·h at each end: a
// fraction bar or an overline is as long as its text (TeX's and the
// usual equation editors'), while a rule of a table reaches past its
// cells by their padding. A part of a fraction has no text of its own baseline within
// barNear·h of the bar's ends; the parts of an overlined text are at most
// barGap·h apart.
const (
	barThick, barFracLen, barOverLen     = 0.2, 40, 15
	barAbove, barBelowMin, barBelowMax   = 1.5, 0.35, 1.6
	barAboveMin                          = 0.16
	barOverMax, barSlack, barCenter      = 1.2, 0.3, 0.05
	barNear                              = 0.5
	barGap, barBaseline, barMinLenHeight = 0.6, 0.3, 0.3
)

// upright tells whether a text matrix on the page is neither rotated
// nor mirrored.
func upright(m [6]float64) bool {
	return m[0] > 0 && m[3] > 0 && math.Abs(m[1]) <= 1e-6*m[0] && math.Abs(m[2]) <= 1e-6*m[3]
}

// addRun keeps the text the current string wrote to the line from byte
// start on, shown from x0 at baseline y in a font of height h.
func (p *pageText) addRun(start int, x0, y, h float64) {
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
	p.runs = append(p.runs, textRun{line: len(p.lines), at: start, text: trimmed, x0: min(x0, p.x), x1: max(x0, p.x), y: y, h: h})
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

// applyBars writes the drawn fraction bars and overlines into the lines:
// "a/b" ("(a + 1)/b" for more than one word) for text above and below a
// short bar, "‾A" ("‾(A ∪ B)") for text under a short bar with no
// numerator above it. Bars of tables and boxes (that meet another bar at
// an end), long rules, underlines (just below text) and strikes (through
// it) change nothing.
func (p *pageText) applyBars() {
	if len(p.bars) == 0 || len(p.runs) == 0 {
		return
	}
	maxH := 0.0
	for _, r := range p.runs {
		maxH = max(maxH, r.h)
	}
	var hs []bar
	for _, b := range p.bars {
		if b.horizontal() && b.height() <= barThick*maxH && b.width() <= barFracLen*maxH && !p.joined(b) {
			hs = append(hs, b)
		}
	}
	// Inner bars first: a short one may sit inside a longer one's part.
	slices.SortStableFunc(hs, func(a, b bar) int { return cmpFloat(a.width(), b.width()) })
	for _, b := range hs {
		above, below, ok := p.barParts(b)
		switch {
		case !ok:
		case len(above) > 0 && len(below) > 0:
			// Text above that is part of a longer line, or reaches past
			// the bar, is the line before (at the usual leading its
			// baseline lies just above an overline), not a numerator.
			if !p.fraction(b, above, below) && (p.crowded(b, above) || !p.fits(b, above, false)) {
				p.overline(b, below)
			}
		case len(below) > 0:
			p.overline(b, below)
		}
	}
	p.dropEmptyLines()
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

// barParts are the runs above and below a horizontal bar (indices into
// p.runs); ok is false when text runs through the bar, when the bar is
// too thick or too long for the text, or a run is taken already.
func (p *pageText) barParts(b bar) (above, below []int, ok bool) {
	mid := (b.y0 + b.y1) / 2
	h := 0.0
	for i, r := range p.runs {
		if r.line < 0 || r.x1 <= r.x0 {
			continue
		}
		if over := min(r.x1, b.x1) - max(r.x0, b.x0); over < 0.5*(r.x1-r.x0) {
			continue
		}
		dy := r.y - mid
		switch {
		case dy > 0 && dy < barAboveMin*r.h:
			return nil, nil, false // an underline
		case dy > 0 && dy <= barAbove*r.h:
			above = append(above, i)
		case dy < 0 && -dy >= barBelowMin*r.h && -dy <= barBelowMax*r.h:
			below = append(below, i)
		case dy <= 0 && -dy < barBelowMin*r.h:
			return nil, nil, false // a strike through the text
		default:
			continue
		}
		if r.used {
			return nil, nil, false
		}
		h = max(h, r.h)
	}
	if h == 0 || b.height() > barThick*h || b.width() < barMinLenHeight*h || b.width() > barFracLen*h {
		return nil, nil, false
	}
	return above, below, true
}

// span is the extent of runs: left, right, lowest and highest baseline
// (of the runs in the largest font: scripts aside) and the largest font
// height.
func (p *pageText) span(is []int) (x0, x1, ylo, yhi, h float64) {
	x0, x1, ylo, yhi = math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, i := range is {
		r := p.runs[i]
		x0, x1, h = min(x0, r.x0), max(x1, r.x1), max(h, r.h)
	}
	for _, i := range is {
		if r := p.runs[i]; r.h > scriptSize*h {
			ylo, yhi = min(ylo, r.y), max(yhi, r.y)
		}
	}
	return x0, x1, ylo, yhi, h
}

// fits tells whether runs sit on one baseline within a bar's reach and
// centered on it; spanning: they also span it (but for its ends).
func (p *pageText) fits(b bar, is []int, spanning bool) bool {
	x0, x1, ylo, yhi, h := p.span(is)
	slack := barSlack * h
	return yhi-ylo <= barBaseline*h && x0 >= b.x0-slack && x1 <= b.x1+slack &&
		(!spanning || x1-x0 >= b.width()-2*slack) && math.Abs((x0+x1)/2-(b.x0+b.x1)/2) <= barCenter*b.width()+slack
}

// tight tells whether runs follow each other at most barGap·h apart:
// one piece of text, not cells of a table.
func (p *pageText) tight(is []int) bool {
	_, _, _, _, h := p.span(is)
	sorted := slices.Clone(is)
	slices.SortFunc(sorted, func(i, j int) int { return cmpFloat(p.runs[i].x0, p.runs[j].x0) })
	for k := 1; k < len(sorted); k++ {
		if p.runs[sorted[k]].x0-p.runs[sorted[k-1]].x1 > barGap*h {
			return false
		}
	}
	return true
}

// crowded tells whether text of the runs' baseline, other than them,
// comes within barNear of the bar's ends: the runs are part of a line
// (an underlined word), not of a fraction.
func (p *pageText) crowded(b bar, is []int) bool {
	_, _, ylo, yhi, h := p.span(is)
	y := (ylo + yhi) / 2
	for i, r := range p.runs {
		if r.line < 0 || slices.Contains(is, i) || math.Abs(r.y-y) > barBaseline*h {
			continue
		}
		if r.x1 > b.x0-barNear*h && r.x0 < b.x1+barNear*h {
			return true
		}
	}
	return false
}

// fraction writes the runs above and below a bar as "above/below" and
// tells whether it did.
func (p *pageText) fraction(b bar, above, below []int) bool {
	if !p.fits(b, above, true) && !p.fits(b, below, true) {
		return false
	}
	if !p.fits(b, above, false) || !p.fits(b, below, false) || !p.tight(above) || !p.tight(below) ||
		p.crowded(b, above) || p.crowded(b, below) {
		return false
	}
	// Lines that start at the same place but differ in length are lines
	// of text set flush left, not the centered parts of a fraction.
	ax0, ax1, _, _, h := p.span(above)
	bx0, bx1, _, _, _ := p.span(below)
	if math.Abs(ax0-bx0) < barCenter*h && math.Abs((ax1-ax0)-(bx1-bx0)) > barSlack*h {
		return false
	}
	la, sa, ea, ok1 := p.findRuns(above)
	lb, sb, eb, ok2 := p.findRuns(below)
	if !ok1 || !ok2 {
		return false
	}
	num := wrapPart(p.lines[la][sa:ea])
	den := wrapPart(p.lines[lb][sb:eb])
	frac := num + "/" + den
	_, _, _, yNum, _ := p.span(above)
	_, _, yDen, _, _ := p.span(below)
	if la == lb {
		if ea > sb && eb > sa {
			return false // the parts overlap in the text
		}
		s, e := min(sa, sb), max(ea, eb)
		if between := p.lines[la][min(ea, eb):max(sa, sb)]; strings.Trim(between, " ^_{}") != "" {
			return false
		}
		s, e = unwrapScript(p.lines[la], s, e)
		p.markUsed(above, below)
		p.edit(la, s, e, frac)
		return true
	}
	p.markUsed(above, below)
	p.edit(lb, sb, eb, "")
	p.edit(la, sa, ea, frac)
	if strings.TrimSpace(p.lines[la]) == frac {
		// The fraction stands on the line between its parts.
		if la < len(p.ys) {
			p.ys[la] = (yNum + yDen) / 2
		}
		p.joinAround(la, yDen, yNum)
	}
	return true
}

// overline writes the runs under a bar as "‾text".
func (p *pageText) overline(b bar, below []int) {
	_, _, ylo, _, h := p.span(below)
	mid := (b.y0 + b.y1) / 2
	if b.width() > barOverLen*h || mid-ylo > barOverMax*h || !p.fits(b, below, true) || !p.tight(below) {
		return
	}
	l, s, e, ok := p.findRuns(below)
	if !ok {
		return
	}
	p.markUsed(below)
	p.edit(l, s, e, "‾"+wrapPart(p.lines[l][s:e]))
}

// unwrapScript widens [s, e) over the script braces around it when the
// script has no base (a space or the line's start before it): parts of
// an inline fraction are set raised and lowered, which reads as a script.
func unwrapScript(t string, s, e int) (int, int) {
	if s >= 2 && (t[s-2:s] == "^{" || t[s-2:s] == "_{") && e < len(t) && t[e] == '}' &&
		(s == 2 || t[s-3] == ' ') {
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
		return i >= 0 && i < len(p.lines) && i < len(p.ys) && p.ys[i] > lo && p.ys[i] < hi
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
// baselines and faces.
func (p *pageText) dropEmptyLines() {
	keep := 0
	for i, t := range p.lines {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		if p.edited[i] {
			t = strings.Join(strings.Fields(t), " ")
		}
		p.lines[keep] = t
		if i < len(p.heights) && i < len(p.ys) && i < len(p.bolds) {
			p.heights[keep], p.ys[keep], p.bolds[keep] = p.heights[i], p.ys[i], p.bolds[i]
		}
		keep++
	}
	p.lines = p.lines[:keep]
	p.heights, p.ys, p.bolds = p.heights[:min(keep, len(p.heights))], p.ys[:min(keep, len(p.ys))], p.bolds[:min(keep, len(p.bolds))]
}

// wrapPart is a fraction's part or an overlined text: as it is when it
// is one token (letters, digits, primes, scripts), else in parentheses.
func wrapPart(s string) string {
	s = strings.TrimSpace(s)
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("′'^_{}.", r) {
			return "(" + s + ")"
		}
	}
	return s
}
