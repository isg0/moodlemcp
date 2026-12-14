// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

// Exercises under explicit headings: a sheet whose Markdown headings name
// the sheet and one exercise gets the others (and their subtasks) one
// level below the sheet, as siblings of the named exercise.
func TestExercisesUnderHeadings(t *testing.T) {
	t.Parallel()
	md := "# Übungsblatt 3\nIntro.\n## Aufgabe 1: Mengen\na) Zeige x.\nb) Zeige y.\nAufgabe 2 (4 Punkte)\na) Rechne.\n" +
		"Text.\n# Anhang\nAufgabe 3\n"
	d := get(t, []byte(md), "blatt.md")
	got := outlineOf(d)
	for _, want := range []string{"1:Übungsblatt 3@1-", "2:Aufgabe 1: Mengen@3-", "3:a)", "2:Aufgabe 2 (4 Punkte)@6-", "1:Anhang@", "2:Aufgabe 3@"} {
		if !strings.Contains(got, want) {
			t.Errorf("outline lacks %q:\n%s", want, got)
		}
	}
	// A bookmark to a page without text points at the next page with
	// text; one past the last is left out.
	p := &pdfB{}
	buildPDF(t, p, helv, false, textOps("Title"), "", textOps("Chapter text"))
	o1, b1, b2 := p.add(""), p.add(""), p.add("")
	p.set(o1, fmt.Sprintf("<< /First %d 0 R >>", b1))
	p.set(b1, fmt.Sprintf("<< /Title (Empty page) /Dest [1 /Fit] /Next %d 0 R >>", b2))
	p.set(b2, "<< /Title (Nowhere) /Dest [9 /Fit] >>")
	p.set(1, fmt.Sprintf("<< /Type /Catalog /Pages 2 0 R /Outlines %d 0 R >>", o1))
	if got := outlineOf(extract(t, p.bytes(1))); !strings.Contains(got, "Empty page@3") || strings.Contains(got, "Nowhere") {
		t.Errorf("bookmarks %q", got)
	}
}

// Tar archives within the limits: entries past MaxEntries or MaxStream,
// a damaged archive.
func TestTarLimits(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for i := range 3 {
		_ = tw.WriteHeader(&tar.Header{Name: fmt.Sprintf("f%d.txt", i), Mode: 0o600, Size: 4, Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte("abcd"))
	}
	_ = tw.Close()
	lim := DefaultLimits()
	lim.MaxEntries = 2
	if _, err := Entries(b.Bytes(), "a.tar", lim); !errors.Is(err, ErrTooLarge) {
		t.Errorf("entries: %v", err)
	}
	lim = DefaultLimits()
	lim.MaxStream = 2
	if _, err := ExtractEntry(t.Context(), b.Bytes(), "a.tar", "f1.txt", lim); !errors.Is(err, ErrTooLarge) {
		t.Errorf("stream: %v", err)
	}
	if es, err := Entries(b.Bytes(), "a.tar", DefaultLimits()); err != nil || len(es) != 3 {
		t.Errorf("tar %v %v", es, err)
	}
	if _, err := Entries(append(bytes.Repeat([]byte{'x'}, 600), b.Bytes()...), "a.tar", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("damaged: %v", err)
	}
	if _, err := Entries([]byte("not a zip"), "a.zip", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("damaged zip: %v", err)
	}
}

// Image sizes from the headers of WebP's three forms; JPEG stays JPEG
// when downscaled; damaged or huge images are refused.
func TestImageFormats(t *testing.T) {
	t.Parallel()
	vp8 := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 \x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"), 0x40, 0x01, 0xf0, 0x00)
	if got, err := ImageInfo(vp8); err != nil || got.Width != 320 || got.Height != 240 {
		t.Errorf("vp8 %+v %v", got, err)
	}
	// VP8L: width-1 = 99 (14 bits), height-1 = 49.
	bits := uint32(99) | uint32(49)<<14
	vp8l := binary.LittleEndian.AppendUint32([]byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f"), bits)
	vp8l = append(vp8l, 0, 0, 0, 0, 0)
	if got, err := ImageInfo(vp8l); err != nil || got.Width != 100 || got.Height != 50 {
		t.Errorf("vp8l %+v %v", got, err)
	}
	if _, _, ok := webpSize([]byte("RIFF\x00\x00\x00\x00WEBPXXXX" + strings.Repeat("\x00", 20))); ok {
		t.Error("an unknown WebP chunk has a size")
	}
	var jb bytes.Buffer
	_ = jpeg.Encode(&jb, image.NewGray(image.Rect(0, 0, 300, 100)), nil)
	out, mime, w2, h2, err := Downscale(jb.Bytes(), 150)
	if err != nil || mime != "image/jpeg" || w2 != 150 || h2 != 50 || len(out) == 0 {
		t.Errorf("jpeg %s %d×%d %v", mime, w2, h2, err)
	}
	if _, _, _, _, err := Downscale(jb.Bytes()[:len(jb.Bytes())-40], 150); !errors.Is(err, ErrBroken) {
		t.Errorf("cut jpeg: %v", err)
	}
	// A PNG header that claims 100000×100000 pixels.
	ihdr := []byte("IHDR\x00\x01\x86\xa0\x00\x01\x86\xa0\x08\x00\x00\x00\x00")
	huge := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d"), ihdr...)
	huge = binary.BigEndian.AppendUint32(huge, crc32.ChecksumIEEE(ihdr))
	if _, _, _, _, err := Downscale(huge, 100); !errors.Is(err, ErrTooLarge) {
		t.Errorf("huge: %v", err)
	}
}
