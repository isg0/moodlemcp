// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"compress/gzip"
	"errors"
	"testing"
)

// A .gz upload whose download broke off, or whose last bytes (the
// checksum) were damaged: the file is reported broken, never listed or
// read as a shorter document that looks complete.
func TestBrokenGzipUpload(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write(bytes.Repeat([]byte("Exercise 3: prove that every tree has a leaf.\n"), 200))
	_ = zw.Close()
	whole := b.Bytes()
	damaged := bytes.Clone(whole)
	damaged[len(damaged)-8] ^= 0xff // CRC-32
	for name, data := range map[string][]byte{"cut off": whole[:len(whole)/2], "bad checksum": damaged} {
		if _, err := Entries(data, "sheet.txt.gz", DefaultLimits()); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: Entries %v, want ErrBroken", name, err)
		}
		if _, err := ExtractEntry(t.Context(), data, "sheet.txt.gz", "sheet.txt", DefaultLimits()); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: ExtractEntry %v, want ErrBroken", name, err)
		}
	}
}
