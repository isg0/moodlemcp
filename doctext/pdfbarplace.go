// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Drawn bars are placed by the glyphs around them, every distance
// relative to the font size h of the text concerned, never in points:
//
//   - A bar is at most barThick·h thick, at least barMinLen·h long and at
//     most barFracLen·h (a fraction) or barOverLen·h (an overline) long.
//   - Up to barStrike·h above a baseline a bar crosses its glyphs (a
//     strike); up to barUnder·h below it, it underlines them, unless the
//     line beside the bar has its baseline barAxisLo·h to barAxisHi·h
//     below the bar (within barHome·h of its ends): then the bar sits on
//     that line's math axis, and the smaller text just above it is a
//     numerator, not an underlined word.
//   - The glyphs' boxes are estimated from their characters (runBox); a
//     bar may reach barInside·h into a box (the estimate's error).
//   - A fraction's parts lie at most barFracGap·h from the bar; the
//     glyph tops under an overline at most barOverGap·h (about an
//     x-height).
//   - A part reaches past the bar's ends by at most barSlack·h, is
//     centered on it within barCenter of its length (plus barSlack·h), and
//     the wider part spans it but for barSlack·h at each end: a fraction
//     bar or an overline is as long as its text, while a table's rule
//     reaches past its cells by their padding. The pieces of a part are at
//     most barGap·h apart, and a fraction's part has no text on its own
//     baseline (within barBaseline·h) within barNear·h of the bar's ends
//     (then it is a line of text).
//   - Bars are placed innermost first: a bar waits while another bar lies
//     between it and its text; of two bars that could take the same text
//     the shorter goes first, and of two as long (within barTie·h) an
//     overline goes before a fraction (TeX draws an overline over a
//     fraction longer than the fraction's bar). A placed fraction or
//     overline is one run from then on, so an outer bar takes it whole.
//   - A bar over text that is neither (text covers barCover of it, but it
//     reaches into a word, or the text cannot be found) leaves barMarker
//     before that text instead of vanishing.
const (
	barThick, barMinLen, barFracLen, barOverLen = 0.2, 0.3, 40, 15
	barStrike, barUnder                         = 0.35, 0.25
	barAxisLo, barAxisHi, barHome               = 0.1, 0.5, 2.0
	barInside, barFracGap, barOverGap           = 0.15, 0.6, 0.5
	barSlack, barCenter, barGap, barNear        = 0.3, 0.05, 0.6, 0.5
	barTie, barCover, barBaseline               = 0.05, 0.8, 0.3
	// barReach is how far (in the page's largest font heights) text may
	// lie from a bar to matter to it.
	barReach = 3.0
	// maxBarCandidates bounds the bars a page places; a page with more
	// short bars is a drawing.
	maxBarCandidates = 1000
)

// barMarker stands where a drawn bar over text could be read neither as
// a fraction bar nor as an overline.
const barMarker = "⟨bar?⟩"

// glyphExtent is how far a character's glyph usually reaches above and
// below the baseline, in font heights.
func glyphExtent(r rune) (up, down float64) {
	switch {
	case unicode.IsSpace(r):
		return 0, 0
	case strings.ContainsRune("()[]{}|‖⟨⟩⌈⌉⌊⌋", r):
		return 0.75, 0.25
	case strings.ContainsRune("gpqyβγζημξρφχψ", r):
		return 0.45, 0.22
	case r == 'j':
		return 0.67, 0.22
	case strings.ContainsRune("acemnorsuvwxzıαεικνοπστυω", r):
		return 0.45, 0
	case strings.ContainsRune(",;", r):
		return 0.1, 0.2
	case strings.ContainsRune(".·", r):
		return 0.1, 0
	case strings.ContainsRune("=+−-<>≤≥×∼≈≠÷±∓", r):
		return 0.6, 0.1
	}
	return 0.7, 0
}

// box is a run's glyph extent: bottom and top on the page.
func (r *textRun) box() (bot, top float64) {
	if r.top > r.bot {
		return r.bot, r.top
	}
	if r.hang {
		// Shown at its top; a text-size operator reaches about a font
		// height below (limits read the size from the line: opBox).
		return r.y - r.h, r.y
	}
	up, down := 0.0, 0.0
	for _, c := range r.text {
		u, d := glyphExtent(c)
		up, down = max(up, u), max(down, d)
	}
	return r.y - down*r.h, r.y + up*r.h
}

// barKind is what a bar is to the text around it.
type barKind int

