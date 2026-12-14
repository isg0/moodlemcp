// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// TestCheckNamesWhatAMissingZoneFunctionCosts: without the zone reads the
// tools still answer, with times in the site's zone or UTC; check says
// that once instead of listing every tool with times.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheckNamesWhatAMissingZoneFunctionCosts(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	f.Offer(moodle.FnUserByField, false)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	_, out, _ := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	want := "Missing:   " + moodle.FnUserByField + " (the token cannot call it; times are in the site's time zone or UTC, not the user's own)"
	if !strings.Contains(out, want) || strings.Contains(out, "moodle_overview") {
		t.Errorf("check without the profile zone read:\n%s", out)
	}
}
