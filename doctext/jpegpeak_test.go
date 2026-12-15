// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// jpegHeader is a JPEG of only its markers up to the frame header: SOI,
// a JFIF header (after which the standard decoder reads the size from
// the frame header alone), a frame header (marker sof: 0xc0 baseline, 0xc2 progressive) of w × h
// pixels whose components have the sampling factors hv, and EOI. The
// size check reads no more; decoding it fails.
func jpegHeader(sof byte, w, h int, hv ...byte) []byte {
	b := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0}
	n := 8 + 3*len(hv)
	b = append(b, 0xff, sof, byte(n>>8), byte(n), 8, byte(h>>8), byte(h), byte(w>>8), byte(w), byte(len(hv))) //nolint:gosec // G115: JPEG header fields take the low bytes; test sizes fit 16 bits.
	for i, f := range hv {
		b = append(b, byte(i+1), f, 0)
	}
	return append(b, 0xff, 0xd9)
}

// A JPEG is refused before decoding when the decoder would hold more
// than MaxDecodedBytes: a progressive one keeps the coefficients of
// every block (about 4 bytes per pixel and component) on top of the
// picture, and one of four components decodes into YCbCr and black
// planes and then CMYK. The same sizes as baseline pictures with fewer
// components pass the check (and fail only at decoding: no scan data).
func TestJPEGDecodedMemoryCountsCoefficientsAndCMYK(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		data []byte
		want error
	}{
		// 5000 × 5000 YCbCr 4:4:4: 75 MB of planes, 300 MB more of coefficients.
		{"progressive YCbCr", jpegHeader(0xc2, 5000, 5000, 0x11, 0x11, 0x11), ErrTooLarge},
		{"baseline YCbCr", jpegHeader(0xc0, 5000, 5000, 0x11, 0x11, 0x11), ErrBroken},
		// 8000 × 6000 gray: 48 MB, and 192 MB more progressive.
		{"progressive gray", jpegHeader(0xc2, 8000, 6000, 0x11), ErrTooLarge},
		{"baseline gray", jpegHeader(0xc0, 8000, 6000, 0x11), ErrBroken},
		// 6000 × 6000 CMYK: 144 MB as CMYK alone, 288 MB with its planes.
		{"baseline CMYK", jpegHeader(0xc0, 6000, 6000, 0x11, 0x11, 0x11, 0x11), ErrTooLarge},
		{"progressive CMYK 4:2:0", jpegHeader(0xc2, 4000, 3000, 0x22, 0x11, 0x11, 0x22), ErrTooLarge},
		{"baseline CMYK small", jpegHeader(0xc0, 3000, 3000, 0x11, 0x11, 0x11, 0x11), ErrBroken},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if _, _, _, _, err := Downscale(c.data, 512); !errors.Is(err, c.want) {
				t.Errorf("Downscale: %v, want %v", err, c.want)
			}
		})
	}
}

// The estimate is at least what decoding real JPEGs allocates, for
// progressive YCbCr, gray and CMYK and a baseline CMYK picture. It runs
// alone (not parallel) so that no other test's allocations count.
func TestJPEGDecodedMemoryCoversTheDecoder(t *testing.T) { //nolint:paralleltest // measures the allocations of one decode.
	for _, name := range []string{"progressive444.jpg", "progressivegray.jpg", "progressivecmyk.jpg", "baselinecmyk.jpg"} {
		data, err := os.ReadFile(filepath.Join("testdata", name)) //nolint:gosec // G304: a fixed test file.
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpegConfig(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f, ok := jpegFrameOf(data); !ok || f.progressive != (name != "baselinecmyk.jpg") {
			t.Fatalf("%s: frame %+v %v", name, f, ok)
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		runtime.ReadMemStats(&after)
		used := int64(after.TotalAlloc - before.TotalAlloc) //nolint:gosec // G115: a few megabytes.
		// The decoder's own buffers (Huffman tables, the reader) are
		// a fixed few kilobytes on top of the pictures.
		if est := jpegDecodedBytes(data, cfg) + 64<<10; est < used {
			t.Errorf("%s: estimate %d < allocated %d", name, est, used)
		}
		if _, _, _, _, err := Downscale(data, 64); err != nil {
			t.Errorf("%s: Downscale: %v", name, err)
		}
	}
}

func jpegConfig(data []byte) (image.Config, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return cfg, err
}

// The frame header is found past fill bytes, markers without a length
// and other segments; a file without one, or a broken one, counts as the
// largest case (24 bytes a pixel). An RGB JPEG (components named R, G,
// B) is converted to RGBA after decoding: 4 bytes a pixel more.
func TestJPEGFrameHeader(t *testing.T) {
	t.Parallel()
	soi, eoi := []byte{0xff, 0xd8}, []byte{0xff, 0xd9}
	sof := []byte{0xff, 0xc2, 0, 11, 8, 0, 16, 0, 16, 1, 1, 0x11, 0}
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}
	for name, c := range map[string]struct {
		data []byte
		ok   bool
	}{
		"fill, restart and TEM markers, a comment": {cat(soi, []byte{0xff, 0xff, 0xd0, 0xff, 0x01, 0xff, 0xfe, 0, 4, 'h', 'i'}, sof, eoi), true},
		"no SOI":                {cat([]byte{0xff, 0xd9}, sof), false},
		"no marker byte":        {cat(soi, []byte{0x00, 0xc2, 0, 0}, sof), false},
		"segment past the end":  {cat(soi, []byte{0xff, 0xfe, 0x7f, 0xff}, sof), false},
		"segment length 1":      {cat(soi, []byte{0xff, 0xfe, 0, 1}, sof), false},
		"short frame header":    {cat(soi, []byte{0xff, 0xc0, 0, 5, 8, 0, 16}, eoi), false},
		"five components":       {cat(soi, []byte{0xff, 0xc0, 0, 8, 8, 0, 16, 0, 16, 5}, eoi), false},
		"components cut off":    {cat(soi, []byte{0xff, 0xc0, 0, 11, 8, 0, 16, 0, 16, 3, 1, 0x11, 0}, eoi), false},
		"scan before the frame": {cat(soi, []byte{0xff, 0xda, 0, 2}, sof), false},
		"end before the frame":  {cat(soi, eoi, sof), false},
		"nothing after SOI":     {soi, false},
	} {
		if f, ok := jpegFrameOf(c.data); ok != c.ok || ok && (!f.progressive || len(f.comps) != 1) {
			t.Errorf("%s: %+v %v", name, f, ok)
		}
	}
	cfg := image.Config{ColorModel: color.YCbCrModel, Width: 100, Height: 10}
	if got := jpegDecodedBytes(cat(soi, eoi), cfg); got != 100*10*24 {
		t.Errorf("no frame header: %d", got)
	}
	rgb := cat(soi, []byte{0xff, 0xc0, 0, 17, 8, 0, 16, 0, 16, 3, 'R', 0x11, 0, 'G', 0x11, 0, 'B', 0x11, 0}, eoi)
	if got := jpegDecodedBytes(rgb, image.Config{ColorModel: color.RGBAModel, Width: 16, Height: 16}); got != 16*16*(3+4) {
		t.Errorf("RGB: %d", got)
	}
}
