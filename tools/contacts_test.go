// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// contactText is a section summary with a participant's address (in
// another case than the participant list has it) and the addresses of an
// exercise that only serve as examples.
const contactText = `<p>Fragen an <a href="mailto:una.tutor@uni.example">Una.Tutor@uni.example</a>.</p>` +
	`<p>Aufgabe: alice@mail.com schreibt an bob@flow.org, bob@hu-berlin.de und alice@outlook.com.</p>`

// exampleAddresses are those of contactText that must stay.
var exampleAddresses = []string{"alice@mail.com", "bob@flow.org", "bob@hu-berlin.de", "alice@outlook.com"}

// contactEnv is an env whose course CourseAlgo has a tutor with an
// address and a section with contactText.
func contactEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Participants[testmoodle.CourseAlgo] = append(e.f.Participants[testmoodle.CourseAlgo],
			map[string]any{"id": 8, "fullname": "Una Tutor", "email": "una.tutor@UNI.example",
				"roles": []map[string]any{{"roleid": 4, "name": "Tutor", "shortname": "teacher"}}})
		e.f.Contents[testmoodle.CourseAlgo] = []map[string]any{{"id": 70, "name": "Kontakt", "section": 0, "summary": contactText,
			"modules": []map[string]any{}}}
	})
	return e
}

func rawOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A participant's address leaves Moodle's free text, in the curated
// answer and in moodle_call_readonly; the addresses of an exercise stay.
// The participant list is read once per course.
func TestContactAddressesInText(t *testing.T) {
	t.Parallel()
	e := contactEnv(t)
	before := e.f.Count(moodle.FnParticipants)
	for _, tc := range []struct{ tool, args string }{
		{tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`},
		{tools.ToolCallReadOnly, `{"function":"core_course_get_contents","arguments":{"courseid":12}}`},
		{tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`},
	} {
		raw := rawOf(t, e.ok(tc.tool, tc.args))
		if strings.Contains(strings.ToLower(raw), "una.tutor@uni.example") || !strings.Contains(raw, "[e-mail removed]") {
			t.Errorf("%s: the participant's address stayed: %s", tc.tool, raw)
		}
		for _, a := range exampleAddresses {
			if !strings.Contains(raw, a) {
				t.Errorf("%s: the example %s went: %s", tc.tool, a, raw)
			}
		}
		if strings.Contains(raw, "emailNote") {
			t.Errorf("%s: a note though the list was read: %s", tc.tool, raw)
		}
	}
	if n := e.f.Count(moodle.FnParticipants) - before; n != 1 {
		t.Errorf("the participant list was read %d times, want once", n)
	}
}

// Without an address in the text no participant list is read; a text
// with only examples keeps them.
func TestContactAddressesOnlyWhenNeeded(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Contents[testmoodle.CourseAlgo] = []map[string]any{{"id": 70, "name": "Mail", "section": 0,
			"summary": "<p>Plain text.</p>", "modules": []map[string]any{}}}
	})
	before := e.f.Count(moodle.FnParticipants)
	e.ok(tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`)
	if e.f.Count(moodle.FnParticipants) != before {
		t.Error("the participant list was read for a text without an address")
	}
	e.f.Lock(func() { e.f.Contents[testmoodle.CourseAlgo][0]["summary"] = "<p>Example: alice@mail.com</p>" })
	if raw := rawOf(t, e.ok(tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`)); !strings.Contains(raw, "alice@mail.com") {
		t.Errorf("the example went: %s", raw)
	}
}

// When the participant list cannot be read, the text keeps its addresses
// and the answer says so.
func TestContactAddressesListUnreadable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		set  func(f *testmoodle.Fake)
	}{
		{"not offered", func(f *testmoodle.Fake) { f.Offer(moodle.FnParticipants, false) }},
		{"fails", func(f *testmoodle.Fake) { f.Lock(func() { f.Missing[moodle.FnParticipants] = true }) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := contactEnv(t)
			tc.set(e.f)
			v := e.ok(tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`)
			raw := rawOf(t, v)
			if !strings.Contains(raw, "Una.Tutor@uni.example") || v["emailNote"] == nil {
				t.Errorf("want the address kept and a note: %s", raw)
			}
		})
	}
}

// An address a person field held is removed from the free text of the
// same answer too, also when no participant list names it; the field
// itself goes.
func TestContactAddressesFromPersonFields(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const fn = "core_course_get_recent_courses"
	e.f.Offer(fn, true)
	e.f.Lock(func() {
		e.f.Extra[fn] = map[string]any{
			"author":  map[string]any{"id": 77, "fullname": "Pat Peer", "email": "pat.peer@example.org"},
			"message": "Write to pat.peer@example.org; the sheet uses carol@example.net.",
		}
	})
	raw := rawOf(t, e.ok(tools.ToolCallReadOnly, `{"function":"`+fn+`"}`))
	if strings.Contains(raw, "pat.peer@example.org") || !strings.Contains(raw, "carol@example.net") {
		t.Errorf("want the author's address gone and the example kept: %s", raw)
	}
}

// File contents are never changed: a participant's address in a course
// file stays.
func TestContactAddressesNotInFiles(t *testing.T) {
	t.Parallel()
	e := contactEnv(t)
	u := e.f.AddFile(testmoodle.CourseAlgo, 960, "kontakt.md", "text/markdown", []byte("# Kontakt\nuna.tutor@uni.example\n"))
	a := e.call(tools.ToolReadFile, `{"courseId":12,`+fileArg(u)+`}`, tools.Confirm{})
	if raw := string(a.Value); a.Err != "" || !strings.Contains(raw, "una.tutor@uni.example") {
		t.Errorf("the file's text changed: %s %s", raw, a.Err)
	}
}

// includeContacts gives the participants' addresses for "how do I reach
// my tutor"; without it they never show.
func TestParticipantsIncludeContacts(t *testing.T) {
	t.Parallel()
	e := contactEnv(t)
	if raw := rawOf(t, e.ok(tools.ToolParticipants, `{"courseId":12}`)); strings.Contains(raw, "@") {
		t.Errorf("addresses without includeContacts: %s", raw)
	}
	v := e.ok(tools.ToolParticipants, `{"courseId":12,"includeContacts":true}`)
	got := map[string]string{}
	for _, p := range list(v["participants"]) {
		m := obj(p)
		got[m["fullName"].(string)], _ = m["email"].(string)
	}
	if got["Dr. Tutor"] != "tutor@example.org" || got["Una Tutor"] != "una.tutor@UNI.example" {
		t.Errorf("contacts: %v", got)
	}
}
