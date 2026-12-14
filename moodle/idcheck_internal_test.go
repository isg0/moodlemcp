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

// The zone answers are checked too: the profile must be the user's, the
// settings answer must hold settings.
func TestZoneAnswersAreChecked(t *testing.T) {
	t.Parallel()
	reqs := ZoneReqs(42)
	for _, c := range []struct {
		r    Req
		raw  string
		want verdict
	}{
		{reqs[0], `{"settings":[{"name":"timezone","value":"UTC"}],"warnings":[]}`, unchecked},
		{reqs[0], `{"events":[]}`, mismatched},
		{reqs[1], `[{"id":42,"timezone":"99"}]`, matched},
		{reqs[1], `[{"id":7,"timezone":"Asia/Tokyo"}]`, mismatched},
		{reqs[1], `{"settings":[]}`, mismatched},
		{reqs[1], `[]`, unchecked},
	} {
		if got := checkAnswer(c.r, json.RawMessage(c.raw), 42); got != c.want {
			t.Errorf("%s %s: verdict %v, want %v", c.r.Function, c.raw, got, c.want)
		}
	}
}
