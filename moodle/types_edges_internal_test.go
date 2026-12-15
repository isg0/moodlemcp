// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"slices"
	"testing"
)

// An assignment listed under a course belongs to it: one without a course
// gets that course, one that names another course is dropped.
func TestAssignmentsByCourseKeepsTheRightIDs(t *testing.T) {
	t.Parallel()
	r := Res{Function: FnAssignments, Raw: json.RawMessage(
		`{"courses":[{"id":12,"assignments":[{"id":61},{"id":62,"course":12},{"id":63,"course":13}]}]}`)}
	m, err := AssignmentsByCourse(r)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, a := range m[12] {
		if a.Course != 12 {
			t.Errorf("assignment %d has course %d", a.ID, a.Course)
		}
		ids = append(ids, a.ID)
	}
	if !slices.Equal(ids, []int64{61, 62}) || len(m) != 1 {
		t.Errorf("course 12 has %v, map %+v", ids, m)
	}
}

// One wrongly typed field in a file, a date or a section costs that field
// only: the rest of the entry stays, and the field is named.
func TestLenientEntriesKeepTheRestAndNameTheField(t *testing.T) {
	t.Parallel()
	raw := `[{"id":5,"name":7,"section":1,"modules":[{"id":901,"name":"Sheet","modname":"resource",
		"contents":[{"filename":"a.pdf","filesize":"big"}],
		"dates":[{"label":"Due:","timestamp":"soon"}]}]}]`
	secs, err := DecodeSections(Res{Function: FnContents, Raw: json.RawMessage(raw)})
	if err != nil || len(secs) != 1 || len(secs[0].Modules) != 1 {
		t.Fatalf("%+v %v", secs, err)
	}
	s := secs[0]
	m := s.Modules[0]
	if s.ID != 5 || s.Section != 1 || m.ID != 901 || m.Name != "Sheet" {
		t.Errorf("section or module lost its fields: %+v", s)
	}
	if len(m.Contents) != 1 || m.Contents[0].FileName != "a.pdf" {
		t.Errorf("file lost its name: %+v", m.Contents)
	}
	if len(m.Dates) != 1 || m.Dates[0].Label != "Due:" {
		t.Errorf("date lost its label: %+v", m.Dates)
	}
	want := []string{"contents.filesize", "dates.timestamp", "section.name"}
	if got := Problems(secs); !slices.Equal(got, want) {
		t.Errorf("problems %v, want %v", got, want)
	}
}

// An answer is not judged against an id the request does not name.
func TestUnknownWantedIDMatchesNothing(t *testing.T) {
	t.Parallel()
	r := Req{Function: FnUserByField}
	if v := checkAnswer(r, json.RawMessage(`[{"id":5}]`), 2); v != unchecked {
		t.Errorf("verdict %v for a request without a user id", v)
	}
}
