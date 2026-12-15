// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"syscall"
)

// writeExecutable writes an executable the test runs next (a stand-in tool, a
// script). It holds syscall.ForkLock for reading while the file is open
// for writing: a parallel test's fork+exec in this process would
// otherwise inherit the write descriptor until its child reaches exec,
// and running the file in that window fails with "text file busy"
// (ETXTBSY, https://go.dev/issue/22315). That made the keyring tests
// flaky under parallel load.
func writeExecutable(path string, body []byte, mode os.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, body, mode) //nolint:gosec // a path the test itself made
}
