// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"io/fs"
	"os"
	"syscall"
	"testing"
	"time"
)

type fakeInfo struct{ sys any }

func (f fakeInfo) Name() string       { return "t" }
func (f fakeInfo) Size() int64        { return 1 }
func (f fakeInfo) Mode() fs.FileMode  { return 0o600 }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return false }
func (f fakeInfo) Sys() any           { return f.sys }

func TestTokenFileOwner(t *testing.T) {
	t.Parallel()
	me := uint32(os.Getuid()) //nolint:gosec // a uid fits
	if !ownedByMe(fakeInfo{&syscall.Stat_t{Uid: me}}) {
		t.Error("my own file refused")
	}
	if ownedByMe(fakeInfo{&syscall.Stat_t{Uid: me + 1}}) || ownedByMe(fakeInfo{nil}) {
		t.Error("someone else's file accepted")
	}
}