const (
	// barNone: no text it belongs to, or a drawing (an underline, a
	// strike, a rule).
	barNone barKind = iota
	// barDoubt: over text, but neither a fraction bar nor an overline.
	barDoubt
	barOverline
	barFraction
)

// barLook is a bar's reading: its kind, the runs of the rows above and
// below it (indices into p.runs), the nearest glyph edge of each row and
// the largest font height of the text.
type barLook struct {
	kind         barKind
	above, below []int
	aEdge, bEdge float64
	h            float64
}

// barCand is a bar to place: the runs near it, its reading and whether
// that must be read again (the runs near it changed).
type barCand struct {
	b     bar
	near  []int
	look  barLook
	dirty bool
	done  bool
}

// applyBars writes the drawn fraction bars and overlines into the lines:
// "a/b" ("(a + 1)/b" for more than one word) for text above and below a
// short bar, "‾A" ("‾(A ∪ B)") for text under a short bar with no
// numerator above it, innermost first ("‾(‾M)", "(a/b)/c", "‾(a/b)").
// Bars of tables and boxes (that meet another bar at an end), long
// rules, underlines (just below text) and strikes (through it) change
// nothing; a bar over text that is neither leaves barMarker there.
func (p *pageText) applyBars() {
	if len(p.bars) == 0 || len(p.runs) == 0 {
		return
	}
	maxH := 0.0
	for _, r := range p.runs {
		maxH = max(maxH, r.h)
	}
	var cs []*barCand
	for _, b := range p.bars {
		if b.horizontal() && b.height() <= barThick*maxH && b.width() <= barFracLen*maxH && !p.joined(b) {
			cs = append(cs, &barCand{b: b, dirty: true})
		}
	}
	if len(cs) == 0 || len(cs) > maxBarCandidates {
		return
	}
	bs := make([]bar, len(cs))
	for i, c := range cs {
		bs[i] = c.b
	}
	for _, c := range cs {
		p.splitUnder(c.b)
	}
	reach := barReach * maxH
	for _, c := range cs {
		for i := range p.runs {
			if p.inReach(c.b, i, reach) {
				c.near = append(c.near, i)
			}
		}
	}
	for {
		for _, c := range cs {
			if !c.done && c.dirty {
				c.look, c.dirty = p.look(c.b, c.near, bs), false
			}
		}
		var best *barCand
		for _, c := range cs {
			if c.done || c.look.kind < barOverline || p.blocked(c, cs) {
				continue
			}
			if best == nil || before(c, best) {
				best = c
			}
		}
		if best == nil {
			break
		}
		best.done = true
		g, ok := p.placeBar(best)
		if !ok {
			best.look.kind = barDoubt
			best.done = false
			continue
		}
		for _, c := range cs {
			if !c.done && p.inReach(c.b, g, reach) {
				c.near = append(c.near, g)
				c.dirty = true
			}
		}
	}
	for _, c := range cs {
		if !c.done && c.look.kind != barNone {
			p.mark(c)
		}
	}
	p.dropEmptyLines()
}

// inReach tells whether run i lies within reach of a bar.
func (p *pageText) inReach(b bar, i int, reach float64) bool {
	r := &p.runs[i]
	bot, top := r.box()
	return r.x1 > b.x0-reach && r.x0 < b.x1+reach && top > b.y0-reach && bot < b.y1+reach
}

// before tells whether bar a goes before bar b: the shorter first, and
// of two as long an overline before a fraction.
func before(a, b *barCand) bool {
	h := max(a.look.h, b.look.h)
	if d := a.b.width() - b.b.width(); math.Abs(d) > barTie*h {
		return d < 0
	}
	return a.look.kind == barOverline && b.look.kind == barFraction
}

// blocked tells whether another bar still to place lies between a bar
// and the text it would take (an inner overline, a part's own bar).
func (p *pageText) blocked(c *barCand, cs []*barCand) bool {
	b, l := c.b, c.look
	mid := (b.y0 + b.y1) / 2
	for _, o := range cs {
		if o == c || o.done || o.look.kind == barNone {
			continue
		}
		if ov := min(o.b.x1, b.x1) - max(o.b.x0, b.x0); ov < 0.5*min(o.b.width(), b.width()) {
			continue
		}
		om := (o.b.y0 + o.b.y1) / 2
		// (No bar lies between a fraction's bar and its numerator: look
		// reads such a bar as an overline.)
		if om < mid && om > l.bEdge-barInside*l.h {
			return true
		}
	}
	return false
}

