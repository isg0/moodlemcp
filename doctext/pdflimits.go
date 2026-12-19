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

// Big operators take their limits from the text set smaller right above
// and below them, every distance relative to the operator's font height
// h, never in points:
//
//   - An operator is a big operator's glyph (∑, ∏, ∫, ⋃, ⨁, ...): one of
//     an extension font (pfont.hang: also ⊕, ⊗, ⊙, ⊎ and ⊔, which other
//     fonts set as binary operators), else one set at least opLarge times
//     as large as the text beside it; or a named operator that TeX sets
//     with a limit below it (lim, max, sup, ...).
//   - Its home is the text it stands in: the nearest text of the line's
//     size beside it (within homeReach·h of its ends) whose baseline lies
//     where the operator's baseline does: for a glyph of an extension
//     font, homeMin·h to hangMax·h below its top (it is centered on the
//     math axis, axisHeight above the baseline, which gives its bottom),
//     else within homeTol·h of its own baseline.
//   - A limit is a row of text set at most limSize of h whose glyphs lie
//     at most limGap·h above the operator's top or below its bottom (they
//     may reach limInside·h into it: the boxes are estimates), centered
//     on it within limCenter·h (an integral's limits are moved by half
//     its slant), and with no other text on its baseline within
//     barNear·h of its ends (then it is part of a line of text). The
//     pieces of a row are at most barGap of its height apart.
//   - Drawn bars are placed first: a fraction or an overline in a limit
//     or beside the operator is one run by then.
const (
	opLarge, homeReach, homeMin, homeTol  = 1.2, 3.0, 0.5, 0.3
	limSize, limGap, limInside, limCenter = scriptSize, 0.45, 0.15, 0.3
	limReach                              = 1 + limGap
	// opMax is how much larger than the text beside it an operator of
	// another font may be set.
	opMax = 3.0
)

// bigOps are the big operators of Unicode; hangOps are the glyphs an
// extension font sets as big operators besides them.
const (
	bigOps  = "∑∏∐⨿∫∬∭∮∯∰∱∲∳⋃⋂⋁⋀⨀⨁⨂⨃⨄⨅⨆⨉⨊⨋⨌⨍⨎⨏⨐⨑⨒⨓⨔⨕⨖⨗⨘⨙⨚⨛⨜"
	hangOps = "⊕⊗⊙⊎⊔"
)

// namedOps are the operators TeX sets as words with a limit below them.
var namedOps = map[string]bool{
	"lim": true, "liminf": true, "limsup": true, "lim inf": true, "lim sup": true, "max": true, "min": true,
	"sup": true, "inf": true, "det": true, "Pr": true, "gcd": true, "argmax": true, "argmin": true,
}

// opLook is an operator's reading: its home (the run beside it, -1 for
// none: then its own line and baseline), its glyph box and its limits,
// each a stack of rows from top to bottom (nil: none).
type opLook struct {
	home int
	// y and h are the home's baseline and font height, size the height
	// of the text the limits are set smaller than.
	y, h, size   float64
	bot, top     float64
	lower, upper [][]int
}

// sideRows are an operator's scripts beside it that stand on lines of
// their own (a tall glyph's, which the line did not take as scripts):
// as limits, a stack of one row.
func (p *pageText) sideRows(i int, l *opLook) {
	op := &p.runs[i]
	h := op.h
	mid, lo, hi := op.y+axisHeight*h, op.y-limReach*h, op.y+limReach*h
	if op.hang {
		mid, lo, hi = (l.bot+l.top)/2, l.bot-limGap*h, l.top+limGap*h
	}
	for _, upper := range []bool{false, true} {
		if upper && (l.upper != nil || namedOps[op.text]) || !upper && l.lower != nil {
			continue
		}
		seed := -1
		for j := range p.runs {
			r := &p.runs[j]
			if r.used || r.line < 0 || r.line == op.line || r.h > limSize*l.size || math.Abs(r.x0-op.x1) > hangGap*h {
				continue
			}
			if upper && r.y > mid && r.y <= hi || !upper && r.y < mid && r.y >= lo {
				if seed < 0 || math.Abs(r.y-mid) < math.Abs(p.runs[seed].y-mid) {
					seed = j
				}
			}
		}
		if seed < 0 {
			continue
		}
		row := p.growRow(i, seed, nil)
		if row == nil {
			continue
		}
		if upper {
			l.upper = [][]int{row}
		} else {
			l.lower = [][]int{row}
		}
	}
}

