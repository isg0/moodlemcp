// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"errors"
	"image"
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
	b = append(b, 0xff, sof, byte(n>>8), byte(n), 8, byte(h>>8), byte(h), byte(w>>8), byte(w), byte(len(hv)))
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
		data, err := os.ReadFile(filepath.Join("testdata", name))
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