// look reads a bar by the runs near it.
func (p *pageText) look(b bar, near []int, bars []bar) barLook {
	mid := (b.y0 + b.y1) / 2
	bw := b.width()
	type cand struct {
		i   int
		gap float64
	}
	var as, bs []cand
	under, gapU := false, math.Inf(1)
	for _, i := range near {
		r := &p.runs[i]
		if r.used || r.line < 0 || r.x1 <= r.x0 {
			continue
		}
		if ov := min(r.x1, b.x1) - max(r.x0, b.x0); ov < 0.5*min(r.x1-r.x0, bw) {
			continue
		}
		bot, top := r.box()
		d := mid - r.y
		switch {
		case d >= 0 && d < barStrike*r.h:
			return barLook{} // through the glyphs: a strike
		case d >= 0:
			if b.y0-top < -barInside*r.h {
				return barLook{} // through the glyphs' upper part
			}
			bs = append(bs, cand{i, b.y0 - top})
		case bot-b.y1 < -barInside*r.h:
			return barLook{} // through descenders
		default:
			// Just below the glyphs a bar underlines them, unless it sits
			// on the math axis of the line beside it, the text above and
			// below makes a fraction (a nested one has no line beside
			// it) or the text below is nearer.
			if -d < barUnder*r.h && !p.home(b, r.h, near) {
				under, gapU = true, min(gapU, bot-b.y1)
			}
			as = append(as, cand{i, bot - b.y1})
		}
	}
	row := func(cs []cand, under bool) (is []int, gap, edge, h float64) {
		if len(cs) == 0 {
			return nil, 0, 0, 0
		}
		n := slices.MinFunc(cs, func(a, b cand) int { return cmpFloat(a.gap, b.gap) })
		nb, nt := p.runs[n.i].box()
		// The row: the nearest run and the runs whose boxes overlap
		// those of the row's (the rest of its line) or that are scripts
		// of them or their bases.
		in := map[int]bool{n.i: true}
		is, h = []int{n.i}, p.runs[n.i].h
		for grew := true; grew; {
			grew = false
			for _, c := range cs {
				if in[c.i] {
					continue
				}
				r := &p.runs[c.i]
				for _, j := range is {
					if o := &p.runs[j]; overlaps(r, o) || scriptOf(r, o) || scriptOf(o, r) {
						in[c.i], grew = true, true
						is = append(is, c.i)
						h = max(h, r.h)
						break
					}
				}
			}
		}
		edge = nb
		if under {
			edge = nt
		}
		return is, n.gap, edge, h
	}
	above, gapA, aEdge, hA := row(as, false)
	below, gapB, bEdge, hB := row(bs, true)
	l := barLook{above: above, below: below, aEdge: aEdge, bEdge: bEdge, h: max(hA, hB)}
	if l.h == 0 || b.height() > barThick*l.h || bw < barMinLen*l.h {
		return barLook{}
	}
	// No bar lies between a fraction's bar and its numerator; one that
	// does is the bar nearer to it, and this one is an overline of the
	// text below.
	fracA := len(above) > 0 && gapA <= barFracGap*hA && bw <= barFracLen*hA && !barBetween(b, aEdge, bars)
	fracB := len(below) > 0 && gapB <= barFracGap*hB && bw <= barFracLen*hB
	overB := len(below) > 0 && gapB <= barOverGap*hB && bw <= barOverLen*hB
	switch {
	case fracA && fracB && p.isFraction(b, above, below):
		l.kind = barFraction
	case under && !(overB && gapB < gapU):
		// An underline, unless the text below is nearer to the bar
		// than that above: an overline at tight leading.
		return barLook{}
	case overB && p.fits(b, below, true) && p.tight(below) && (!fracA || p.crowded(b, above) || !p.fits(b, above, false)):
		// Text above that is part of a longer line, or reaches past
		// the bar, is the line before (at the usual leading its glyphs
		// come close above an overline), not a numerator.
		l.kind = barOverline
	case overB && p.cover(b, below) >= barCover:
		l.kind = barDoubt
	case fracA && fracB && max(p.cover(b, above), p.cover(b, below)) >= barCover && min(p.cover(b, above), p.cover(b, below)) >= 1-barCover:
		l.kind = barDoubt
	}
	return l
}

