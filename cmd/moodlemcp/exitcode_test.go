// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

// A command error reads as its message, keeps its exit code when wrapped,
// and the exit codes of the other errors are fixed: 0, 130 for a canceled
// prompt, 1 for anything else.
func TestExitCodes(t *testing.T) {
	t.Parallel()
	if got := usageErr("--store takes %s", "keyring").Error(); got != "--store takes keyring" {
		t.Errorf("usage error text: %q", got)
	}
	for _, c := range []struct {
		err  error
		code int
		text string
	}{
		{nil, 0, ""},
		{usageErr("bad flag"), 2, "moodlemcp: bad flag\n"},
		{fmt.Errorf("token: %w", usageErr("bad flag")), 2, "moodlemcp: bad flag\n"},
		{fmt.Errorf("prompt: %w", errCanceled), 130, "\nmoodlemcp: canceled\n"},
		{errors.New("disk full"), 1, "moodlemcp: disk full\n"},
	} {
		var errb bytes.Buffer
		if code := exitCode(c.err, &errb); code != c.code || errb.String() != c.text {
			t.Errorf("%v: exit %d %q, want %d %q", c.err, code, errb.String(), c.code, c.text)
		}
	}
}
