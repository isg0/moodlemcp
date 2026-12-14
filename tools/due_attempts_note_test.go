// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// A function the site does not offer is a note, not a failed read, on a
// Moodle line whose mobile service may lack it: the answer is not
// incomplete. On a supported line (both have a quiz attempts function in
// the mobile service) and for a read that was tried and failed, it is.
func TestDueWithoutAttemptFunctionsIsANote(t *testing.T) {
	t.Parallel()
	for _, name := range []string{tools.ToolDue, tools.ToolOverview} {
		e := newEnv(t)
		e.f.Lock(func() { e.f.Line.Release = "3.11.2 (Build: 20210712)" })
		e.f.Offer(moodle.FnQuizAttempts, false)
		e.f.Offer(moodle.FnQuizAttemptsOld, false)
		v := e.ok(name, `{"days":30}`)
		note, _ := v["note"].(string)
		if v["incomplete"] != nil || v["errors"] != nil || !strings.Contains(note, "does not offer") {
			t.Errorf("%s: incomplete %v, errors %v, note %q", name, v["incomplete"], v["errors"], note)
		}
	}
	// A supported line without either function: incomplete.
	s := newEnv(t)
	s.f.Offer(moodle.FnQuizAttempts, false)
	s.f.Offer(moodle.FnQuizAttemptsOld, false)
	if v := s.ok(tools.ToolDue, `{"days":30}`); v["incomplete"] != true {
		t.Errorf("a supported line without attempts: %v", v)
	}
	// Listed by the site info, but the read fails: incomplete.
	e := newEnv(t)
	e.f.Lock(func() {
		for _, fn := range []string{moodle.FnQuizAttempts, moodle.FnQuizAttemptsOld} {
			e.f.Missing[fn] = true
		}
	})
	v := e.ok(tools.ToolDue, `{"days":30}`)
	if v["incomplete"] != true {
		t.Errorf("a failed attempts read: %v", v)
	}
}
