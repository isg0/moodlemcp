// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// Has answers for the one function asked about: a token that may call
// other functions does not thereby get one it was never given. The tools
// turn features on and off by it.
func TestSiteInfoHasOnlyTheGivenFunctions(t *testing.T) {
	t.Parallel()
	info := moodle.SiteInfo{Functions: []moodle.SiteFunction{{Name: "core_a"}, {Name: "core_b"}}}
	if !info.Has("core_b") {
		t.Error("a given function is missing")
	}
	if info.Has("core_c") {
		t.Error("a function the token was not given counts as given")
	}
	if (moodle.SiteInfo{}).Has("core_a") {
		t.Error("a token without functions has one")
	}
}
