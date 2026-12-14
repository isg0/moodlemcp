// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"strings"
	"testing"
)

// The user id keys of the allowlisted functions' answers, read in
// Moodle's source (v4.5.17, v5.3.2): a value other than the caller's (42)
// goes, the caller's own stays.
func TestStripPeopleUserIDKeys(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"userid", "useridfrom", "usermodified", "grader", "overrideby", "submissiongradeoverby",
		"authorid", "modifiedby", "lastuserid", "relateduserid"} {
		out, err := stripPeople(json.RawMessage(`{"a":{"`+k+`":77,"id":5},"b":{"`+k+`":42}}`), 42)
		if err != nil {
			t.Fatal(err)
		}
		if raw := string(out); strings.Contains(raw, "77") || !strings.Contains(raw, `"`+k+`":42`) || !strings.Contains(raw, `"id":5`) {
			t.Errorf("%s: %s", k, raw)
		}
	}
	out, _ := stripPeople(json.RawMessage(`{"lastattempt":{"submissiongroupmemberswhoneedtosubmit":[77,42,78]}}`), 42)
	if raw := string(out); raw != `{"lastattempt":{"submissiongroupmemberswhoneedtosubmit":[42]}}` {
		t.Errorf("group members: %s", raw)
	}
}

// A person is an object with a profile picture or a profile link, or one
// under a person key; never one with a course's keys.
func TestIsPerson(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		obj    map[string]any
		parent string
		want   bool
	}{
		{map[string]any{"id": 1, "fullname": "A"}, "", false},
		{map[string]any{"id": 1, "fullname": "A", "profileimageurlsmall": "x"}, "", true},
		{map[string]any{"id": 1, "urls": map[string]any{"profile": "x"}}, "", true},
		{map[string]any{"id": 1, "fullname": "A"}, "contacts", true},
		{map[string]any{"id": 1, "fullname": "A"}, "firstpostauthor", true},
		{map[string]any{"id": 1, "fullname": "A", "shortname": "S", "profileimageurl": "x"}, "users", false},
		{map[string]any{"id": 1, "courseid": 2}, "author", false},
	} {
		if got := isPerson(c.obj, c.parent); got != c.want {
			t.Errorf("isPerson(%v, %q) = %v", c.obj, c.parent, got)
		}
	}
}
