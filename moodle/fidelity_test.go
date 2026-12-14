// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// Every function a built-in tool may call is modeled faithfully: the fake
// checks its parameters as Moodle declares them (a signature) and the
// answer fields the code reads are listed as declared by Moodle. A tool
// that starts to use a function nobody read in Moodle's source fails
// here, not on a real site.
func TestToolFunctionsAreModeled(t *testing.T) {
	t.Parallel()
	reg, err := tools.New(moodle.New(nil), tools.Options{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tl := range reg.Tools() {
		for _, fn := range tl.Functions {
			if seen[fn] {
				continue
			}
			seen[fn] = true
			if !testmoodle.HasSignature(fn) {
				t.Errorf("%s (tool %s): the fake has no parameter signature", fn, tl.Name)
			}
			if _, ok := moodle.Declared(fn); !ok {
				t.Errorf("%s (tool %s): no declared answer fields", fn, tl.Name)
			}
		}
	}
	if len(seen) == 0 {
		t.Fatal("no tool names a function")
	}
}
