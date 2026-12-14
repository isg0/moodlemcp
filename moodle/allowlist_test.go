// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// The allowlists are read through accessors; what they hand out is a
// copy, so no caller can widen them.
func TestAllowlistAccessorsHandOutCopies(t *testing.T) {
	t.Parallel()
	names := moodle.ReadOnlyNames()
	if !slices.IsSorted(names) || !slices.Contains(names, "core_course_get_contents") || len(names) < 40 {
		t.Fatalf("ReadOnlyNames: %d names, sorted %v", len(names), slices.IsSorted(names))
	}
	for _, fn := range names {
		if !moodle.IsReadOnly(fn) {
			t.Errorf("%s is listed but not read-only", fn)
		}
	}
	names[0] = "mod_assign_save_submission"
	if moodle.ReadOnlyNames()[0] == "mod_assign_save_submission" || moodle.IsReadOnly("mod_assign_save_submission") {
		t.Error("changing the returned list changed the allowlist")
	}

	writes := moodle.WriteNames()
	if !slices.IsSorted(writes) || len(writes) != 5 {
		t.Fatalf("WriteNames = %v", writes)
	}
	for _, fn := range writes {
		if d, ok := moodle.WriteDescription(fn); !ok || d == "" {
			t.Errorf("%s has no description", fn)
		}
		if moodle.IsReadOnly(fn) {
			t.Errorf("write function %s is read-only", fn)
		}
	}
	writes[0] = "core_course_delete_courses"
	if moodle.CheckWrite("core_course_delete_courses") == nil {
		t.Error("changing the returned list changed the write allowlist")
	}
	if moodle.IsReadOnly("mod_foo_get_bar") || moodle.IsReadOnly("") {
		t.Error("IsReadOnly passes a function off the allowlist")
	}
}