// applyLimits writes the limits of big operators after them,
// "∑_{i=1}^{n}", and moves an operator whose limits stood on lines of
// their own into the line it stands in.
func (p *pageText) applyLimits() {
	n := len(p.runs)
	changed := false
	for i := range n {
		if r := &p.runs[i]; !r.used && r.line >= 0 && p.isOperator(i) {
			changed = p.placeLimits(i) || changed
		}
	}
	if p.joinStranded() || changed {
		p.dropEmptyLines()
	}
}

// isOperator tells whether run i may be a big operator (its size is
// checked against its home: lookOp).
func (p *pageText) isOperator(i int) bool {
	r := &p.runs[i]
	if namedOps[r.text] {
		return !p.inWord(i)
	}
	// A variation selector may follow (a display style variant).
	t := strings.TrimRightFunc(r.text, func(c rune) bool { return unicode.Is(unicode.Variation_Selector, c) })
	if len([]rune(t)) != 1 {
		return false
	}
	return strings.Contains(bigOps, t) || r.hang && strings.Contains(hangOps, t)
}

// inWord tells whether run i is part of a word in its line ("sup" of
// "superscript"): a letter right before or after it.
func (p *pageText) inWord(i int) bool {
	l, at, ok := p.locate(i)
	if !ok {
		return true
	}
	t := p.lines[l]
	before, _ := utf8.DecodeLastRuneInString(t[:at])
	after, _ := utf8.DecodeRuneInString(t[at+len(p.runs[i].text):])
	return unicode.IsLetter(before) || unicode.IsLetter(after)
}

// placeLimits reads operator i and writes it with its limits: whether
// it changed the lines.
func (p *pageText) placeLimits(i int) bool {
	l, ok := p.lookOp(i)
	if !ok || l.lower == nil && l.upper == nil {
		return false
	}
	op := &p.runs[i]
	var subs, sups []string
	parts := []int{i}
	type span struct{ line, s, e int }
	var cut []span
	for _, lim := range []struct {
		rows [][]int
		to   *[]string
		mark string
	}{{l.lower, &subs, "_{"}, {l.upper, &sups, "^{"}} {
		if lim.rows == nil {
			continue
		}
		var texts []string
		for _, row := range lim.rows {
			rl, s, e, found := p.findRuns(row)
			if !found {
				return false
			}
			texts = append(texts, strings.TrimSpace(p.flat(p.lines[rl][s:e], row)))
			s, e = scriptBraces(p.lines[rl], s, e)
			cut = append(cut, span{rl, s, e})
			parts = append(parts, row...)
		}
		*lim.to = append(*lim.to, lim.mark+strings.Join(texts, ` \\ `)+"}")
	}
	// Take the limits out of their lines (the last first: the spans stay
	// right).
	slices.SortFunc(cut, func(a, b span) int {
		if a.line != b.line {
			return a.line - b.line
		}
		return b.s - a.s
	})
	for k := 1; k < len(cut); k++ {
		if cut[k-1].line == cut[k].line && cut[k-1].s < cut[k].e {
			return false // overlapping rows
		}
	}
	for _, c := range cut {
		p.edit(c.line, c.s, c.e, "")
	}
	// The limits go after the operator and the scripts the line gave it;
	// the operator goes into its home's line unless it stands there.
	ol, oat, found := p.locate(i)
	if !found {
		return false
	}
	if l.home >= 0 && p.runs[l.home].line == ol {
		p.unscript(ol, oat+len(op.text), l.home)
	}
	// The scripts the line gave it stay, subscripts before superscripts.
	end := attached(p.lines[ol], oat+len(op.text))
	for _, g := range scriptGroups(p.lines[ol][oat+len(op.text) : end]) {
		if g[0] == '_' {
			subs = append([]string{g}, subs...)
		} else {
			sups = append([]string{g}, sups...)
		}
	}
	text := op.text + strings.Join(subs, "") + strings.Join(sups, "")
	line, at := ol, oat
	if l.home < 0 || p.runs[l.home].line == ol {
		with := text
		if end < len(p.lines[ol]) && !strings.ContainsAny(p.lines[ol][end:end+1], " ,.;:)]}") {
			with += " "
		}
		p.edit(line, oat, end, with)
	} else {
		p.edit(ol, oat, end, "")
		line = p.runs[l.home].line
		at = p.insertAt(line, text, op.x0)
	}
	x0, x1, _ := p.extent(parts)
	p.markUsed(parts)
	p.runs = append(p.runs, textRun{line: line, at: at, text: text, x0: x0, x1: x1, y: l.y, h: l.h, bot: l.bot, top: l.top})
	p.joinAround(line, min(l.bot, l.y-homeTol*l.h), max(l.top, l.y+homeTol*l.h))
	return true
}

