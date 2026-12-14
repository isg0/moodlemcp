// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// The arguments every task tool repeats (detail, the term) carry a few
// words only: the server instructions explain them once. Write tools keep
// a short safety cue.
func TestRepeatedArgumentsAreShort(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	const most = 40
	for _, tl := range e.reg.Tools() {
		props := obj(tl.InputSchema["properties"])
		for _, name := range []string{"detail", "term", "termFrom", "termTo"} {
			p := obj(props[name])
			if p == nil {
				continue
			}
			if d, _ := p["description"].(string); len(d) > most {
				t.Errorf("%s %s: %d bytes of description: %q", tl.Name, name, len(d), d)
			}
		}
		if tl.Group == tools.GroupWrite {
			if !strings.HasSuffix(tl.Description, " Needs the user's confirmation; shows a preview first.") {
				t.Errorf("%s: no safety cue: %q", tl.Name, tl.Description)
			}
		}
	}
}
