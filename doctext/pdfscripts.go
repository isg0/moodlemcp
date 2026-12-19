// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Scripts: text set smaller (at most scriptSize of the height of the
// text it follows) and raised by scriptMin to scriptMax of that height,
// or lowered by scriptMin to subMax, is a superscript or a subscript of
// it when it starts right after it (at most scriptGap of the height
// away, or overlapping by a little); text at most smallScript of the
// height (a script size, not a smaller face) needs to be moved by only
// smallScriptMin (TeX lowers a lone subscript by 0.15 em of the symbol
// font, which a smaller face of the text sets closer still). Each open script measures the next
// one against its own baseline and height, so scripts nest ("2^{n^{2}}",
// "a_{i_{j}}"); text that starts where the last script started (within
// hangGap: an integral's slant moves its subscript left) is the other
// script of the same base ("x_{i}^{2}"). Deeper
// lowered text lies below the line (a caption under a table cell), and
// a run of several words over maxScriptRunes characters is plain text
// set smaller.
const (
	scriptSize, scriptMin, scriptMax, subMax = 0.85, 0.12, 0.75, 0.45
	scriptGap                                = 0.3
	smallScript, smallScriptMin              = 0.75, 0.08
	maxScriptRunes                           = 4
)

// A glyph of a math extension font (pfont.hang) is shown at its top and
// hangs below: TeX centers a big operator or delimiter on the math axis,
// about axisHeight of the text's height above the baseline, so its top
// lies up to hangMax of its height above the baseline (a display
// integral 1.4, the biggest delimiters 1.7). Such a glyph goes on the
// line when its top lies from hangLow below to hangMax above the
// baseline. Its scripts start within hangGap of its height after it (an
// integral's italic correction moves the superscript right), the
// superscript in its upper half, the subscript in its lower half and up
// to hangOut below; while the baseline is not known, the superscript is
// the script within hangSup of the top.
const (
	axisHeight, hangMax, hangLow = 0.25, 2.0, 0.1
	hangGap, hangOut, hangSup    = 0.6, 0.5, 0.6
)

// scriptLevel is an open superscript or subscript: its text's baseline
// and font height, where its "^{" or "_{" starts in the current line,
// where its text starts on the page, and, for a subscript that shares
// its base with the superscript before it, where that superscript's
// "^{" starts (-1: none).
type scriptLevel struct {
	y, h    float64
	sup     bool
	open    int
	x0      float64
	sibling int
	// base is the last character before the script.
	base rune
}

// hangGlyph is a glyph of an extension font that scripts may follow: the
// script level it stands in, where it ends, its top and bottom on the
// page (bot is NaN while the line's baseline is not known) and its font
// height.
type hangGlyph struct {
	level        int
	x1, top, bot float64
	h            float64
	// opens: an opening delimiter, which takes no scripts.
	opens bool
}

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

// startLine begins a line at baseline y in a font of height h; hang: a
// glyph of an extension font begins it, shown at its top y.
func (p *pageText) startLine(y, h float64, hang bool) {
	p.y, p.lineH, p.hung, p.hangBase = y, h, hang, nil
	p.levels = p.levels[:0]
	if hang {
		p.pendHang = &hangGlyph{top: y, bot: math.NaN(), h: h}
	}
}

// place decides where the text about to be shown goes: a new line (the
// baseline moved by more than about half a line), a superscript or
// subscript (smaller and a little raised or lowered), back from one, a
// word gap after a move, or nothing.
func (p *pageText) place() {
	h := p.fontHeight()
	d := p.onPage(p.tm)
	x, y := d[4], d[5]
	moved := p.moved
	p.moved = false
	p.pendHang = nil
	if !p.have {
		p.have = true
		p.startLine(y, h, p.hang)
		return
	}
	switch {
	case p.hang:
		if !p.placeHang(y, h) {
			return
		}
	default:
		if pushed, in := p.scripts(x, y, h); pushed {
			return
		} else if !in {
			if p.hangScript(x, y, h) {
				return
			}
			if !p.placeLine(y, h) {
				return
			}
		}
	}
	if moved && (x-p.x > h*0.15 || p.x-x > h) {
		p.space()
	}
}

// level is the baseline and font height of script level l (0: the
// line's own text).
func (p *pageText) level(l int) (y, h float64) {
	if l == 0 {
		return p.y, p.lineH
	}
	lv := &p.levels[l-1]
	return lv.y, lv.h
}

