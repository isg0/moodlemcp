// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// Moodle's JSON error from the file script is read up to 64 KiB, and an
// error of exactly that size still counts: the user gets "file missing",
// not 64 KiB of JSON saved as if it were the file. One byte more is past
// the cap and stays a file, so a course's large JSON file is never taken
// for an error.
func TestFileErrorAtTheCapIsStillAnError(t *testing.T) {
	t.Parallel()
	const capBytes = 64 << 10
	// The padding sits inside the object, so a read that stops one byte
	// short of the cap cuts the closing brace off.
	msg := `{"error":"not found","errorcode":"filenotfound"}`
	exact := msg[:len(msg)-1] + strings.Repeat(" ", capBytes-len(msg)) + "}"
	header := func() http.Header { return http.Header{"Content-Type": {"application/json"}} }
	fd, err := fileSite(http.StatusOK, exact, -1, header()).File(t.Context(), edgeFile, 1<<20)
	if !errors.Is(err, moodle.ErrFileMissing) || fd.Data != nil {
		t.Errorf("an error of exactly 64 KiB: %d bytes, %v", len(fd.Data), err)
	}
	over := exact[:len(exact)-1] + " }"
	fd, err = fileSite(http.StatusOK, over, -1, header()).File(t.Context(), edgeFile, 1<<20)
	if err != nil || len(fd.Data) != capBytes+1 {
		t.Errorf("one byte over the cap: %d bytes, %v", len(fd.Data), err)
	}
}
