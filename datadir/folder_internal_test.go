// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package datadir

import (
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
