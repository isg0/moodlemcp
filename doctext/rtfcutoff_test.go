// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"testing"
)

// An RTF file from Word or WordPad that was cut off mid-download can end
// inside a hex escape such as \'e9 (é). What came before is read, the
// broken escape is left out, and nothing past the end of the data is
// touched: the bytes may sit in a reused buffer whose spare capacity
// holds the rest of an older file, or there may be no spare capacity at
// all (reading on would crash the extraction and the user would lose
// the whole document).
func TestRTFCutOffInsideAHexEscape(t *testing.T) {
	t.Parallel()
	for _, src := range []string{`{\rtf1 Caf\'e`, `{\rtf1 Caf\'`} {
		// No room after the data.
		exact := []byte(src)
		exact = exact[:len(exact):len(exact)]
		d, err := Extract(t.Context(), exact, "notes.rtf", "", DefaultLimits())
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		want := "Caf" + src[len(`{\rtf1 Caf\'`):] + "\n"
		if got := readAll(t, d); got != want {
			t.Errorf("%q: %q, want %q", src, got, want)
		}
		// The buffer goes on with hex digits of an older file.
		buf := []byte(src + "99")
		d, err = Extract(t.Context(), buf[:len(src)], "notes.rtf", "", DefaultLimits())
		if err != nil {
			t.Fatalf("%q with spare capacity: %v", src, err)
		}
		if got := readAll(t, d); got != want {
			t.Errorf("%q with spare capacity: %q, want %q", src, got, want)
		}
	}
}
