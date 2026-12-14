// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"strconv"
)

// PDF objects: nil, bool, int64, float64, pname, pstring, []any, pdict,
// pref, *pstream; pkeyword for content stream operators.
type (
	pname    string
	pstring  []byte
	pkeyword string
	pdict    map[pname]any
	pref     struct{ n, g int64 }
	pstream  struct {
		dict pdict
		raw  []byte
		ref  pref
	}
)

// lexer reads PDF tokens from a byte slice. It never panics on bad input:
// a broken token ends in an error result (ok false).
type lexer struct {
	b   []byte
	pos int
}

// maxDepth bounds nested arrays and dictionaries.
const maxDepth = 64

func isSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

func isDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

// skip passes white space and comments.
func (l *lexer) skip() {
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		switch {
		case isSpace(c):
			l.pos++
		case c == '%':
			for l.pos < len(l.b) && l.b[l.pos] != '\n' && l.b[l.pos] != '\r' {
				l.pos++
			}
		default:
			return
		}
	}
}

// regular reads a run of regular characters.
func (l *lexer) regular() []byte {
	start := l.pos
	for l.pos < len(l.b) && !isSpace(l.b[l.pos]) && !isDelim(l.b[l.pos]) {
		l.pos++
	}
	return l.b[start:l.pos]
}

// object reads the next object. A number followed by "G R" is a
// reference; a bare word is a pkeyword. eof reports the end of input.
func (l *lexer) object(depth int) (v any, ok bool) {
	l.skip()
	if l.pos >= len(l.b) || depth > maxDepth {
		return nil, false
	}
	c := l.b[l.pos]
	switch c {
	case '/':
		l.pos++
		return pname(unescapeName(l.regular())), true
	case '(':
		return l.literal()
	case '<':
		if l.pos+1 < len(l.b) && l.b[l.pos+1] == '<' {
			l.pos += 2
			return l.dict(depth)
		}
		return l.hex()
	case '[':
		l.pos++
		var arr []any
		for {
			l.skip()
			if l.pos >= len(l.b) {
				return arr, false
			}
			if l.b[l.pos] == ']' {
				l.pos++
				return arr, true
			}
			v, ok := l.object(depth + 1)
			if !ok {
				return arr, false
			}
			arr = append(arr, v)
		}
	case ']', '>', ')', '{', '}':
		l.pos++
		return pkeyword(string(c)), true
	}
	w := l.regular()
	if len(w) == 0 {
		l.pos++
		return nil, false
	}
	if n, isInt := number(w); isInt != 0 {
		if isInt == 1 {
			// "N G R"?
			save := l.pos
			l.skip()
			g := l.regular()
			if gn, gi := number(g); gi == 1 {
				l.skip()
				if l.pos < len(l.b) && l.b[l.pos] == 'R' && (l.pos+1 == len(l.b) || isSpace(l.b[l.pos+1]) || isDelim(l.b[l.pos+1])) {
					l.pos++
					return pref{n: int64(n), g: int64(gn)}, true
				}
			}
			l.pos = save
			return int64(n), true
		}
		return n, true
	}
	switch string(w) {
	case "true":
		return true, true
	case "false":
		return false, true
	case "null":
		return nil, true
	}
	return pkeyword(w), true
}

// number parses a PDF number: kind 1 an integer, 2 a real, 0 none.
func number(w []byte) (float64, int) {
	if len(w) == 0 || len(w) > 32 {
		return 0, 0
	}
	digits, dot := false, false
	for i, c := range w {
		switch {
		case c >= '0' && c <= '9':
			digits = true
		case c == '.' && !dot:
			dot = true
		case (c == '-' || c == '+') && i == 0:
		default:
			return 0, 0
		}
	}
	if !digits {
		return 0, 0
	}
	if !dot {
		n, err := strconv.ParseInt(string(w), 10, 64)
		if err != nil {
			return 0, 0
		}
		return float64(n), 1
	}
	f, err := strconv.ParseFloat(string(w), 64)
	if err != nil {
		return 0, 0
	}
	return f, 2
}

func (l *lexer) dict(depth int) (any, bool) {
	d := pdict{}
	for {
		l.skip()
		if l.pos >= len(l.b) {
			return d, false
		}
		if l.b[l.pos] == '>' {
			if l.pos+1 < len(l.b) && l.b[l.pos+1] == '>' {
				l.pos += 2
				return d, true
			}
			l.pos++
			continue
		}
		k, ok := l.object(depth + 1)
		if !ok {
			return d, false
		}
		key, isName := k.(pname)
		if !isName {
			continue
		}
		v, ok := l.object(depth + 1)
		if !ok {
			return d, false
		}
		d[key] = v
	}
}

// literal reads a (string) with escapes and balanced parentheses.
func (l *lexer) literal() (any, bool) {
	l.pos++
	var out []byte
	depth := 1
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		l.pos++
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return pstring(out), true
			}
		case '\\':
			if l.pos >= len(l.b) {
				return pstring(out), false
			}
			e := l.b[l.pos]
			l.pos++
			switch e {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b':
				c = '\b'
			case 'f':
				c = '\f'
			case '\r':
				if l.pos < len(l.b) && l.b[l.pos] == '\n' {
					l.pos++
				}
				continue
			case '\n':
				continue
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for k := 0; k < 2 && l.pos < len(l.b) && l.b[l.pos] >= '0' && l.b[l.pos] <= '7'; k++ {
						v = v*8 + int(l.b[l.pos]-'0')
						l.pos++
					}
					c = byte(v) //nolint:gosec // G115: an octal escape is a byte (PDF keeps its low 8 bits).
				} else {
					c = e
				}
			}
		}
		out = append(out, c)
	}
	return pstring(out), false
}

// hex reads a <hex string>.
func (l *lexer) hex() (any, bool) {
	l.pos++
	var out []byte
	hi, have := byte(0), false
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		l.pos++
		if c == '>' {
			if have {
				out = append(out, hi<<4)
			}
			return pstring(out), true
		}
		v, ok := hexVal(c)
		if !ok {
			continue
		}
		if have {
			out = append(out, hi<<4|v)
			have = false
		} else {
			hi, have = v, true
		}
	}
	return pstring(out), false
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// unescapeName decodes #xx in a name.
func unescapeName(b []byte) string {
	if bytes.IndexByte(b, '#') < 0 {
		return string(b)
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] == '#' && i+2 < len(b) {
			h, ok1 := hexVal(b[i+1])
			lo, ok2 := hexVal(b[i+2])
			if ok1 && ok2 {
				out = append(out, h<<4|lo)
				i += 2
				continue
			}
		}
		out = append(out, b[i])
	}
	return string(out)
}

// Helpers on objects.

func asInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		return int64(n), true
	}
	return 0, false
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}
