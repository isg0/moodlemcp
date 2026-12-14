// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// The fake's site info carries a private access key (token plus key open
// a web session); it must never leave a redacted answer.
const privateKey = "privkey-should-not-leak"

func TestRedactDropsPrivateKeys(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"userprivateaccesskey":"` + privateKey + `","UserPrivateAccessKey":"` + privateKey + `",
		"privatekey":"` + privateKey + `","nested":[{"mytokenvalue":"` + privateKey + `","apiKeyPrivateKey":"` + privateKey + `"}],
		"sitename":"Fake Moodle","courseid":12}`)
	out, err := moodle.Redact(raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), privateKey) {
		t.Errorf("redacted answer holds a private key: %s", out)
	}
	for _, keep := range []string{"Fake Moodle", "courseid"} {
		if !strings.Contains(string(out), keep) {
			t.Errorf("redaction lost %q: %s", keep, out)
		}
	}
}

func TestRedactSiteInfoThroughTheSession(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	var raw json.RawMessage
	if err := ws.Call(t.Context(), moodle.SiteInfoFunction, nil, &raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), privateKey) {
		t.Fatal("the fake no longer plants the private key; the test proves nothing")
	}
	out, err := moodle.Redact(raw, ws.Token())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), privateKey) || strings.Contains(string(out), testmoodle.Token) {
		t.Errorf("site info leaks a credential: %s", out)
	}
	if !strings.Contains(string(out), "Sam Student") {
		t.Errorf("site info lost the user: %s", out)
	}
}

func TestRedactCredentialsInProse(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"use token=abc123secret to sign in",
		"wstoken=abc123secret",
		"the link with key=abc123secret works",
		"Token=abc123secret and more",
		"see (privatetoken=abc123secret)",
		"api_key=abc123secret",
		"password=abc123secret",
	} {
		got := moodle.RedactString(in)
		if strings.Contains(got, "abc123secret") {
			t.Errorf("RedactString(%q) = %q", in, got)
		}
	}
	for _, in := range []string{"monkey=banana", "sortkey=name", "a = b", "the key is shown below", "x=1&y=2"} {
		if got := moodle.RedactString(in); got != in {
			t.Errorf("RedactString(%q) changed it to %q", in, got)
		}
	}
}

func TestRedactSecretInAKey(t *testing.T) {
	t.Parallel()
	tok := testmoodle.Token
	out, err := moodle.Redact(json.RawMessage(`{"`+tok+`":1,"a":{"x`+tok+`y":2}}`), tok)
	if err != nil || strings.Contains(string(out), tok) {
		t.Errorf("a key keeps the token: %s %v", out, err)
	}
}

// FuzzRedact: whatever the answer holds around the token, the token never
// survives redaction.
func FuzzRedact(f *testing.F) {
	tok := testmoodle.Token
	for _, s := range []string{"", "x", "https://m.example.org/a?b=", "/tokenpluginfile.php/", "token=", "<a href=\"", " ", "%2D", "fake"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, before, after string) {
		doc := map[string]any{
			"text":  before + tok + after,
			"url":   "https://m.example.org/x?" + before + "=" + tok + after,
			"list":  []any{before, tok, after + tok},
			before:  after,
			tok:     before,
			"token": tok,
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Skip()
		}
		out, err := moodle.Redact(raw, tok)
		if err != nil {
			t.Fatalf("Redact failed on valid JSON: %v", err)
		}
		if strings.Contains(string(out), tok) {
			t.Fatalf("token survived: %s", out)
		}
		if s := moodle.RedactString(before+tok+after, tok); strings.Contains(s, tok) {
			t.Fatalf("token survived in a string: %q", s)
		}
	})
}

// Redaction keeps the text as it is: no < for "<" or & for "&",
// which cost tokens and read badly.
func TestRedactKeepsHTMLCharacters(t *testing.T) {
	t.Parallel()
	out, err := moodle.Redact(json.RawMessage(`{"name":"A < B & C > D","n":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"n":1,"name":"A < B & C > D"}` {
		t.Errorf("Redact = %s", out)
	}
}
