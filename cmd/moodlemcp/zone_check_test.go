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
	f.Offer(moodle.FnMobileConfig, false)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	_, out, _ := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	for _, want := range []string{
		"Missing:   " + moodle.FnUserByField + " (the token cannot call it; times are in the site's time zone or UTC, not the user's own)",
		"Missing:   " + moodle.FnMobileConfig + " (the token cannot call it; times are in the profile's time zone, or UTC; a zone the site forces is not seen)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("check lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "moodle_overview") {
		t.Errorf("check lists the tools:\n%s", out)
	}
}
