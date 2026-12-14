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

// TestCheckSaysWhetherTheReleaseIsSupported: check names the site's
// release and whether moodlemcp supports it, for each line the fake
// models and for a development build.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheckSaysWhetherTheReleaseIsSupported(t *testing.T) {
	isolate(t)
	for _, c := range []struct {
		line testmoodle.Line
		want string
	}{
		{testmoodle.Line45, "Support:   Moodle 4.5.17: supported (LTS 4.5)\n"},
		{testmoodle.Line53, "Support:   Moodle 5.3.2: supported (newest 5.x)\n"},
		{testmoodle.Line{Name: "5.4", Release: "5.4dev (Build: 20261210)", Version: "2026121000.00"},
			"Support:   Moodle 5.4dev: not supported (development version)\n"},
		{testmoodle.Line{Name: "4.4", Release: "4.4.9 (Build: 20250609)", Version: "2024042209.00"},
			"Support:   Moodle 4.4.9: not tested\n"},
	} {
		f := testmoodle.NewLine(t, c.line)
		e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
		code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
		if code != 0 || !strings.Contains(out, c.want) {
			t.Errorf("check on %s: %d, want %q in\n%s%s", c.line.Release, code, c.want, out, errs)
		}
	}
}
