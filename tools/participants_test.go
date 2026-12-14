// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

func member(name string, shortNames ...string) map[string]any {
	var roles []map[string]any
	for _, s := range shortNames {
		roles = append(roles, map[string]any{"shortname": s, "name": s})
	}
	return map[string]any{"fullname": name, "roles": roles}
}

func names(v map[string]any) []string {
	var out []string
	for _, p := range items(v, "participants") {
		out = append(out, p["fullName"].(string))
	}
	return out
}

func roleList(p map[string]any) []string {
	var out []string
	for _, r := range list(p["roles"]) {
		out = append(out, r.(string))
	}
	return out
}

// Roles use the tools' words: student, tutor (non-editing teacher),
// teacher; other roles keep their name. Concise lists everyone but the
// students and counts them; full lists all; roles filters.
func TestParticipantsRolesAndFilter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Participants[testmoodle.CourseAlgo] = []map[string]any{
			member("Ed Editor", "editingteacher"), member("Tim Tutor", "teacher"), member("Ana Admin", "manager"),
			member("Sam Student", "student"), member("Sue Student", "student"), member("Gus Guest", "guestspeaker"),
			member("Two Hats", "student", "teacher"),
		}
	})
	v := e.ok(tools.ToolParticipants, `{"courseId":12}`)
	if got := names(v); !slices.Equal(got, []string{"Ed Editor", "Tim Tutor", "Ana Admin", "Gus Guest", "Two Hats"}) {
		t.Errorf("concise: %v", got)
	}
	if v["studentCount"] != float64(2) || v["count"] != float64(5) {
		t.Errorf("counts: %v %v", v["studentCount"], v["count"])
	}
	ps := items(v, "participants")
	for i, want := range [][]string{{"teacher"}, {"tutor"}, {"teacher"}, {"guestspeaker"}, {"student", "tutor"}} {
		if got := roleList(ps[i]); !slices.Equal(got, want) {
			t.Errorf("%s roles %v, want %v", ps[i]["fullName"], got, want)
		}
	}
	v = e.ok(tools.ToolParticipants, `{"courseId":12,"detail":"full"}`)
	if len(names(v)) != 7 || v["studentCount"] != float64(2) {
		t.Errorf("full: %v", names(v))
	}
	v = e.ok(tools.ToolParticipants, `{"courseId":12,"roles":["tutor","teacher"]}`)
	if got := names(v); !slices.Equal(got, []string{"Ed Editor", "Tim Tutor", "Ana Admin", "Two Hats"}) {
		t.Errorf("filtered: %v", got)
	}
	v = e.ok(tools.ToolParticipants, `{"courseId":12,"roles":["student"]}`)
	if got := names(v); !slices.Equal(got, []string{"Sam Student", "Sue Student", "Two Hats"}) {
		t.Errorf("students: %v", got)
	}
	e.conforms(tools.ToolParticipants, `{"courseId":12,"roles":["tutor"]}`)
}

// One more than the cap is asked for, so a full course says truncated.
func TestParticipantsSaysTruncated(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolParticipants, `{"courseId":12}`)
	if v["truncated"] != nil {
		t.Errorf("small course truncated: %v", v)
	}
	var got string
	e.f.Lock(func() { got = e.f.Params[moodle.FnParticipants].Get("options[1][value]") })
	if want := strconv.Itoa(moodle.MaxParticipants + 1); got != want {
		t.Errorf("limit %s, want %s", got, want)
	}
	e.f.Lock(func() {
		var many []map[string]any
		for i := range moodle.MaxParticipants + 1 {
			many = append(many, member("Teacher "+strconv.Itoa(i), "editingteacher"))
		}
		e.f.Participants[testmoodle.CourseAlgo] = many
	})
	v = e.ok(tools.ToolParticipants, `{"courseId":12}`)
	if v["truncated"] != true || v["count"] != float64(moodle.MaxParticipants) || v["note"] == nil {
		t.Errorf("full course: truncated %v, count %v, note %v", v["truncated"], v["count"], v["note"])
	}
}
