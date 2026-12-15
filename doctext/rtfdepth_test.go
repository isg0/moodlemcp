// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// \* in a group past maxRTFDepth skips only that group: the text after
// it, in the last group kept on the stack, is read.
func TestRTFIgnorableGroupPastTheDepthLimit(t *testing.T) {
	t.Parallel()
	data := `{\rtf1 ` + strings.Repeat("{", maxRTFDepth-1) + `{\*\x hidden}visible` + strings.Repeat("}", maxRTFDepth-1) + `}`
	d, err := Extract(t.Context(), []byte(data), "a.rtf", "", DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, d); got != "visible\n" {
		t.Errorf("text %q", got)
	}
}
