// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// Windows Notepad saves a file as "UTF-8 with BOM": a submission saved
// empty is the three BOM bytes and nothing else, and a short answer is
// the BOM and the text. The BOM is never text: the empty file reads as
// empty (no stray U+FEFF that a user would see as an invisible
// character), and the answer starts with its first letter.
func TestNotepadByteOrderMark(t *testing.T) {
	t.Parallel()
	if got := toUTF8([]byte("\xef\xbb\xbf")); got != "" {
		t.Errorf("BOM only: %q", got)
	}
	d := get(t, []byte("\xef\xbb\xbfAnswer: 42\r\n"), "answer.txt")
	if got := readAll(t, d); strings.ContainsRune(got, '\ufeff') || !strings.HasPrefix(got, "Answer: 42") {
		t.Errorf("BOM and text: %q", got)
	}
	d, err := Extract(t.Context(), []byte("\xef\xbb\xbf"), "empty.txt", "", DefaultLimits())
	if err != nil {
		t.Fatalf("BOM only file: %v", err)
	}
	for _, l := range d.lines {
		if strings.TrimSpace(l.text) != "" {
			t.Errorf("BOM only file has text: %+v", d.lines)
		}
	}
}
