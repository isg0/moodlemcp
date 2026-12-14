// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"io/fs"
	"os"
)

// tokenOpenFlags open the token file (Windows has no FIFOs to wait on).
const tokenOpenFlags = os.O_RDONLY

// ownedByMe is not checked on Windows (newApp warns about it).
func ownedByMe(fs.FileInfo) bool { return true }
