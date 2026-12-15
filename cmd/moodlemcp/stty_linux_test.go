// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"testing"
)

// On a Linux system with stty in /bin or /usr/bin the hidden prompt
// finds it, whatever the PATH says: without it the token and the login
// password would show on the terminal as they are typed. This test does
// not skip where stty is there (the prompt tests skip without stty).
func TestTheSystemsSttyIsFound(t *testing.T) {
	want := ""
	for _, p := range []string{"/bin/stty", "/usr/bin/stty"} {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			want = p
			break
		}
	}
	if want == "" {
		t.Skip("this system has no stty in /bin or /usr/bin")
	}
	t.Setenv("PATH", t.TempDir())
	if got := sttyPath(); got != want {
		t.Errorf("sttyPath() = %q, want %q: the prompt would show the typing", got, want)
	}
}
