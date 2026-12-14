// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// TestCheckDoesNotMissAReplacedFunction: Moodle 4.5 has no
// mod_quiz_get_user_quiz_attempts (5.0 added it); the tools then read the
// attempts with mod_quiz_get_user_attempts, so check must not report the
// new one as missing. Without either, it is missing.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheckDoesNotMissAReplacedFunction(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	f.Offer(moodle.FnQuizAttempts, false)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 || strings.Contains(out, "Missing") {
		t.Errorf("check with the older attempts function: %d %s %s", code, out, errs)
	}
	f.Offer(moodle.FnQuizAttemptsOld, false)
	_, out, _ = runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if !strings.Contains(out, "Missing:   "+moodle.FnQuizAttempts+" ") || !strings.Contains(out, "Missing:   "+moodle.FnQuizAttemptsOld+" ") {
		t.Errorf("check without either attempts function:\n%s", out)
	}
}