// scriptGroups splits the script groups at the start of t ("_{a}^{b}")
// into each group.
func scriptGroups(t string) []string {
	var gs []string
	for len(t) > 1 && (t[0] == '^' || t[0] == '_') && t[1] == '{' {
		k := closeBrace(t, 1)
		if k < 0 {
			break
		}
		gs = append(gs, t[:k+1])
		t = t[k+1:]
	}
	return gs
}

// attached is where the script groups that follow byte from of a line
// end ("∫_{a}^{b}": after the last brace).
func attached(t string, from int) int {
	for _, g := range scriptGroups(t[from:]) {
		from += len(g)
	}
	return from
}

// closeBrace is the index of the brace that closes the one at open in t;
// -1 for none.
func closeBrace(t string, open int) int {
	depth := 0
	for k := open; k < len(t); k++ {
		switch t[k] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return k
			}
		}
	}
	return -1
}

// insertAt writes text into a line before the first of its runs that
// starts right of x (at its end when none does), with spaces around it,
// and gives where it now stands.
func (p *pageText) insertAt(line int, text string, x float64) int {
	at, best := len(p.lines[line]), math.Inf(1)
	for j := range p.runs {
		r := &p.runs[j]
		if r.line != line || r.used || r.x0 < x || r.x0 >= best {
			continue
		}
		if _, a, ok := p.locate(j); ok {
			at, best = a, r.x0
		}
	}
	p.edit(line, at, at, " "+text+" ")
	return at + 1
}

// joinStranded moves a glyph of an extension font that stands alone on a
// line (a big delimiter TeX centered on a display's axis) into the line
// of the text beside it whose baseline lies where the glyph's does.
func (p *pageText) joinStranded() bool {
	changed := false
	for i := range p.runs {
		r := &p.runs[i]
		if !r.hang || r.used || r.line < 0 || strings.TrimSpace(p.lines[r.line]) != r.text ||
			strings.ContainsFunc(r.text, func(c rune) bool { return unicode.Is(unicode.Co, c) }) {
			continue // (a piece of a built-up delimiter shows nothing)
		}
		home := p.homeRun(i, r.y-hangMax*r.h, r.y-homeMin*r.h, r.h)
		if home < 0 || p.runs[home].line == r.line {
			continue
		}
		l, at, ok := p.locate(i)
		if !ok {
			continue
		}
		text := r.text
		p.edit(l, at, at+len(text), "")
		r.at = p.insertAt(p.runs[home].line, text, r.x0)
		r.line = p.runs[home].line
		changed = true
	}
	return changed
}

