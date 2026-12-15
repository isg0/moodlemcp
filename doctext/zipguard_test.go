// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/zip"
	"bytes"
	"errors"
	"hash/crc32"
	"testing"
)

// rawZip is a zip with one stored entry whose header the test writes as
// it likes: a wrong checksum or an unknown compression method.
func rawZip(t *testing.T, name string, method uint16, body []byte, crc uint32) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.CreateRaw(&zip.FileHeader{Name: name, Method: method, CRC32: crc,
		CompressedSize64: uint64(len(body)), UncompressedSize64: uint64(len(body))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A damaged Office file reads as ErrBroken, never as text: an entry whose
// content does not match its checksum, and an entry packed with a method
// no reader knows. An entry larger than one stream may be, or than what
// is left of the total, is ErrTooLarge before it is unpacked.
func TestZipEntriesThatCannotBeRead(t *testing.T) {
	t.Parallel()
	doc := []byte(`<w:document><w:body><w:p><w:r><w:t>Hallo</w:t></w:r></w:p></w:body></w:document>`)
	if d, err := Extract(t.Context(), rawZip(t, "word/document.xml", zip.Store, doc, crc32.ChecksumIEEE(doc)), "ok.docx", "", DefaultLimits()); err != nil || d.Units() == 0 {
		t.Fatalf("the well-formed stand-in does not read: %v", err)
	}
	if _, err := Extract(t.Context(), rawZip(t, "word/document.xml", zip.Store, doc, crc32.ChecksumIEEE(doc)+1), "crc.docx", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("wrong checksum: %v", err)
	}
	if _, err := Extract(t.Context(), rawZip(t, "word/document.xml", 99, doc, crc32.ChecksumIEEE(doc)), "method.docx", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("unknown method: %v", err)
	}
	stream := DefaultLimits()
	stream.MaxStream = int64(len(doc) - 1)
	if _, err := Extract(t.Context(), zipOf(t, "word/document.xml", string(doc)), "stream.docx", "", stream); !errors.Is(err, ErrTooLarge) {
		t.Errorf("entry over MaxStream: %v", err)
	}
	total := DefaultLimits()
	total.MaxUncompressed = int64(len(doc) - 1)
	if _, err := Extract(t.Context(), zipOf(t, "word/document.xml", string(doc)), "total.docx", "", total); !errors.Is(err, ErrTooLarge) {
		t.Errorf("entry over what is left of MaxUncompressed: %v", err)
	}
}
