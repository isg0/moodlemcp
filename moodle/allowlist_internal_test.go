// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import "testing"

// A name on the allowlist that carries a write word or a denied area is
// still refused: checked with an allowlist of its own, the package's
// stays untouched.
func TestDenyWordsBeatTheAllowlist(t *testing.T) {
	t.Parallel()
	allow := map[string]bool{"mod_forum_get_set_things": true, "core_auth_get_x": true, "mod_x_save_get_y": true}
	for fn := range allow {
		if checkReadOnly(fn, allow) == nil {
			t.Errorf("%s allowed", fn)
		}
	}
	if checkReadOnly("core_course_get_contents", map[string]bool{"core_course_get_contents": true}) != nil {
		t.Error("a plain read refused")
	}
}