// unscript takes the script braces from the text an operator set larger
// than its line stands in: the line read it as the operator's script
// ("∑^{x}" for "∑ x"). from is where the operator ends in the line.
func (p *pageText) unscript(line, from, home int) {
	_, at, ok := p.locate(home)
	t := p.lines[line]
	if !ok || at < from {
		return
	}
	if m := strings.TrimSpace(t[from:at]); m != "^{" && m != "_{" {
		return
	}
	open := strings.LastIndex(t[:at], "{")
	if k := closeBrace(t, open); k >= 0 {
		p.edit(line, k, k+1, "")
		p.edit(line, open-1, open+1, " ")
	}
}

// scriptBraces widens [s, e) of a line over the script braces around
// it: a limit the line read as a script of the text before it.
func scriptBraces(t string, s, e int) (int, int) {
	if s >= 2 && (t[s-2:s] == "^{" || t[s-2:s] == "_{") && e < len(t) && t[e] == '}' {
		return s - 2, e + 1
	}
	return s, e
}

// lookOp reads operator i: its home, its box and its limits. false: it
// is no operator (a glyph not set larger than the text beside it).
func (p *pageText) lookOp(i int) (opLook, bool) {
	op := &p.runs[i]
	h := op.h
	l := opLook{home: -1, y: op.y, h: h, size: h}
	named := namedOps[op.text]
	if op.hang {
		// An extension font may be set smaller than the text (scaled to
		// another family's size): the limits are smaller than the text
		// beside it. The limit nearest below the top tells where the
		// glyph ends and so where its baseline lies; else the text beside
		// it does.
		if nb := p.homeRun(i, op.y-hangMax*h, op.y+hangLow*h, h); nb >= 0 {
			l.size = max(h, p.runs[nb].h)
		}
		l.top, l.bot = op.y, op.y-h
		if l.lower = p.limitRows(i, op.y-(hangMax+limGap)*h, op.y-homeMin*h, false, l.size); l.lower != nil {
			_, l.bot = p.rowBox(l.lower[0])
			b := (l.top+l.bot)/2 - axisHeight*h
			l.home = p.homeRun(i, b-homeTol*h, b+limGap*h, l.size)
		} else if l.home = p.homeRun(i, op.y-hangMax*h, op.y-homeMin*h, l.size); l.home >= 0 {
			hr := &p.runs[l.home]
			l.bot = min(2*(hr.y+axisHeight*hr.h)-op.y, op.y-hangOut*h)
		}
		if l.home >= 0 {
			l.y, l.h = p.runs[l.home].y, p.runs[l.home].h
		}
	} else {
		// A glyph of another font stands on about its baseline; its size
		// is not known (a display variant is drawn larger at the text's
		// size), so its limits are looked for from its baseline up to
		// limReach·h above and below (an operator set larger than the text
		// beside it, by opLarge, is measured against that text).
		l.home = p.homeRun(i, op.y-homeTol*h, op.y+homeTol*h, h)
		if l.home < 0 && !named {
			if l.home = p.homeRun(i, op.y-homeTol*h, op.y+homeTol*h, h/(opMax*limSize)); l.home >= 0 && op.h < opLarge*p.runs[l.home].h {
				l.home = -1
			}
		}
		if l.home >= 0 {
			l.y, l.h, l.size = p.runs[l.home].y, p.runs[l.home].h, min(h, p.runs[l.home].h)
		}
		l.bot, l.top = op.box()
		if l.lower = p.limitRows(i, op.y-limReach*h, op.y+limInside*h, false, l.size); l.lower != nil {
			_, l.bot = p.rowBox(l.lower[0])
		}
		if !named {
			if l.upper = p.limitRows(i, op.y+homeMin*h, op.y+limReach*h, true, l.size); l.upper != nil {
				l.top, _ = p.rowBox(l.upper[len(l.upper)-1])
			}
		}
		p.sideRows(i, &l)
		return l, true
	}
	if !named {
		l.upper = p.limitRows(i, l.top-limInside*h, l.top+limGap*h, true, l.size)
	}
	p.sideRows(i, &l)
	return l, true
}

