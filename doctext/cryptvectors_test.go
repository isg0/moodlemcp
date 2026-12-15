// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Real encrypted files, made by qpdf 12.4 from one plain page with a
// bookmark (empty user password, owner password "owner"):
//
//	qpdf --object-streams=disable --compress-streams=n --allow-weak-crypto \
//	  --encrypt --user-password= --owner-password=owner --bits=B [opts] -- plain.pdf out.pdf
//
// r2: --bits=40 (R2, RC4 40-bit); r3: --bits=128 --use-aes=n (R3, RC4
// 128-bit); r4rc4: the same with --force-V4 (R4, crypt filter /V2);
// r4meta: --bits=128 --use-aes=y --cleartext-metadata (R4, AES-128,
// EncryptMetadata false); r5: --bits=256 --force-R5; r6: --bits=256.
// The keys come from qpdf, not from this reader, so each file checks the
// key derivation and the decryption of its revision against the spec.
func TestPDFEncryptedFilesFromQPDF(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"r2", "r3", "r4rc4", "r4meta", "r5", "r6"} {
		data, err := os.ReadFile("testdata/qpdf-" + name + ".pdf") //nolint:gosec // G304: a fixed test file.
		if err != nil {
			t.Fatal(err)
		}
		d, err := Extract(t.Context(), data, name+".pdf", "", DefaultLimits())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := readAll(t, d); !strings.Contains(got, "Locked text in a real file") || d.Partial {
			t.Errorf("%s: %q notes %q", name, got, d.Notes)
		}
		// The bookmark title is an encrypted string.
		if got := outlineOf(d); !strings.Contains(got, "Secret chapter") {
			t.Errorf("%s: outline %q", name, got)
		}
	}
	// Without the trailer's /ID an RC4 file does not open (and does not
	// panic).
	data, err := os.ReadFile("testdata/qpdf-r3.pdf")
	if err != nil {
		t.Fatal(err)
	}
	noID := regexp.MustCompile(`/ID \[[^\]]*\]`).ReplaceAllFunc(data, func(b []byte) []byte { return bytes.Repeat([]byte(" "), len(b)) })
	if bytes.Equal(noID, data) {
		t.Fatal("no /ID in the file")
	}
	if _, err := Extract(t.Context(), noID, "x.pdf", "", DefaultLimits()); !errors.Is(err, ErrEncrypted) {
		t.Errorf("no ID: %v", err)
	}
}

// AES-CBC with PKCS#7 padding round-trips exactly: plaintexts shorter
// than a block, a block long (a full padding block) and longer.
func TestPDFAESPadding(t *testing.T) {
	t.Parallel()
	key := []byte("0123456789abcdef")
	for _, n := range []int{0, 1, 15, 16, 17, 31, 32, 33} {
		pt := bytes.Repeat([]byte("p"), n)
		if got := aesCBC(key, aesEncrypt(key, pt)); !bytes.Equal(got, pt) {
			t.Errorf("%d bytes: %q", n, got)
		}
	}
	// A last byte that is no valid padding is kept as it is.
	for _, last := range []byte{0, 17} {
		pt := append(bytes.Repeat([]byte("q"), 15), last)
		ct := aesEncrypt(key, pt)
		// aesEncrypt pads a full block; drop it to leave the bad byte last.
		if got := aesCBC(key, ct[:len(ct)-16]); !bytes.Equal(got, pt) {
			t.Errorf("last byte %d: %q", last, got)
		}
	}
}