// overlaps tells whether the glyph boxes of two runs overlap by more
// than a tenth of the smaller one's font height.
func overlaps(r, o *textRun) bool {
	rb, rt := r.box()
	ob, ot := o.box()
	return min(rt, ot)-max(rb, ob) > 0.1*min(r.h, o.h)
}

// scriptOf tells whether run r is a script of run o: smaller, beside it
// (within scriptGap of o's height, overlapping it at most by as much),
// and raised with its baseline inside o's box or lowered with its top
// inside it.
func scriptOf(r, o *textRun) bool {
	if r.h > scriptSize*o.h || r.x0 > o.x1+scriptGap*o.h || r.x1 < o.x0-scriptGap*o.h ||
		min(r.x1, o.x1)-max(r.x0, o.x0) > scriptGap*o.h {
		return false
	}
	ob, ot := o.box()
	_, rt := r.box()
	return r.y > ob && r.y < ot || rt > ob && rt < ot
}

// barBetween tells whether one of bars lies over or under b (along at
// least half of the shorter) between b and the height y.
func barBetween(b bar, y float64, bars []bar) bool {
	mid := (b.y0 + b.y1) / 2
	for _, o := range bars {
		om := (o.y0 + o.y1) / 2
		if o == b || om <= min(mid, y) || om >= max(mid, y) {
			continue
		}
		if min(o.x1, b.x1)-max(o.x0, b.x0) >= 0.5*min(o.width(), b.width()) {
			return true
		}
	}
	return false
}

// home tells whether a line of text in a font of at least height h
// stands beside a bar with its baseline barAxisLo to barAxisHi of its
// height below it: the bar is on that line's math axis.
func (p *pageText) home(b bar, h float64, near []int) bool {
	mid := (b.y0 + b.y1) / 2
	for _, i := range near {
		r := &p.runs[i]
		if r.used || r.hang || r.line < 0 || r.h < h || r.x1 > b.x0 && r.x0 < b.x1 {
			continue
		}
		if math.Max(b.x0-r.x1, r.x0-b.x1) > barHome*r.h {
			continue
		}
		if d := mid - r.y; d >= barAxisLo*r.h && d <= barAxisHi*r.h {
			return true
		}
	}
	return false
}

// isFraction tells whether runs above and below a bar are its parts:
// each on one row within the bar's reach and centered on it, the wider
// spanning it, both of one piece, neither part of a longer line of text,
// and not two lines set flush left.
func (p *pageText) isFraction(b bar, above, below []int) bool {
	if !p.fits(b, above, false) || !p.fits(b, below, false) || !p.fits(b, above, true) && !p.fits(b, below, true) {
		return false
	}
	if !p.tight(above) || !p.tight(below) || p.crowded(b, above) || p.crowded(b, below) {
		return false
	}
	ax0, ax1, h := p.extent(above)
	bx0, bx1, _ := p.extent(below)
	return math.Abs(ax0-bx0) >= barCenter*h || math.Abs((ax1-ax0)-(bx1-bx0)) <= barSlack*h
}

// extent is the left and right end of runs and their largest font
// height.
func (p *pageText) extent(is []int) (x0, x1, h float64) {
	x0, x1 = math.Inf(1), math.Inf(-1)
	for _, i := range is {
		r := &p.runs[i]
		x0, x1, h = min(x0, r.x0), max(x1, r.x1), max(h, r.h)
	}
	return x0, x1, h
}

// cover is the part of a bar's length that runs lie under or over.
func (p *pageText) cover(b bar, is []int) float64 {
	sum := 0.0
	for _, i := range is {
		r := &p.runs[i]
		sum += max(0, min(r.x1, b.x1)-max(r.x0, b.x0))
	}
	return sum / b.width()
}

// fits tells whether runs lie within a bar's reach and centered on it;
// spanning: they also span it (but for its ends).
func (p *pageText) fits(b bar, is []int, spanning bool) bool {
	x0, x1, h := p.extent(is)
	slack := barSlack * h
	return x0 >= b.x0-slack && x1 <= b.x1+slack &&
		(!spanning || x1-x0 >= b.width()-2*slack) && math.Abs((x0+x1)/2-(b.x0+b.x1)/2) <= barCenter*b.width()+slack
}

// tight tells whether runs follow each other at most barGap·h apart:
// one piece of text, not cells of a table.
func (p *pageText) tight(is []int) bool {
	_, _, h := p.extent(is)
	sorted := slices.Clone(is)
	slices.SortFunc(sorted, func(i, j int) int { return cmpFloat(p.runs[i].x0, p.runs[j].x0) })
	for k := 1; k < len(sorted); k++ {
		if p.runs[sorted[k]].x0-p.runs[sorted[k-1]].x1 > barGap*h {
			return false
		}
	}
	return true
}

