// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import "testing"

// Font tables cut off anywhere give what they still hold, without a
// crash: a damaged file must not end the server.
func TestFontTablesCutOffAnywhere(t *testing.T) {
	t.Parallel()
	f0 := append([]byte{0, 0, 1, 6, 0, 0}, make([]byte, 300)...)
	f6 := []byte{0, 6, 0, 16, 0, 0, 0, 0x40, 0, 3, 0, 3, 0, 9, 0, 5}
	for i := range f0[6:] {
		f0[6+i] = 7
	}
	for n := range len(f0) + 1 {
		for c := range uint32(260) {
			want := uint16(0)
			if c < 256 && 6+int(c) < n {
				want = 7
			}
			if got := cmapLookup(f0[:n:n], c); got != want {
				t.Fatalf("format 0, %d bytes, code %d: %d, want %d", n, c, got, want)
			}
		}
	}
	for n := range len(f6) + 1 {
		for c, g := range map[uint32]uint16{0x3f: 0, 0x40: 3, 0x41: 9, 0x42: 5, 0x43: 0} {
			if n < 10+2*(int(c)-0x40)+2 {
				g = 0
			}
			if got := cmapLookup(f6[:n:n], c); got != g {
				t.Errorf("format 6, %d bytes, code %#x: %d, want %d", n, c, got, g)
			}
		}
	}
	post := postTable([]string{".notdef", "custom1", "custom2"})
	idx := cffIdx([]byte("one"), []byte("two"))
	for n := range post {
		_ = postNames(post[:n:n])
	}
	for n := range idx {
		if _, _, ok := cffIndex(idx[:n:n], 0); ok {
			t.Errorf("an INDEX of %d of %d bytes is whole", n, len(idx))
		}
	}
	if names := postNames(post); len(names) != 3 || names[2] != "custom2" {
		t.Errorf("names %q", names)
	}
}
