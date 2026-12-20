// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// The Windows rules, checked on every system: the system folders, and
// paths compared without case.
func TestFolderRulesOfWindows(t *testing.T) {
	t.Setenv("ProgramData", `D:\ProgramData`)
	sys := systemFolders("windows")
	if !slices.Contains(sys, `C:\Windows`) || !slices.Contains(sys, `D:\ProgramData`) {
		t.Errorf("system folders: %v", sys)
	}
	if !same(`C:\WINDOWS`, `c:\windows`, true) || same(`C:\WINDOWS`, `c:\windows`, false) {
		t.Error("case")
	}
	if !inside(`c:\windows\system32`, `C:\Windows`, '\\', true) || inside(`C:\Windowsx`, `C:\Windows`, '\\', true) {
		t.Error("inside")
	}
}

// A home folder reached through a symlink is known by both its names, so
// the system-folder rules cannot be dodged by naming the link instead of
// the real path.
func TestHomesNamesTheLinkAndItsTarget(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if got := homes(link); !slices.Equal(got, []string{link, target}) {
		t.Errorf("homes %v, want %v", got, []string{link, target})
	}
	if got := homes(target); !slices.Equal(got, []string{target}) {
		t.Errorf("homes %v", got)
	}
}