// crowded tells whether other text on the baseline of the runs' row
// (within barBaseline·h) comes within barNear·h of the bar's ends: the
// runs are part of a line of text (the line above an overline, an
// underlined word), not a fraction's part.
func (p *pageText) crowded(b bar, is []int) bool {
	_, _, h := p.extent(is)
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, i := range is {
		if r := &p.runs[i]; r.h > scriptSize*h {
			lo, hi = min(lo, r.y), max(hi, r.y)
		}
	}
	for i := range p.runs {
		r := &p.runs[i]
		if r.used || r.hang || r.line < 0 || slices.Contains(is, i) || r.x1 <= b.x0-barNear*h || r.x0 >= b.x1+barNear*h {
			continue
		}
		// Text a script step or more larger than the runs is the line
		// a small fraction stands in (e^{n/m} in running text).
		if r.h*scriptSize <= h && r.y >= lo-barBaseline*h && r.y <= hi+barBaseline*h {
			return true
		}
	}
	return false
}

// placeBar writes a bar's fraction or overline into the lines and adds it
// as a run of its own (the group an outer bar takes whole): that run's
// index, and whether it did.
func (p *pageText) placeBar(c *barCand) (int, bool) {
	if c.look.kind == barFraction {
		return p.fraction(c.b, c.look.above, c.look.below)
	}
	return p.overline(c.b, c.look.below)
}

// group adds the run of a placed fraction or overline: its text at its
// offset in line, over the parts' extent and the bar.
func (p *pageText) group(b bar, line, at int, text string, parts []int, y float64) int {
	x0, x1, h := p.extent(parts)
	bot, top := b.y0, b.y1
	for _, i := range parts {
		pb, pt := p.runs[i].box()
		bot, top = min(bot, pb), max(top, pt)
	}
	p.runs = append(p.runs, textRun{line: line, at: at, text: text, x0: min(x0, b.x0), x1: max(x1, b.x1), y: y, h: h,
		bot: bot, top: top})
	return len(p.runs) - 1
}

// fraction writes the runs above and below a bar as "above/below".
func (p *pageText) fraction(b bar, above, below []int) (int, bool) {
	la, sa, ea, ok1 := p.findRuns(above)
	lb, sb, eb, ok2 := p.findRuns(below)
	if !ok1 || !ok2 {
		return 0, false
	}
	frac := wrapPart(p.flat(p.lines[la][sa:ea], above)) + "/" + wrapPart(p.flat(p.lines[lb][sb:eb], below))
	parts := append(slices.Clone(above), below...)
	_, _, h := p.extent(parts)
	y := (b.y0+b.y1)/2 - barUnder*h
	yNum, yDen := math.Inf(-1), math.Inf(1)
	for _, i := range above {
		yNum = max(yNum, p.runs[i].y)
	}
	for _, i := range below {
		yDen = min(yDen, p.runs[i].y)
	}
	if la == lb {
		if ea > sb && eb > sa {
			return 0, false // the parts overlap in the text
		}
		s, e := min(sa, sb), max(ea, eb)
		if between := p.lines[la][min(ea, eb):max(sa, sb)]; strings.Trim(between, " ^_{}") != "" {
			return 0, false
		}
		s, e = unwrapScript(p.lines[la], s, e)
		// A script brace opened between the parts closes after them.
		t := p.lines[la]
		if strings.Count(t[s:e], "{") > strings.Count(t[s:e], "}") && e < len(t) && t[e] == '}' {
			e++
		}
		p.markUsed(above, below)
		p.edit(la, s, e, frac)
		return p.group(b, la, s, frac, parts, y), true
	}
	p.markUsed(above, below)
	p.edit(lb, sb, eb, "")
	p.edit(la, sa, ea, frac)
	g := p.group(b, la, sa, frac, parts, y)
	if strings.TrimSpace(p.lines[la]) == frac {
		// The fraction stands on the line between its parts.
		if la < len(p.ys) {
			p.ys[la] = (yNum + yDen) / 2
		}
		p.joinAround(la, yDen, yNum)
	}
	return g, true
}

