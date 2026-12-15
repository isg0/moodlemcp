// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"context"
	"strings"
	"testing"
)

// Many script elements are skipped in linear time (no lower-cased copy of
// the rest of the text per element).
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestHTMLManyScriptsAreLinear(t *testing.T) {
	data := strings.Repeat("<script>x</script>", 25_000) + "<p>Ende</p><SCRIPT>y</Script>z"
	within(t, func(ctx context.Context) {
		d := readHTML(ctx, data, DefaultLimits())
		if got := readAll(t, d); got != "Ende\nz\n" {
			t.Errorf("text %q", got)
		}
	})
}