// scripts places text by the open scripts, innermost first: back in an
// open script (on its baseline: in), or a new script of the text of a
// level (pushed): smaller, raised or lowered against that level, and
// right after the text before it or where the script after that level
// started (the other script of one base).
func (p *pageText) scripts(x, y, h float64) (pushed, in bool) {
	n := len(p.levels)
	for l := n; l >= 0; l-- {
		if l == 0 && p.hung {
			break // the line's baseline is not known yet
		}
		by, bh := p.level(l)
		if bh <= 0 {
			continue
		}
		rel := y - by
		// Back in an open script: on its baseline, and not larger than the
		// text it is a script of.
		if l > 0 && math.Abs(rel) < scriptMin*bh {
			if _, ph := p.level(l - 1); h < ph*(1+scriptMin) {
				p.closeTo(l)
				return false, true
			}
		}
		// Scripts of scripts are set no smaller than the smallest script
		// size: inside a script, text as large as its own nests too when
		// it is moved the same way ("2^{2^{2^{n}}}"; a superscript after
		// a subscript of that size belongs to the base: "SO_{4}^{2−}").
		// A big operator's glyph reaches further down and up than a
		// letter's: so do its scripts.
		base := p.lastRune()
		if l < n {
			base = p.levels[l].base
		}
		if h > scriptSize*bh && (l == 0 || h > bh*(1+scriptMin) || (rel > 0) != p.levels[l-1].sup) ||
			!scriptBand(rel, bh, h, strings.ContainsRune(bigOps, base)) {
			continue
		}
		sib := -1
		switch gap := x - p.x; {
		case l < n && x < p.x && math.Abs(x-p.levels[l].x0) <= hangGap*bh:
			if o := p.levels[l]; o.sup && rel < 0 {
				sib = o.open
			}
		case l == n && (!scriptBase(p.lastRune()) || p.hangBase != nil && p.hangBase.opens && p.hangBase.x1 == p.x):
			continue
		case gap < -0.1*bh || gap > scriptGap*bh:
			continue
		}
		p.closeTo(l)
		p.push(rel > 0, x, y, h, sib)
		return true, false
	}
	return false, false
}

// scriptBand tells whether text of height h rel above a baseline (below
// when negative) lies where a script of text of height bh does; deep:
// of a big operator, whose subscript may lie as far down as a
// superscript lies up.
func scriptBand(rel, bh, h float64, deep bool) bool {
	up, least, down := math.Abs(rel), scriptMin, subMax
	if h <= smallScript*bh {
		least = smallScriptMin
	}
	if deep {
		down = scriptMax
	}
	return up >= bh*least && (rel > 0 && up <= bh*scriptMax || rel < 0 && up <= bh*down)
}

// scriptBase is whether r can carry a script: not a symbol or emoji (a
// lightning bolt beside a diagram label), nor a private-use glyph.
func scriptBase(r rune) bool {
	return !unicode.In(r, unicode.So, unicode.Sk, unicode.Sc, unicode.Co)
}

// placeHang places a glyph of an extension font: on the innermost level
// whose baseline its top lies hangLow below to hangMax above (closing
// the scripts inside it), else on a new line it begins. false: it began
// a new line.
func (p *pageText) placeHang(y, h float64) bool {
	for l := len(p.levels); l >= 0; l-- {
		by, bh := p.level(l)
		rel := y - by
		if l == 0 && p.hung {
			// A line another such glyph began: its top is no baseline.
			if math.Abs(rel) > hangSup*h {
				break
			}
		} else if bh <= 0 || h < scriptSize*bh || l > 0 && h > bh*(1+scriptMin) || rel < -hangLow*h || rel > hangMax*h {
			continue
		}
		p.closeTo(l)
		if l == 0 && !p.hung && p.lineH <= scriptSize*h {
			// The line has only smaller text yet (a root's index): its
			// baseline is not known.
			p.y, p.lineH, p.hung = y, h, true
		}
		g := &hangGlyph{level: l, top: y, bot: math.NaN(), h: h}
		if l > 0 || !p.hung {
			g.bot = min(2*(by+axisHeight*bh)-y, y-hangOut*h)
		}
		if l == 0 && !p.hung {
			p.lineH = max(p.lineH, h)
		}
		p.pendHang = g
		return true
	}
	p.newline()
	p.startLine(y, h, true)
	return false
}

// hangScript places smaller text after a glyph of an extension font as
// its superscript or subscript (scripts measure it against the line's
// baseline, which tells nothing for a tall glyph or a line it began).
func (p *pageText) hangScript(x, y, h float64) bool {
	g := p.hangBase
	if g == nil || g.opens || h > scriptSize*g.h {
		return false
	}
	bot, mid := g.bot, (g.top+g.bot)/2
	if math.IsNaN(bot) {
		bot, mid = g.top-(hangMax+hangOut)*g.h, g.top-hangSup*g.h
	}
	if y < bot-hangOut*g.h || y > g.top+hangOut*g.h {
		return false
	}
	sup, sib := y >= mid, -1
	switch gap := x - g.x1; {
	case len(p.levels) > g.level:
		o := p.levels[g.level]
		if o.sup == sup || math.Abs(x-o.x0) > hangGap*g.h {
			return false
		}
		if o.sup {
			sib = o.open
		}
	case gap < -hangLow*g.h || gap > hangGap*g.h:
		return false
	}
	p.closeTo(g.level)
	p.push(sup, x, y, h, sib)
	return true
}

