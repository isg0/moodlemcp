// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"testing"
)

// Colors only reach a terminal: a buffer, a file and NO_COLOR get plain text.
func TestANSIOnlyForATerminal(t *testing.T) {
	if a := ansiFor(&bytes.Buffer{}); a.on || a.bold("x") != "x" {
		t.Errorf("a buffer got colors")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if ansiFor(f).on {
		t.Errorf("a file got colors")
	}
	if got := (ansi{on: true}).cyan("u"); got != "\x1b[36mu\x1b[0m" {
		t.Errorf("cyan %q", got)
	}
	if got := (ansi{on: true}).link("https://x/a"); got != "\x1b]8;;https://x/a\x1b\\\x1b[36mhttps://x/a\x1b[0m\x1b]8;;\x1b\\" {
		t.Errorf("link %q", got)
	}
	if got := (ansi{}).link("https://x/a"); got != "https://x/a" {
		t.Errorf("plain link %q", got)
	}
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		t.Skip("no terminal here")
	}
	defer func() { _ = tty.Close() }()
	t.Setenv("NO_COLOR", "1")
	if ansiFor(tty).on {
		t.Errorf("NO_COLOR ignored")
	}
}
