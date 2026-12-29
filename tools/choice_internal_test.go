// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// TestChoiceState: as in Moodle, a choice is open from its opening to its
// closing second, both included.
func TestChoiceState(t *testing.T) {
	t.Parallel()
	c := &call{zone: zoneState{loc: time.UTC, name: "UTC", done: true}}
	const now = 1_800_000_000
	for name, tc := range map[string]struct {
		opens, closes int64
		want          string
	}{
		"no times":        {0, 0, choiceOpen},
		"opens now":       {now, 0, choiceOpen},
		"opens later":     {now + 1, 0, choiceNotYet},
		"closes now":      {0, now, choiceOpen},
		"closed just now": {0, now - 1, choiceClosed},
	} {
		a := moodle.Activity{TimeOpen: tc.opens, TimeClose: tc.closes}
		if got := c.choiceOf(a, time.Unix(now, 0), false).State; got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
