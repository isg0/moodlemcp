// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The tests never reach the system's own keyring tools: the system
// directory points at nothing for the whole test binary, before any test
// runs, so only the stand-ins on a test's PATH are ever found.
func init() { systemToolDir = "" }

// macOS's security comes from the system directory only, never from the
// PATH; secret-tool comes from the system directory first.
func TestKeyringToolsComeFromTheSystemDirectoryFirst(t *testing.T) {
	t.Parallel()
	sys := writeStandIn(t, "security", "exit 0\n")
	if err := writeExecutable(filepath.Join(sys, "secret-tool"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	onPath := writeStandIn(t, "security", "exit 0\n")
	if err := writeExecutable(filepath.Join(onPath, "secret-tool"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := findKeyring("darwin", t.TempDir(), onPath); err == nil {
		t.Error("macOS: security was taken from the PATH")
	}
	if kr, err := findKeyring("darwin", sys, onPath); err != nil || kr.tool != filepath.Join(sys, "security") {
		t.Errorf("macOS: %v %v", kr, err)
	}
	if kr, err := findKeyring("linux", sys, onPath); err != nil || kr.tool != filepath.Join(sys, "secret-tool") {
		t.Errorf("linux, system directory first: %v %v", kr, err)
	}
	if kr, err := findKeyring("linux", t.TempDir(), onPath); err != nil || kr.tool != filepath.Join(onPath, "secret-tool") {
		t.Errorf("linux, the PATH next: %v %v", kr, err)
	}
	if _, err := os.Stat(systemToolDir); systemToolDir != "" || err == nil {
		t.Errorf("the tests may reach the system directory %q", systemToolDir)
	}
}
