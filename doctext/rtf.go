// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"unicode/utf16"
)

// RTF

// maxRTFDepth caps the groups kept on the stack; deeper groups share the
// state of the deepest one.
const maxRTFDepth = 1000

// rtfSkip are the destinations whose text is no part of the document:
// tables of fonts, colors, styles and lists, document information,
// pictures and objects, headers and footers, field instructions (their
// results stay) and editor data.
var rtfSkip = map[string]bool{
	"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true, "pict": true, "object": true, "themedata": true,
	"colorschememapping": true, "latentstyles": true, "datastore": true, "xmlnstbl": true, "listtable": true,
	"listoverridetable": true, "rsidtbl": true, "generator": true, "header": true, "footer": true, "headerl": true,
	"headerr": true, "headerf": true, "footerl": true, "footerr": true, "footerf": true, "fldinst": true, "bkmkstart": true,
	"bkmkend": true, "shppict": true, "nonshppict": true, "filetbl": true, "revtbl": true, "pgdsctbl": true,
}

// rtfChars are the control words that stand for one character.
var rtfChars = map[string]string{
	"tab": "\t", "line": "\n", "cell": " | ", "emdash": "—", "endash": "–", "lquote": "‘", "rquote": "’",
	"ldblquote": "“", "rdblquote": "”", "bullet": "•", "emspace": " ", "enspace": " ", "qmspace": " ",
}

// rtfState is the state of one group.
type rtfState struct {
	skip bool
	uc   int
}

// rtfReader is the state of reading an RTF document.
type rtfReader struct {
	b     *builder
	s     []byte
	i     int
	st    rtfState
	stack []rtfState
	// over counts the groups past maxRTFDepth; overBase is the state of
	// the group they are in, restored when they all have ended.
	over     int
	overBase rtfState
	cur      strings.Builder
	// level is the outline level of the current paragraph (0: none);
	// skipChars the characters still to skip after \u; hi a pending
	// high surrogate.
	level     int
	skipChars int
	hi        rune
}

// readRTF reads RTF: paragraphs as lines, outline levels as headings,
// table cells as " | ", the escapes and Unicode characters; the font,
// color and style tables, pictures, headers and footers are left out.
func readRTF(ctx context.Context, data []byte, lim Limits) (*Doc, error) {
	s := bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), " \t\r\n")
	if !bytes.HasPrefix(s, []byte(`{\rtf`)) {
		return nil, ErrBroken
	}
	r := &rtfReader{b: newBuilder(ctx, KindRTF, UnitLine, lim), s: s, st: rtfState{uc: 1}}
	for n := 0; r.i < len(r.s); n++ {
		if n%8192 == 0 && r.b.stop() {
			break
		}
		r.step()
	}
	r.flush()
	return r.b.finish(), nil
}

// step reads one token: a group mark, a control or a character.
func (r *rtfReader) step() {
	c := r.s[r.i]
	r.i++
	switch c {
	case '{':
		if len(r.stack) >= maxRTFDepth {
			if r.over == 0 {
				r.overBase = r.st
			}
			r.over++
			return
		}
		r.stack = append(r.stack, r.st)
	case '}':
		switch {
		case r.over > 0:
			r.over--
			if r.over == 0 {
				r.st = r.overBase
			}
		case len(r.stack) > 0:
			r.st = r.stack[len(r.stack)-1]
			r.stack = r.stack[:len(r.stack)-1]
		}
		r.skipChars = 0
	case '\\':
		r.control()
	case '\r', '\n':
	default:
		r.char(string(latin1(c)))
	}
}

// char adds text unless the group is skipped or a \u fallback is due.
func (r *rtfReader) char(t string) {
	if r.skipChars > 0 {
		r.skipChars--
		return
	}
	if !r.st.skip {
		r.cur.WriteString(t)
	}
}

// control reads what follows a backslash.
func (r *rtfReader) control() {
	if r.i >= len(r.s) {
		return
	}
	c := r.s[r.i]
	if !isLetter(c) {
		r.i++
		r.symbol(c)
		return
	}
	start := r.i
	for r.i < len(r.s) && isLetter(r.s[r.i]) && r.i-start < 32 {
		r.i++
	}
	word := string(r.s[start:r.i])
	numStart := r.i
	if r.i < len(r.s) && r.s[r.i] == '-' {
		r.i++
	}
	for r.i < len(r.s) && r.s[r.i] >= '0' && r.s[r.i] <= '9' && r.i-numStart < 11 {
		r.i++
	}
	num, hasNum := 0, r.i > numStart
	if hasNum {
		num, _ = strconv.Atoi(string(r.s[numStart:r.i]))
	}
	if r.i < len(r.s) && r.s[r.i] == ' ' {
		r.i++
	}
	r.word(word, num, hasNum)
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// symbol is a control symbol: an escaped character, a hex byte, an
// ignorable destination mark.
func (r *rtfReader) symbol(c byte) {
	switch c {
	case '\'':
		if r.i+2 <= len(r.s) {
			if v, err := strconv.ParseUint(string(r.s[r.i:r.i+2]), 16, 8); err == nil {
				r.i += 2
				r.char(string(latin1(byte(v))))
			}
		}
	case '*':
		r.st.skip = true
	case '~':
		r.char(" ")
	case '_':
		r.char("-")
	case '{', '}', '\\':
		r.char(string(c))
	case '\r', '\n':
		if !r.st.skip {
			r.flush()
		}
	}
}

// word handles a control word.
func (r *rtfReader) word(w string, num int, hasNum bool) {
	if rtfSkip[w] {
		r.st.skip = true
		return
	}
	switch w {
	case "bin":
		// Raw bytes follow: skipped whole.
		r.i = min(len(r.s), r.i+max(num, 0))
		return
	case "uc":
		r.st.uc = max(num, 0)
		return
	case "u":
		if hasNum {
			r.unicode(num)
		}
		return
	}
	if r.st.skip {
		return
	}
	switch w {
	case "par", "sect", "row":
		r.flush()
	case "pard":
		r.level = 0
	case "outlinelevel":
		if num >= 0 && num < 9 {
			r.level = num + 1
		}
	default:
		if t, ok := rtfChars[w]; ok {
			r.char(t)
		}
	}
}

// unicode adds \uN (negative values are the upper half) and arms the
// skip of its fallback characters.
func (r *rtfReader) unicode(n int) {
	if n < 0 {
		n += 65536
	}
	if n < 0 || n > 0xffff {
		return
	}
	rn := rune(n)
	switch {
	case utf16.IsSurrogate(rn) && rn < 0xdc00:
		r.hi = rn
	case utf16.IsSurrogate(rn):
		if r.hi != 0 {
			r.emit(string(utf16.DecodeRune(r.hi, rn)))
		}
		r.hi = 0
	default:
		r.hi = 0
		r.emit(string(rn))
	}
	r.skipChars = r.st.uc
}

func (r *rtfReader) emit(t string) {
	if !r.st.skip {
		r.cur.WriteString(t)
	}
}

// flush ends a paragraph.
func (r *rtfReader) flush() {
	if t := strings.TrimSpace(r.cur.String()); t != "" {
		r.b.add(t, 0, r.level)
	}
	r.cur.Reset()
}
