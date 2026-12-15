// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A FIFO as the token file is refused without opening it (an open would
// wait for a writer forever).
func TestTokenFileFIFORefused(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "fifo.token")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("no FIFO here:", err)
	}
	done := make(chan error, 1)
	go func() { _, err := (&config{TokenFile: p}).tokenFromFile(); done <- err }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("FIFO: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("reading a FIFO token file blocks")
	}
}

// A token file the user cannot read says so (not that it is missing).
func TestTokenFileUnreadableIsNamed(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	p := filepath.Join(t.TempDir(), "locked.token")
	if err := os.WriteFile(p, []byte("faketoken-0123456789"), 0o000); err != nil {
		t.Fatal(err)
	}
	_, err := (&config{TokenFile: p}).tokenFromFile()
	if err == nil || !strings.Contains(err.Error(), "cannot read") || strings.Contains(err.Error(), "does not exist") {
		t.Errorf("unreadable token file: %v", err)
	}
}
