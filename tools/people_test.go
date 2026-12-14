// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// personLists are answer keys whose entries are people.
var personLists = map[string]bool{"people": true, "participants": true, "students": true, "graders": true, "members": true}

// personLeaks walks an answer and returns the paths of id, userid and
// email keys inside person objects: entries of a person list and any
// object with a full name.
func personLeaks(v any, path string, person bool, out *[]string) {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			personLeaks(e, path+"[]", person, out)
		}
	case map[string]any:
		if !person {
			for k := range t {
				if lk := strings.ToLower(k); lk == "fullname" || lk == "email" {
					person = true
				}
			}
		}
		for k, e := range t {
			lk := strings.ToLower(k)
			if person && (lk == "id" || lk == "userid" || lk == "email") {
				*out = append(*out, path+"."+k)
			}
			personLeaks(e, path+"."+k, personLists[lk], out)
		}
	}
}

func TestTeachAnswersCarryNoPersonIDs(t *testing.T) {
	t.Parallel()
	// The walk itself finds what it looks for, so an empty result below
	// is not vacuous.
	var probe any
	_ = json.Unmarshal([]byte(`{"people":[{"name":"A","id":5}],"x":{"fullName":"B","userid":6},"assignment":{"id":81}}`), &probe)
	var found []string
	personLeaks(probe, "", false, &found)
	if len(found) != 2 {
		t.Fatalf("the walk found %v, want the two person ids", found)
	}
	e := newEnv(t)
	e.f.SeedTeacher()
	calls := map[string][]string{
		tools.ToolGradingQ:     {`{}`, `{"detail":"full"}`, `{"courseId":14,"detail":"full"}`, `{"courseId":14,"groupId":2,"detail":"full"}`},
		tools.ToolSubmissions:  {`{"courseId":14,"assignmentId":81}`, `{"courseId":14,"assignmentId":81,"detail":"full"}`},
		tools.ToolParticipants: {`{"courseId":12}`, `{"courseId":14}`},
	}
	for name, argsList := range calls {
		for _, args := range argsList {
			a := e.call(name, args, tools.Confirm{})
			if a.Err != "" {
				t.Errorf("%s %s: %q", name, args, a.Err)
				continue
			}
			var v any
			if err := json.Unmarshal(a.Value, &v); err != nil {
				t.Fatal(err)
			}
			var leaks []string
			personLeaks(v, "", false, &leaks)
			if len(leaks) > 0 {
				t.Errorf("%s %s: person ids or addresses at %v", name, args, leaks)
			}
		}
	}
}
