// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"compress/gzip"
	"testing"
)

// A gzip file of one document is an archive of that one entry.
func TestGzipOfOneFile(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write([]byte("Hallo Welt\n"))
	_ = zw.Close()
	d, err := Extract(t.Context(), b.Bytes(), "notes.txt.gz", "", DefaultLimits())
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	if got := readAll(t, d); got != "notes.txt\t11 bytes\ttext\n" {
		t.Errorf("listing %q", got)
	}
	e, err := ExtractEntry(t.Context(), b.Bytes(), "notes.txt.gz", "notes.txt", DefaultLimits())
	if err != nil || readAll(t, e) != "Hallo Welt\n" {
		t.Errorf("entry: %v", err)
	}
	if _, err := Extract(t.Context(), []byte("not gzip"), "a.gz", "", DefaultLimits()); err == nil {
		t.Error("broken gzip read")
	}
}
