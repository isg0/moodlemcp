// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// An answer whose ids are compared is read for its id fields only: the
// grade items of a course with 2000 entries cost a few allocations, not
// a value tree of every field.
//
//nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
func TestIDCheckReadsOnlyTheIDs(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"usergrades":[{"courseid":12,"userid":42,"gradeitems":[`)
	for i := range 2000 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"id":` + strconv.Itoa(i) + `,"itemname":"Sheet ` + strconv.Itoa(i) +
			`","graderaw":7.5,"gradeformatted":"7,50","feedback":"<p>good</p>"}`)
	}
	b.WriteString(`]}],"warnings":[]}`)
	raw := json.RawMessage(b.String())
	r := GradeItemsReq(12, 42)
	if got := checkAnswer(r, raw, 42); got != matched {
		t.Fatalf("verdict %v, want matched", got)
	}
	if got := checkAnswer(GradeItemsReq(13, 42), raw, 42); got != mismatched {
		t.Fatalf("other course: verdict %v, want mismatched", got)
	}
	if n := testing.AllocsPerRun(5, func() { checkAnswer(r, raw, 42) }); n > 40 {
		t.Errorf("%.0f allocations for an id check", n)
	}
}
