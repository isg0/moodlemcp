// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"testing"
)

// A batched call's arguments: names numbered 0..n-1 become a list, also
// inside one another; a gap, another name or a name written differently
// keeps the object, and so do the arguments themselves.
func TestNestParamsListsAndObjects(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                                `{}`,
		"id=7":                            `{"id":"7"}`,
		"0=a&1=b":                         `{"0":"a","1":"b"}`,
		"ids[0]=5":                        `{"ids":["5"]}`,
		"ids[0]=5&ids[1]=6":               `{"ids":["5","6"]}`,
		"o[0][name]=cmid&o[0][value]=3":   `{"o":[{"name":"cmid","value":"3"}]}`,
		"o[0][ids][0]=1&o[1][ids][0]=2":   `{"o":[{"ids":["1"]},{"ids":["2"]}]}`,
		"ids[0]=5&ids[2]=6":               `{"ids":{"0":"5","2":"6"}}`,
		"ids[1]=5&ids[2]=6":               `{"ids":{"1":"5","2":"6"}}`,
		"ids[-1]=5&ids[0]=6":              `{"ids":{"-1":"5","0":"6"}}`,
		"ids[00]=5&ids[1]=6":              `{"ids":{"00":"5","1":"6"}}`,
		"options[name]=cmid&options[0]=4": `{"options":{"0":"4","name":"cmid"}}`,
		"[0]=a":                           `{"":["a"]}`,
	} {
		v, err := url.ParseQuery(in)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := nestParams(v); err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", in, got, err, want)
		}
	}
}

// Every hex digit of an escape is read in both cases, U+0000 is a
// character, and a backslash at the very end is refused.
func TestUnquoteHexDigitsAndEnd(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`"\u0000"`: "\x00",
		`"\u09af"`: "\u09af",
		`"\u09AF"`: "\u09af",
		`"\ufAfa"`: "\ufafa",
	} {
		if got, ok := unquote([]byte(in)); !ok || string(got) != want {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	if got, ok := unquote([]byte(`"\ud83d\"`)); ok {
		t.Errorf("a lone backslash at the end gave %q", got)
	}
}

// The first letter or digit of a name belongs to it: zpwd is no pwd.
func TestRedactPairReadsTheWholeName(t *testing.T) {
	t.Parallel()
	for _, m := range []string{"0pwd=5", "9pwd=5", "apwd=5", "zpwd=5", "Apwd=5", "Zpwd=5", "_pwd=5"} {
		if got := redactPair(m, false); got != m {
			t.Errorf("%s became %s", m, got)
		}
	}
	for _, m := range []string{"pwd=5", " pwd=5", "épwd=5", "=pwd=5"} {
		if got := redactPair(m, false); got != m[:len(m)-1]+"[redacted]" {
			t.Errorf("%s became %s", m, got)
		}
	}
}

// A label is seen also when the text ends with it.
func TestPasscodeLabelAtTheEnd(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"pwd", "Pass", "my Kenn", "ZUGANG"} {
		if !passcodeLabel(s) {
			t.Errorf("no label in %q", s)
		}
	}
	for _, s := range []string{"", "pw", "pas", "zugan"} {
		if passcodeLabel(s) {
			t.Errorf("a label in %q", s)
		}
	}
}

// A session prints its host, or none when it has none.
func TestWSString(t *testing.T) {
	t.Parallel()
	for want, ws := range map[string]*WS{
		"moodle.WS{uni.example}": {Base: &url.URL{Scheme: "https", Host: "uni.example"}, token: "secret"},
		"moodle.WS{}":            {token: "secret"},
	} {
		if got := ws.String(); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if got := (*WS)(nil).String(); got != "moodle.WS{}" {
		t.Errorf("no session: %s", got)
	}
}