// placeLine places text on the line's own text: on a new line when its
// baseline lies more than about half its height away (false), else on
// the line, back from the scripts when it is on the line's baseline. A
// line a glyph of an extension font began takes the baseline of the
// first text of its own size below that glyph's top, and a line begun
// by smaller text (a mark before it) that of the first larger text.
func (p *pageText) placeLine(y, h float64) bool {
	dy := y - p.y
	if p.hung && h > scriptSize*p.lineH && dy <= hangLow*h && -dy <= hangMax*p.lineH {
		p.closeTo(0)
		p.y, p.lineH, p.hung, p.hangBase = y, h, false, nil
		return true
	}
	if math.Abs(dy) > h*0.6 {
		p.newline()
		p.startLine(y, h, false)
		return false
	}
	if len(p.levels) > 0 && (math.Abs(dy) < p.lineH*scriptMin || h > scriptSize*p.lineH) {
		p.closeTo(0)
	}
	if len(p.levels) == 0 {
		if p.lineH <= scriptSize*h && !p.hung {
			p.y = y
		}
		p.lineH = max(p.lineH, h)
		p.hangBase = nil
	}
	return true
}

// push opens a superscript (sup) or a subscript whose text starts at x
// on baseline y in a font of height h; sibling: where the superscript
// of the same base starts (-1: none).
func (p *pageText) push(sup bool, x, y, h float64, sibling int) {
	open, base := p.cur.Len(), p.lastRune()
	if sup {
		p.cur.WriteString("^{")
	} else {
		p.cur.WriteString("_{")
	}
	p.levels = append(p.levels, scriptLevel{y: y, h: h, sup: sup, open: open, x0: x, sibling: sibling, base: base})
}

// closeTo closes the scripts above level l, innermost first.
func (p *pageText) closeTo(l int) {
	for len(p.levels) > l {
		p.closeLevel()
	}
	if p.hangBase != nil && p.hangBase.level > l {
		p.hangBase = nil
	}
}

// closeLevel ends the innermost script: an empty one is dropped, a long
// run of several words is no script but text set smaller, a superscript
// of primes is written as apostrophes ("f'"), spaces inside the braces go,
// and a subscript goes before the superscript of its base ("x_{i}^{2}").
func (p *pageText) closeLevel() {
	lv := p.levels[len(p.levels)-1]
	p.levels = p.levels[:len(p.levels)-1]
	s := p.cur.String()
	i := lv.open + 2
	if i > len(s) {
		return
	}
	trail := strings.HasSuffix(s, " ")
	run := strings.TrimSpace(s[i:])
	lead := len(s[i:]) - len(strings.TrimLeft(s[i:], " "))
	write := func(t string) {
		p.cur.Reset()
		p.cur.WriteString(t)
		if trail {
			p.cur.WriteByte(' ')
		}
	}
	switch {
	case run == "":
		write(s[:lv.open])
		return
	case utf8.RuneCountInString(run) > maxScriptRunes && strings.Contains(run, " "):
		// A long run of several words is no script but text set smaller
		// (a note, a caption): it stays plain text after a space.
		left := strings.TrimRight(s[:lv.open], " ")
		p.cur.Reset()
		p.cur.WriteString(left + " " + s[i:])
		p.shiftRuns(i, len(left)+1-i)
		return
	case lv.sup && strings.Trim(run, "′″‴'") == "":
		write(s[:lv.open] + primeText.Replace(run))
		p.primeRuns(s, lv.open)
		return
	}
	write(s[:i] + run + "}")
	p.shiftRuns(i, -lead)
	if lv.sup || lv.sibling < 0 {
		return
	}
	// The superscript of the same base was shown first: the subscript
	// goes before it.
	s = p.cur.String()
	end := len(strings.TrimRight(s, " "))
	sup, sub := s[lv.sibling:lv.open], s[lv.open:end]
	if !strings.HasPrefix(sup, "^{") || !strings.HasSuffix(sup, "}") {
		return
	}
	p.cur.Reset()
	p.cur.WriteString(s[:lv.sibling] + sub + sup + s[end:])
	for i := len(p.runs) - 1; i >= 0 && p.runs[i].line == len(p.lines); i-- {
		switch r := &p.runs[i]; {
		case r.at >= lv.sibling && r.at < lv.open:
			r.at += len(sub)
		case r.at >= lv.open && r.at < end:
			r.at -= len(sup)
		}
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

// primeText writes primes as TeX's source does.
var primeText = strings.NewReplacer("′", "'", "″", "''", "‴", "'''")

// primeRuns rewrites the runs of a superscript of primes whose "^{"
// stood at byte open of the line s as the primes written for them.
func (p *pageText) primeRuns(s string, open int) {
	for i := len(p.runs) - 1; i >= 0 && p.runs[i].line == len(p.lines); i-- {
		r := &p.runs[i]
		if r.at < open+2 || r.at > len(s) {
			continue
		}
		r.text = primeText.Replace(r.text)
		r.at = open + len(primeText.Replace(strings.TrimLeft(s[open+2:r.at], " ")))
	}
}
