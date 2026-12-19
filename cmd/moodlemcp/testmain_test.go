// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain points the user config and data folders at an empty folder
// for the whole package, so no test can read or write the real config
// file or token file (token set and login write both); tests that need
// their own folder still call isolate.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "moodlemcp-home-")
	if err != nil {
		panic(err)
	}
	// Go's build cache and modules stay where they are: the launcher
	// tests build moodlemcp, and an empty cache would build it all anew.
	if os.Getenv("GOCACHE") == "" {
		if c, err := os.UserCacheDir(); err == nil {
			_ = os.Setenv("GOCACHE", filepath.Join(c, "go-build"))
		}
	}
	if home, err := os.UserHomeDir(); err == nil && os.Getenv("GOPATH") == "" {
		_ = os.Setenv("GOPATH", filepath.Join(home, "go"))
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "AppData", "LocalAppData"} {
		_ = os.Setenv(k, dir)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
