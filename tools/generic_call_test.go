// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

func TestGenericCallOnlyTheCallersUserID(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const fn = "gradereport_user_get_grade_items"
	for _, args := range []string{
		`{"courseid":12,"userid":43}`,
		`{"courseid":12,"USERID":43}`,
		`{"courseid":12,"userids":[42,43]}`,
		`{"courseid":12,"options":{"userid":43}}`,
		`{"courseid":12,"useridto":"43"}`,
		`{"courseid":12,"userid":"me"}`,
	} {
		before := e.f.Count(fn)
		e.fails(tools.ToolCallReadOnly, `{"function":"`+fn+`","arguments":`+args+`}`, "only your own user id")
		if e.f.Count(fn) != before {
			t.Errorf("%s reached Moodle", args)
		}
	}
	e.ok(tools.ToolCallReadOnly, `{"function":"`+fn+`","arguments":{"courseid":12,"userid":42}}`)
	// The caller's own id in a list passes the check and reaches Moodle
	// (which refuses userids for this function: no such parameter).
	e.f.AllowInvalid = true
	before := e.f.Count(fn)
	if a := e.call(tools.ToolCallReadOnly, `{"function":"`+fn+`","arguments":{"courseid":12,"userids":[42]}}`, tools.Confirm{}); strings.Contains(a.Err, "only your own user id") || e.f.Count(fn) != before+1 {
		t.Errorf("own id in a list: %q", a.Err)
	}
}

func TestGenericCallStripsOtherPeople(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const fn = "core_course_get_recent_courses"
	e.f.Offer(fn, true)
	e.f.Lock(func() {
		e.f.Extra[fn] = map[string]any{
			"me":     map[string]any{"id": testmoodle.UserID, "fullname": "Sam Student", "email": "sam@example.org", "profileimageurl": "https://x/p.png"},
			"author": map[string]any{"id": 77, "fullname": "Pat Peer", "email": "pat@example.org", "profileimageurlsmall": "https://x/s.png"},
			"items":  []any{map[string]any{"id": 5, "name": "Sheet", "userid": 77}, map[string]any{"id": 6, "userid": testmoodle.UserID}},
		}
	})
	a := e.call(tools.ToolCallReadOnly, `{"function":"`+fn+`"}`, tools.Confirm{})
	if a.Err != "" {
		t.Fatal(a.Err)
	}
	raw := string(a.Value)
	for _, leak := range []string{"@example.org", "profileimageurl", `"userid":77`, `"id":77`} {
		if strings.Contains(raw, leak) {
			t.Errorf("answer keeps %s: %s", leak, raw)
		}
	}
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	res := obj(v["result"])
	if obj(res["me"])["id"] == nil || obj(res["author"])["fullname"] != "Pat Peer" || obj(list(res["items"])[0])["id"] != float64(5) ||
		obj(list(res["items"])[1])["userid"] == nil {
		t.Errorf("stripped too much: %v", res)
	}
}

func TestGenericCallDescriptionIsHonest(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	tl, _ := e.reg.Lookup(tools.ToolCallReadOnly)
	for _, want := range []string{"own user id", "e-mail"} {
		if !strings.Contains(tl.Description, want) {
			t.Errorf("description does not say %q: %s", want, tl.Description)
		}
	}
	if strings.Contains(tl.Description, "other people's data are refused") {
		t.Error("description promises more than is enforced")
	}
}
