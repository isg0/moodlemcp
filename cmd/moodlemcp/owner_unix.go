// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"io/fs"
	"os"
	"syscall"
)

// tokenOpenFlags open the token file without waiting on a FIFO.
const tokenOpenFlags = os.O_RDONLY | syscall.O_NONBLOCK

// ownedByMe tells whether the current user owns the file.
func ownedByMe(st fs.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && int64(sys.Uid) == int64(os.Getuid())
}
