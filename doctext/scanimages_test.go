// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"testing"
)

// A phone scanner app saves an A4 exercise sheet at 150 dpi (1240 × 1754
// pixels) as a JPEG with 4:2:0 chroma subsampling, and some scanners
// save gray pages with the one component marked 2 × 2. Neither size is a
// multiple of 16, so the decoder pads to whole blocks; the memory
// estimate that decides whether the photo is shrunk or refused counts
// exactly the padded planes (and, progressive, the coefficients of
// every block), not more and not less.
func TestScannedPageJPEGMemory(t *testing.T) {
	t.Parallel()
	ycc := image.Config{ColorModel: color.YCbCrModel, Width: 1240, Height: 1754}
	gray := image.Config{ColorModel: color.GrayModel, Width: 1240, Height: 1754}
	// 4:2:0: 78 × 110 blocks of 16 × 16 pixels, three planes of 64*4 bytes per block.
	planes := int64(3 * 64 * 2 * 78 * 2 * 110)
	for _, c := range []struct {
		name string
		data []byte
		cfg  image.Config
		want int64
	}{
		{"baseline 4:2:0", jpegHeader(0xc0, 1240, 1754, 0x22, 0x11, 0x11), ycc, planes},
		// Coefficients: 256 bytes per 8 × 8 block, 4 + 1 + 1 blocks per 16 × 16.
		{"progressive 4:2:0", jpegHeader(0xc2, 1240, 1754, 0x22, 0x11, 0x11), ycc, planes + 256*78*110*6},
		// One component decodes at 1 × 1 whatever it says: 155 × 220 blocks of 8 × 8.
		{"gray marked 2x2", jpegHeader(0xc0, 1240, 1754, 0x22), gray, 64 * 155 * 220},
	} {
		if got := jpegDecodedBytes(c.data, c.cfg); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// A phone photo whose upload broke off inside its Exif header: the
// header's segment says it is longer than the data. Reading the frame
// header gives up without looking past the end of the data, which may
// be the end of its memory too.
func TestPhotoCutOffInItsExifHeader(t *testing.T) {
	t.Parallel()
	exif := []byte{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x40, 'E', 'x', 'i', 'f', 0, 0}
	for cut := range 5 {
		b := append(bytes.Clone(exif), make([]byte, 0x40-8-cut)...)
		b = b[:len(b):len(b)]
		if _, ok := jpegFrameOf(b); ok {
			t.Errorf("cut %d: frame header found", cut)
		}
	}
}

// pngHead is a PNG of only its signature and IHDR chunk: w × h pixels of
// the bit depth and color type given. Its size reads; decoding fails.
func pngHead(w, h int, depth, colorType byte) []byte {
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w)) //nolint:gosec // G115: test sizes fit 32 bits.
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h)) //nolint:gosec // G115: test sizes fit 32 bits.
	ihdr[8], ihdr[9] = depth, colorType
	_ = binary.Write(&out, binary.BigEndian, uint32(13))
	crc := crc32.NewIEEE()
	_, _ = crc.Write([]byte("IHDR"))
	_, _ = crc.Write(ihdr)
	out.WriteString("IHDR")
	out.Write(ihdr)
	_ = binary.Write(&out, binary.BigEndian, crc.Sum32())
	return out.Bytes()
}

// A gray A3 page scanned at 600 dpi (7016 × 9921 pixels, about 70
// million) as an 8-bit PNG: its decoded bytes (one per pixel) are well
// within MaxDecodedBytes, but its pixel count is over maxPixels, so it
// is refused up front as too large instead of being decoded. A gray A4
// page at 300 dpi passes the size check (and fails at decoding here,
// as the test file has no image data).
func TestHighResolutionGrayScan(t *testing.T) {
	t.Parallel()
	if _, _, _, _, err := Downscale(pngHead(7016, 9921, 8, 0), 1568); !errors.Is(err, ErrTooLarge) {
		t.Errorf("600 dpi A3: %v, want ErrTooLarge", err)
	}
	if _, _, _, _, err := Downscale(pngHead(2480, 3508, 8, 0), 1568); !errors.Is(err, ErrBroken) {
		t.Errorf("300 dpi A4: %v, want ErrBroken", err)
	}
}
