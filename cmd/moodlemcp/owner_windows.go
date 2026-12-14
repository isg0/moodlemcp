// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import "io/fs"

// ownedByMe is not checked on Windows (newApp warns about it).
func ownedByMe(fs.FileInfo) bool { return true }
