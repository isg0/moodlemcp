// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

var timeZero = time.Unix(0, 0)

// An answer whose check compares no id is judged by its shape alone: a
// long list is not decoded value by value.
//
//nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
func TestShapeCheckDoesNotDecodeTheAnswer(t *testing.T) {
	var b strings.Builder
	b.WriteString(`[`)
	for i := range 2000 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"fullname":"Person ` + strconv.Itoa(i) + `","roles":[{"shortname":"student","name":"Student"}]}`)
	}
	b.WriteString(`]`)
	list := json.RawMessage(b.String())
	events := json.RawMessage(`{"events":` + b.String() + `,"warnings":[]}`)
	for _, c := range []struct {
		r    Req
		raw  json.RawMessage
		want verdict
	}{
		{ParticipantsReq(12), list, unchecked},
		{ParticipantsReq(12), events, mismatched},
		{CalendarEventsReq([]int64{12}, timeZero, timeZero), events, unchecked},
		{CalendarEventsReq([]int64{12}, timeZero, timeZero), list, mismatched},
		{QuizBestGradeReq(71), events, mismatched},
	} {
		if got := checkAnswer(c.r, c.raw, 42); got != c.want {
			t.Errorf("%s: %v, want %v", c.r.Function, got, c.want)
		}
		if n := testing.AllocsPerRun(5, func() { checkAnswer(c.r, c.raw, 42) }); n > 20 {
			t.Errorf("%s: %.0f allocations for a shape check", c.r.Function, n)
		}
	}
}

// BenchmarkHas measures WS.Has on a site with 500 functions; a set lookup
// stays flat as the list grows, a linear scan does not (a test cannot
// tell them apart: neither allocates). Run: go test -bench Has ./moodle
func BenchmarkHas(b *testing.B) {
	info := SiteInfo{}
	for i := range 500 {
		info.Functions = append(info.Functions, SiteFunction{Name: "mod_x_get_" + strconv.Itoa(i)})
	}
	ws := (&Client{}).NewWS(nil, "", info)
	if !ws.Has("mod_x_get_499") || ws.Has("mod_x_get_500") {
		b.Fatal("Has")
	}
	for b.Loop() {
		ws.Has("mod_x_get_499")
	}
}

// FuzzJSONText: a batch answer's data decodes to exactly what
// encoding/json makes of the string.
func FuzzJSONText(f *testing.F) {
	for _, s := range []string{"", `{"a":"b\"c"}`, "ä€\U0001F600", `\ud83d`, "\x00\x1f\t\n", "\xff\xfe", "</script>&"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		lit, err := json.Marshal(s)
		if err != nil {
			t.Skip()
		}
		for _, in := range []string{string(lit), strings.ReplaceAll(string(lit), `<`, `\ud800`), `"` + s + `"`} {
			var want string
			werr := json.Unmarshal([]byte(in), &want)
			var got *jsonText
			gerr := json.Unmarshal([]byte(in), &got)
			if (werr == nil) != (gerr == nil) {
				t.Fatalf("%q: encoding/json %v, jsonText %v", in, werr, gerr)
			}
			if werr == nil && (got == nil || string(*got) != want) {
				t.Fatalf("%q: got %q, want %q", in, deref(got), want)
			}
		}
	})
}

func deref(p *jsonText) string {
	if p == nil {
		return "<nil>"
	}
	return string(*p)
}

// A course profile names the user, not the course: another user's
// profile is a mismatch, the user's own confirms nothing, so the canary
// still decides whether the batch was in step.
func TestCourseProfileCheck(t *testing.T) {
	t.Parallel()
	r := CourseRoleReq(42, 12)
	for raw, want := range map[string]verdict{
		`[{"id":42,"roles":[{"shortname":"student"}]}]`: unchecked,
		`[{"id":7,"roles":[{"shortname":"teacher"}]}]`:  mismatched,
		`[]`:                  unchecked,
		`{"grades":[]}`:       mismatched,
		`[{"id":"42","x":1}]`: unchecked,
	} {
		if got := checkAnswer(r, json.RawMessage(raw), 42); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}
