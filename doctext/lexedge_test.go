// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"reflect"
	"strings"
	"testing"
)

// The lexer at the edges of its input: tokens cut off by the end of the
// data end in ok false (never a panic), references are recognized right
// before a delimiter or the end, and escapes decode as the PDF spec says.
func TestPDFLexerEdges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src  string
		want any
		ok   bool
	}{
		{"1 %x", int64(1), true},
		{"<", pstring(nil), false},
		{"5 0 R", pref{5, 0}, true},
		{"5 0 Rx", int64(5), true},
		{"<</P 5 0 R>>", pdict{"P": pref{5, 0}}, true},
		{"[1 0 R/X]", []any{pref{1, 0}, pname("X")}, true},
		{"<< /K /V >", pdict{"K": pname("V")}, false},
		{"(a\\\r", pstring("a"), false},
		{"(\\1", pstring("\x01"), false},
		{"(\\7x)", pstring("\x07x"), true},
		{"(\\1012)", pstring("A2"), true},
		{"(\\8)", pstring("8"), true},
		{"<4A>", pstring("J"), true},
		{"/A#4A", pname("AJ"), true},
		{"/#41B", pname("AB"), true},
	} {
		v, ok := (&lexer{b: []byte(tc.src)}).object(0)
		if ok != tc.ok || !reflect.DeepEqual(v, tc.want) {
			t.Errorf("%q: %#v %v, want %#v %v", tc.src, v, ok, tc.want, tc.ok)
		}
	}
	if _, kind := number([]byte(strings.Repeat("0", 31) + "1")); kind == 0 {
		t.Error("a 32-character number is refused")
	}
	if _, kind := number([]byte(strings.Repeat("0", 32) + "1")); kind != 0 {
		t.Error("a 33-character number is read")
	}
	// "5 0 Rx": the R is not a reference; the lexer goes on after the 5.
	l := &lexer{b: []byte("5 0 Rx")}
	_, _ = l.object(0)
	if v, ok := l.object(0); v != int64(0) || !ok {
		t.Errorf("after 5: %#v", v)
	}
}

// Nesting: arrays and dictionaries count toward maxDepth alike, so the
// deepest structure read is maxDepth levels below the call's depth.
func TestPDFLexerDepth(t *testing.T) {
	t.Parallel()
	nest := func(pre, post string, n int) string {
		return strings.Repeat(pre, n) + "1" + strings.Repeat(post, n)
	}
	for _, tc := range []struct{ open, close string }{{"[", "]"}, {"<< /K ", " >>"}} {
		if _, ok := (&lexer{b: []byte(nest(tc.open, tc.close, maxDepth))}).object(0); !ok {
			t.Errorf("%s: %d levels refused", tc.open, maxDepth)
		}
		if _, ok := (&lexer{b: []byte(nest(tc.open, tc.close, maxDepth+1))}).object(0); ok {
			t.Errorf("%s: %d levels read", tc.open, maxDepth+1)
		}
	}
	// Dictionaries and arrays add up: 40 of one inside 30 of the other
	// are refused.
	mixed := strings.Repeat("<< ", 40) + "/K " + strings.Repeat("[", 30) + "1" + strings.Repeat("]", 30) + strings.Repeat(" >>", 40)
	if _, ok := (&lexer{b: []byte(mixed)}).object(0); ok {
		t.Error("70 mixed levels read")
	}
	// 200 nested dictionaries end quickly in ok false.
	if _, ok := (&lexer{b: []byte(strings.Repeat("<< /K ", 200))}).object(0); ok {
		t.Error("200 open dictionaries read")
	}
}
