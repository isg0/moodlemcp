// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"runtime"
	"testing"
)

// openDevice opens the null device, a character device like a terminal,
// for writing; it skips where that is not so.
func openDevice(t *testing.T) *os.File {
	t.Helper()
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Skip("no null device")
	}
	t.Cleanup(func() { _ = f.Close() })
	if st, err := f.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		t.Skip("the null device is no character device here")
	}
	return f
}

// A character device (a terminal) gets colors when nothing asks for plain
// text, and NO_COLOR or TERM=dumb turn them off. On Windows colors need
// Windows Terminal (WT_SESSION). Without this the login's address and
// prompts lose their highlighting, or a dumb terminal shows escape codes.
func TestANSIOnACharacterDevice(t *testing.T) {
	f := openDevice(t)
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("WT_SESSION", "")
	if got := ansiFor(f).on; got != (runtime.GOOS != "windows") {
		t.Errorf("a terminal without WT_SESSION on %s: colors %v", runtime.GOOS, got)
	}
	t.Setenv("WT_SESSION", "session-1")
	if !ansiFor(f).on {
		t.Error("a terminal with WT_SESSION: no colors")
	}
	t.Setenv("NO_COLOR", "1")
	if ansiFor(f).on {
		t.Error("NO_COLOR: colors")
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if ansiFor(f).on {
		t.Error("TERM=dumb: colors")
	}
}
