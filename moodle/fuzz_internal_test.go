// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// FuzzFormParams: arguments that FormParams accepts are encoded in
// natural key order, parse back to the same form, and survive the batch
// encoding (nestParams) unchanged.
func FuzzFormParams(f *testing.F) {
	for _, s := range []string{
		`{"courseid":12}`, `{"courseids":[1,2,3,4,5,6,7,8,9,10,11,12]}`, `{"events":{"courseids":[1,2]},"flag":true,"off":false}`,
		`{"options":[{"name":"cmid","value":5}],"x":"a&b=c"}`, `{"a":{"0":"x","2":"y"}}`, `{"a":1.5,"b":null,"c":"ä €"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var args map[string]any
		if dec.Decode(&args) != nil {
			return
		}
		v, err := FormParams(args)
		if err != nil {
			return
		}
		body := encodeForm(v)
		back, err := url.ParseQuery(body)
		if err != nil {
			t.Fatalf("encoded form does not parse: %v (%q)", err, body)
		}
		if !maps.EqualFunc(v, back, slices.Equal) {
			t.Fatalf("round trip: %v != %v", v, back)
		}
		var keys []string
		for pair := range strings.SplitSeq(body, "&") {
			if pair == "" {
				continue
			}
			k, _, _ := strings.Cut(pair, "=")
			uk, _ := url.QueryUnescape(k)
			keys = append(keys, uk)
		}
		if !slices.IsSortedFunc(keys, naturalCompare) {
			t.Fatalf("keys not in natural order: %v", keys)
		}
		nested, err := nestParams(v)
		if err != nil || !json.Valid([]byte(nested)) {
			t.Fatalf("nestParams: %v %q", err, nested)
		}
		var again map[string]any
		if err := json.Unmarshal([]byte(nested), &again); err != nil {
			t.Fatalf("nested arguments are no object: %q", nested)
		}
		v2, err := FormParams(again)
		if err != nil || !maps.EqualFunc(v, v2, slices.Equal) {
			t.Fatalf("batch encoding changed the arguments: %v -> %s -> %v (%v)", v, nested, v2, err)
		}
	})
}

// FuzzCheckReadOnly: no name with a write verb passes the generic call's
// check or the read path's gate, and what passes is on the allowlist.
func FuzzCheckReadOnly(f *testing.F) {
	verbs := slices.Sorted(maps.Keys(writeVerbs))
	for _, s := range []string{"core_course", "mod_forum_get", "get_things", "", "core_course_get_contents"} {
		f.Add(s, s, uint8(0))
	}
	f.Fuzz(func(t *testing.T, before, after string, pick uint8) {
		if CheckReadOnly(before) == nil {
			if !readOnlyFunctions[before] {
				t.Fatalf("%q passes off the allowlist", before)
			}
			for part := range strings.SplitSeq(before, "_") {
				if writeVerbs[part] || slices.Contains(denyWords, part) {
					t.Fatalf("%q passes with %q", before, part)
				}
			}
		}
		name := before + "_" + verbs[int(pick)%len(verbs)] + "_" + after
		if CheckReadOnly(name) == nil {
			t.Fatalf("%q passes the read-only check", name)
		}
		if (&WS{}).gate(name) == nil {
			t.Fatalf("%q passes the read path's gate", name)
		}
	})
}

// FuzzLenientDecoding: no answer makes the lenient decoding or the answer
// checks panic.
func FuzzLenientDecoding(f *testing.F) {
	for _, s := range []string{
		`[{"id":1,"name":"A","section":0,"modules":[{"id":5,"completiondata":[],"contents":[{"filesize":"x"}],"dates":[{"timestamp":"y"}]}]}]`,
		`{"1":{"id":2,"modules":[]},"0":{"id":1}}`, `[`, `null`, `"text"`, `{"0":[]}`, `[{"modules":{}}]`,
	} {
		f.Add([]byte(s))
	}
	fns := []Req{ContentsReq(12, 5), AssignmentsReq([]int64{12}), SubmissionStatusReq(61), GradeItemsReq(12, 42),
		ParticipantsReq(12), CalendarEventsReq(nil, timeZero, timeZero), ForumsReq([]int64{12}), PostsReq(7)}
	f.Fuzz(func(_ *testing.T, data []byte) {
		secs, err := DecodeSections(Res{Function: FnContents, Raw: data})
		if err == nil {
			_ = Problems(secs)
		}
		for _, r := range fns {
			_ = checkAnswer(r, data, 42)
		}
		_, _ = AssignmentsByCourse(Res{Function: FnAssignments, Raw: data})
	})
}
