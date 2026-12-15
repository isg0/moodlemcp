// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// A key that holds a secret (and names no credential itself) is renamed,
// so the secret leaves the key; its value stays.
func TestRedactRenamesAKeyThatHoldsASecret(t *testing.T) {
	t.Parallel()
	const sec = "s3cr3tvalue1"
	out, err := moodle.Redact(json.RawMessage(`{"a`+sec+`b":7,"c":{"`+sec+`":"x"}}`), sec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), sec) {
		t.Fatalf("a key keeps the secret: %s", out)
	}
	if !strings.Contains(string(out), `"a[redacted]b":7`) || !strings.Contains(string(out), `"[redacted]":"x"`) {
		t.Errorf("renamed keys lost their values: %s", out)
	}
}

// Secrets of 8 characters and more are redacted; shorter ones are too
// common in ordinary text to replace.
func TestRedactSecretOfEightCharacters(t *testing.T) {
	t.Parallel()
	if got := moodle.RedactString("x abcd1234 y", "abcd1234"); got != "x [redacted] y" {
		t.Errorf("8-character secret: %q", got)
	}
	if got := moodle.RedactString("x abc1234 y", "abc1234"); got != "x abc1234 y" {
		t.Errorf("7-character secret was replaced: %q", got)
	}
}

// Credential pairs in prose are redacted wherever they stand: at the
// start of a text, after a lone "=", after "==", and whatever character
// ends the name.
func TestRedactCredentialPairsInAnyPosition(t *testing.T) {
	t.Parallel()
	const v = "abc123secret"
	for _, in := range []string{
		"=x token=" + v,
		"= token=" + v,
		"a = b, token=" + v,
		"x ==token=" + v,
		"x ==b token=" + v,
		"mytoken0=" + v,
		"token9=" + v,
		"tokena=" + v,
		"tokenz=" + v,
		"TOKENA=" + v,
		"TOKENZ=" + v,
		"token_=" + v,
		"apikey=" + v,
		"APIKEY=" + v,
		"see apikey=" + v,
		"wstoken=" + v + " and key=" + v,
	} {
		if got := moodle.RedactString(in); strings.Contains(got, v) {
			t.Errorf("RedactString(%q) = %q", in, got)
		}
	}
}

// FormParams limits: 200 parameters, values nested four levels deep and
// strings of 2000 bytes pass; one more of each is refused.
func TestFormParamsLimits(t *testing.T) {
	t.Parallel()
	args := map[string]any{}
	for i := range 200 {
		args[fmt.Sprintf("a%d", i)] = "x"
	}
	if _, err := moodle.FormParams(args); err != nil {
		t.Errorf("200 parameters: %v", err)
	}
	args["b"] = "x"
	if _, err := moodle.FormParams(args); err == nil {
		t.Error("201 parameters were accepted")
	}

	nestMap := func(depth int) any {
		var v any = "x"
		for range depth {
			v = map[string]any{"k": v}
		}
		return v
	}
	nestList := func(depth int) any {
		var v any = "x"
		for range depth {
			v = []any{v}
		}
		return v
	}
	for name, nest := range map[string]func(int) any{"map": nestMap, "list": nestList} {
		out, err := moodle.FormParams(map[string]any{"a": nest(4)})
		if err != nil || len(out) != 1 {
			t.Errorf("%s nested 4 deep: %v %v", name, out, err)
		}
		if _, err := moodle.FormParams(map[string]any{"a": nest(5)}); err == nil || !strings.Contains(err.Error(), "nest too deep") {
			t.Errorf("%s nested 5 deep: %v", name, err)
		}
	}

	if _, err := moodle.FormParams(map[string]any{"a": strings.Repeat("x", 2000)}); err != nil {
		t.Errorf("2000-byte string: %v", err)
	}
	if _, err := moodle.FormParams(map[string]any{"a": strings.Repeat("x", 2001)}); err == nil {
		t.Error("2001-byte string was accepted")
	}
}

// Numbers go out as PHP reads them: an integer without a decimal point
// (PARAM_INT refuses "5.0"), a fraction exactly.
func TestFormParamsNumbers(t *testing.T) {
	t.Parallel()
	out, err := moodle.FormParams(map[string]any{"i": 5.0, "f": 2.5, "n": -3.0})
	if err != nil {
		t.Fatal(err)
	}
	if out.Get("i") != "5" || out.Get("f") != "2.5" || out.Get("n") != "-3" {
		t.Errorf("numbers: %v", out)
	}
}

// Recordings keep only plain web links up to 2000 bytes, take the name
// from "recording" or else "name", and read dates in seconds or
// milliseconds.
func TestRecordingsLinksNamesAndDates(t *testing.T) {
	t.Parallel()
	long := "https://bbb.example.org/p?" + strings.Repeat("a", 2000-len("https://bbb.example.org/p?"))
	rows := []map[string]any{
		{"playback": `<a href="https://bbb.example.org/1">x</a>`, "recording": "Rec one", "name": "ignored", "date": 1700000000},
		{"playback": `<a href="http://bbb.example.org/2">x</a>`, "name": "Rec two", "date": 1700000000000},
		{"playback": `<a href="ftp://bbb.example.org/3">x</a>`, "name": "Rec ftp"},
		{"playback": `<a href="` + long + `">x</a>`, "name": "Rec long"},
		{"playback": `<a href="` + long + `a">x</a>`, "name": "Rec too long"},
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"tabledata": map[string]any{"data": string(data)}})
	if err != nil {
		t.Fatal(err)
	}
	recs, err := moodle.Recordings(moodle.Res{Function: moodle.FnBBBRecordings, Raw: raw})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range recs {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, "|"); got != "Rec one|Rec two|Rec long" {
		t.Fatalf("recordings %q", got)
	}
	if recs[0].At != 1700000000 || recs[1].At != 1700000000 {
		t.Errorf("dates %d and %d, want 1700000000 both", recs[0].At, recs[1].At)
	}
}