// homeRun is the run larger than the limits of text of height size
// nearest beside operator i whose baseline lies between lo and hi: -1
// for none.
func (p *pageText) homeRun(i int, lo, hi, size float64) int {
	op := &p.runs[i]
	h := op.h
	home, best := -1, math.Inf(1)
	for j := range p.runs {
		r := &p.runs[j]
		if j == i || r.used || r.hang || r.line < 0 || r.h <= limSize*size || r.y < lo || r.y > hi {
			continue
		}
		if d := math.Max(r.x0-op.x1, op.x0-r.x1); d >= -limInside*h && d <= homeReach*h && d < best {
			home, best = j, d
		}
	}
	return home
}

// rowBox is the glyph extent of a row of runs.
func (p *pageText) rowBox(row []int) (bot, top float64) {
	bot, top = math.Inf(1), math.Inf(-1)
	for _, j := range row {
		b, t := p.runs[j].box()
		bot, top = min(bot, b), max(top, t)
	}
	return bot, top
}

// limitRows finds the limits above (upper) or below operator i: the row
// whose nearest glyph edge lies between lo and hi, and the rows stacked
// on it away from the operator (TeX's \substack), from top to bottom.
func (p *pageText) limitRows(i int, lo, hi float64, upper bool, size float64) [][]int {
	if p.hasScript(i, upper) {
		return nil
	}
	var rows [][]int
	for len(rows) < maxLimitRows {
		row := p.limitRow(i, lo, hi, upper, size, rows)
		if row == nil {
			break
		}
		rows = append(rows, row)
		bot, top := p.rowBox(row)
		_, _, rh := p.extent(row)
		if upper {
			lo, hi = top-limInside*rh, top+limGap*rh
		} else {
			lo, hi = bot-limGap*rh, bot+limInside*rh
		}
	}
	if upper {
		slices.Reverse(rows)
	}
	return rows
}

// maxLimitRows bounds the rows of one limit.
const maxLimitRows = 4

// limitRow finds the row nearest above (upper) or below an operator whose
// nearest glyph edge lies between lo and hi, centered on it and on no
// line of text and set smaller than text of height size; taken are the
// rows found before. nil for none.
func (p *pageText) limitRow(i int, lo, hi float64, upper bool, size float64, taken [][]int) []int {
	op := &p.runs[i]
	h := op.h
	reach := homeReach * h
	in := p.scriptsOf(i)
	for _, row := range taken {
		for _, j := range row {
			in[j] = true
		}
	}
	seed, seedEdge := -1, 0.0
	for j := range p.runs {
		r := &p.runs[j]
		if j == i || in[j] || r.used || r.line < 0 || r.h > limSize*size || r.x1 < op.x0-reach || r.x0 > op.x1+reach {
			continue
		}
		bot, top := r.box()
		edge := top
		if upper {
			edge = bot
		}
		if edge < lo || edge > hi || min(r.x1, op.x1)-max(r.x0, op.x0) <= 0 {
			continue
		}
		if seed < 0 || upper && edge < seedEdge || !upper && edge > seedEdge {
			seed, seedEdge = j, edge
		}
	}
	if seed < 0 {
		return nil
	}
	row := p.growRow(i, seed, in)
	if row == nil {
		return nil
	}
	x0, x1, _ := p.extent(row)
	if math.Abs((x0+x1)/2-(op.x0+op.x1)/2) > limCenter*h {
		return nil
	}
	return row
}

// hasScript tells whether the line gave operator i a superscript (sup)
// or a subscript beside it: that is the limit there, text further off is
// none (the limit of an operator on the next line).
func (p *pageText) hasScript(i int, sup bool) bool {
	l, at, ok := p.locate(i)
	if !ok {
		return false
	}
	mark := byte('_')
	if sup {
		mark = '^'
	}
	for _, g := range scriptGroups(p.lines[l][at+len(p.runs[i].text):]) {
		if g[0] == mark {
			return true
		}
	}
	return false
}

