// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// A batch of two that timed out is split into a batch of one, which needs
// no canaries: there is no other request to take its answer.
func TestTimedOutBatchOfTwoSendsOneWithoutCanaries(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	d := &failing{err: timeoutError{}}
	ws := replaced(t, f, &d.replacer)
	ws = moodle.New(d).NewWS(ws.Base, ws.Token(), ws.Info)
	res, err := ws.Run(t.Context(), bestGrades(f, 2))
	if err != nil {
		t.Fatal(err)
	}
	checkGrades(t, res)
	if len(f.BatchOrders) != 1 || len(f.BatchOrders[0]) != 1 {
		t.Errorf("batches after the timeout: %v, want one of one request", f.BatchOrders)
	}
}

// Run answers names in the user's language, whichever way the request
// went: alone or in a batch.
func TestRunPicksTheUsersLanguage(t *testing.T) {
	t.Parallel()
	const fn = "core_course_get_recent_courses"
	f := testmoodle.New(t)
	f.Offer(fn, true)
	f.Lock(func() {
		f.Extra = map[string]any{fn: map[string]any{"courses": []any{map[string]any{"id": 1, "fullname": "{mlang de}Logik{mlang}{mlang en}Logic{mlang}"}}}}
	})
	ws := open(t, f)
	req := moodle.Req{Function: fn}
	for _, reqs := range [][]moodle.Req{{req}, {req, req}} {
		res, err := ws.Run(t.Context(), reqs)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range res {
			if s := string(r.Raw); r.Err != nil || !strings.Contains(s, `"Logic"`) || strings.Contains(s, "Logik") {
				t.Errorf("%d requests: %v %s", len(reqs), r.Err, s)
			}
		}
	}
}
