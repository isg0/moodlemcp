// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"
)

// One file is counted in the singular.
func TestFilesNoteSingular(t *testing.T) {
	t.Parallel()
	for _, late := range []bool{false, true} {
		got := filesNote(&searchFiles{Read: 1, Skipped: 1}, late, true)
		if !strings.Contains(got, "Only 1 file was searched") || !strings.Contains(got, "1 more was not") || strings.Contains(got, "courseId") {
			t.Errorf("late %v: %q", late, got)
		}
	}
}
