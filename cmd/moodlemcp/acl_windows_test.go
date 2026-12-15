// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A directory under the user's temp folder (in %LocalAppData%) is the
// user's alone; once Everyone may read it, the handoff refuses it.
func TestHandoffDirACLWindows(t *testing.T) {
	t.Parallel()
	if mySID() == "" {
		t.Fatal("no SID for this process")
	}
	dir := filepath.Join(t.TempDir(), "moodlemcp")
	ln, err := listenHandoff(t.Context(), dir)
	if err != nil {
		t.Fatalf("a private directory refused: %v", err)
	}
	_ = ln.Close()
	if sddl, ok := dirDACL(dir); !ok || !strings.HasPrefix(sddl, "D:") || !privateDir(dir) {
		t.Fatalf("access list %q %v", sddl, ok)
	}
	icacls, err := exec.LookPath("icacls.exe")
	if err != nil {
		t.Skip("no icacls.exe to open the directory to Everyone")
	}
	if out, err := exec.CommandContext(t.Context(), icacls, dir, "/grant", "*S-1-1-0:(R)").CombinedOutput(); err != nil { //nolint:gosec // the system's icacls on the test's own directory
		t.Fatalf("icacls: %v %s", err, out)
	}
	if privateDir(dir) {
		t.Error("a directory Everyone may read is taken as private")
	}
	if _, err := listenHandoff(t.Context(), dir); !errors.Is(err, errHandoffDir) {
		t.Errorf("listen in a directory Everyone may read: %v", err)
	}
}