// overline writes the runs under a bar as "‾text".
func (p *pageText) overline(b bar, below []int) (int, bool) {
	l, s, e, ok := p.findRuns(below)
	if !ok {
		return 0, false
	}
	sign := "‾"
	root := p.radical(b)
	rl, at, found := 0, 0, false
	if root >= 0 {
		rl, at, found = p.locate(root)
	}
	if found {
		sign = "√" // the bar is a root's vinculum: "√(x + 1)"
	}
	part := wrapPart(p.lines[l][s:e])
	// Text right after it closes up: "√(3)i", not "√3i" (a root of 3i).
	if next, _ := utf8.DecodeRuneInString(p.lines[l][e:]); (unicode.IsLetter(next) || unicode.IsDigit(next)) && !enclosed(part) {
		part = "(" + part + ")"
	}
	text := sign + part
	y := 0.0
	_, _, h := p.extent(below)
	for _, i := range below {
		if p.runs[i].h == h {
			y = p.runs[i].y
		}
	}
	p.markUsed(below)
	p.edit(l, s, e, text)
	g := p.group(b, l, s, text, below, y)
	if found {
		if rl == l && at > s {
			at += len(text) - (e - s)
		}
		p.markUsed([]int{root})
		p.edit(rl, at, at+len("√"), "")
	}
	return g, true
}

// flat is the text of a fraction's part without the script braces the
// line gave it when all of its runs share one baseline and size: set
// raised or lowered as a whole, an inline fraction's part reads as a
// script of the line ("n^{!}" for a numerator "n!").
func (p *pageText) flat(t string, is []int) string {
	r0 := &p.runs[is[0]]
	for _, i := range is {
		if r := &p.runs[i]; math.Abs(r.y-r0.y) > 0.1*r0.h || math.Abs(r.h-r0.h) > 0.05*r0.h {
			return t
		}
	}
	var b strings.Builder
	var open []bool // per open brace: whether it opened a script
	for i := 0; i < len(t); i++ {
		switch {
		case (t[i] == '^' || t[i] == '_') && i+1 < len(t) && t[i+1] == '{':
			open = append(open, true)
			i++
		case t[i] == '{':
			open = append(open, false)
			b.WriteByte(t[i])
		case t[i] == '}' && len(open) > 0:
			if !open[len(open)-1] {
				b.WriteByte(t[i])
			}
			open = open[:len(open)-1]
		default:
			b.WriteByte(t[i])
		}
	}
	return b.String()
}

// barSplit is how near, in font heights, a bar's end must come to where
// a glyph ends to split the run there: TeX's rules end at glyph edges.
const barSplit = 0.15

// splitUnder splits the runs just below bar b that one of its ends lies
// inside, where a glyph ends: TeX shows "3i" of "√3 i" as one string
// when the vinculum's rule comes after it, and the bar lies over the "3".
func (p *pageText) splitUnder(b bar) {
	for i := 0; i < len(p.runs); i++ { //nolint:intrange // the pieces split off are looked at too
		if r := &p.runs[i]; r.cuts == nil || r.used || r.hang || r.line < 0 {
			continue
		}
		r := &p.runs[i]
		_, top := r.box()
		if gap := b.y0 - top; gap < -barInside*r.h || gap > barOverGap*r.h || b.y0-r.y < barStrike*r.h {
			continue
		}
		slack := barSplit * r.h
		for _, x := range []float64{b.x0, b.x1} {
			if x > r.x0+slack && x < r.x1-slack {
				p.splitRun(i, x, slack)
				r = &p.runs[i]
			}
		}
	}
}

// radical is the run of a lone radical sign whose glyph ends where a
// bar starts and reaches up to it (TeX sets the sign's baseline at the
// bar, other fonts about a capital's height below it): the bar is that
// root's vinculum. -1 for none.
func (p *pageText) radical(b bar) int {
	mid := (b.y0 + b.y1) / 2
	for i := range p.runs {
		r := &p.runs[i]
		if r.used || r.line < 0 || r.text != "√" || math.Abs(r.x1-b.x0) > barSlack*r.h {
			continue
		}
		if mid >= r.y-0.5*r.h && mid <= r.y+1.2*r.h {
			return i
		}
	}
	return -1
}

// mark leaves barMarker before the text a bar lies over.
func (p *pageText) mark(c *barCand) {
	first := c.look.below[0] // a bar left to mark has text below
	for _, i := range c.look.below {
		if p.runs[i].x0 < p.runs[first].x0 {
			first = i
		}
	}
	if l, at, ok := p.locate(first); ok {
		p.edit(l, at, at, barMarker)
	}
}