// scriptsOf are the runs the line took as scripts of operator i (in the
// script groups right after it): scripts beside it, no limits.
func (p *pageText) scriptsOf(i int) map[int]bool {
	in := map[int]bool{}
	l, at, ok := p.locate(i)
	if !ok {
		return in
	}
	from := at + len(p.runs[i].text)
	end := attached(p.lines[l], from)
	for j := range p.runs {
		if r := &p.runs[j]; r.line == l && r.at >= from && r.at < end {
			in[j] = true
		}
	}
	return in
}

// growRow is the row of seed: the runs near operator i on its baseline
// or scripts of them, at most barGap of its height apart (not those in
// taken), sorted; nil when other text on its baseline comes within
// barNear of its height of its ends (it is part of a line of text).
func (p *pageText) growRow(i, seed int, taken map[int]bool) []int {
	op := &p.runs[i]
	reach := homeReach * op.h
	in := map[int]bool{seed: true}
	row := []int{seed}
	var pool []int
	sh := p.runs[seed].h
	others := p.neighborOps(i)
	for j := range p.runs {
		r := &p.runs[j]
		if j != i && j != seed && !taken[j] && !r.used && r.line >= 0 && r.h <= sh/scriptSize && r.x1 >= op.x0-reach && r.x0 <= op.x1+reach &&
			!p.nearerOther(i, j, others) {
			pool = append(pool, j)
		}
	}
	for grew := true; grew; {
		grew = false
		x0, x1, rh := p.extent(row)
		for _, j := range pool {
			if in[j] {
				continue
			}
			r := &p.runs[j]
			if r.x0 > x1+barGap*rh || r.x1 < x0-barGap*rh {
				continue
			}
			for _, k := range row {
				if o := &p.runs[k]; math.Abs(r.y-o.y) <= barBaseline*o.h || scriptOf(r, o) || scriptOf(o, r) {
					in[j], grew = true, true
					row = append(row, j)
					break
				}
			}
		}
	}
	x0, x1, rh := p.extent(row)
	y := p.runs[seed].y
	for j := range p.runs {
		r := &p.runs[j]
		// (A hanging glyph's y is its top, no baseline: a big delimiter
		// beside a limit leaves it one, and its scripts were placed as it
		// was shown.)
		if j == i || in[j] || r.used || r.line < 0 || r.hang || p.nearerOther(i, j, others) {
			continue
		}
		if math.Abs(r.y-y) <= barBaseline*rh && r.x1 > x0-barNear*rh && r.x0 < x1+barNear*rh {
			return nil
		}
		// A script of other text, after it, is no limit ("cm^{3}").
		for _, k := range row {
			if o := &p.runs[k]; o.x0 > r.x0 && scriptOf(o, r) {
				return nil
			}
		}
	}
	slices.Sort(row)
	return row
}

// neighborOps are the other operators in operator i's line, not yet
// given their limits.
func (p *pageText) neighborOps(i int) []int {
	op := &p.runs[i]
	var ks []int
	for k := range p.runs {
		if r := &p.runs[k]; k != i && !r.used && r.line >= 0 && math.Abs(r.y-op.y) <= homeTol*op.h && p.isOperator(k) {
			ks = append(ks, k)
		}
	}
	return ks
}

// nearerOther tells whether run j is centered nearer to one of the
// operators others than to operator i: a limit of that operator, which
// may stand a thin space from i's limits on their baseline.
func (p *pageText) nearerOther(i, j int, others []int) bool {
	c := func(r *textRun) float64 { return (r.x0 + r.x1) / 2 }
	cj := c(&p.runs[j])
	d := math.Abs(cj - c(&p.runs[i]))
	for _, k := range others {
		if math.Abs(cj-c(&p.runs[k])) < d {
			return true
		}
	}
	return false
}
