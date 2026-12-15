// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"
)

// blackPNG is a PNG of w × h black pixels with 16 bits per channel
// (RGBA): a few hundred kilobytes that decode to w*h*8 bytes. Its image
// data is all zero bytes (each row a filter byte 0 and its pixels), so
// one compressed megabyte of zeros, cut at a flush, is repeated instead
// of compressing hundreds of megabytes (minutes under the race
// detector); zlib's checksum of n zeros is (n mod 65521)<<16 | 1.
func blackPNG(t testing.TB, w, h int) []byte {
	t.Helper()
	var out bytes.Buffer
	chunk := func(kind string, data []byte) {
		_ = binary.Write(&out, binary.BigEndian, uint32(len(data))) //nolint:gosec // G115: test chunks are small.
		crc := crc32.NewIEEE()
		_, _ = crc.Write([]byte(kind))
		_, _ = crc.Write(data)
		out.WriteString(kind)
		out.Write(data)
		_ = binary.Write(&out, binary.BigEndian, crc.Sum32())
	}
	out.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w)) //nolint:gosec // G115: test sizes are small.
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h)) //nolint:gosec // G115: test sizes are small.
	ihdr[8], ihdr[9] = 16, 6                        // 16 bits, RGBA
	chunk("IHDR", ihdr)
	n := (1 + w*8) * h
	const block = 1 << 20
	var raw bytes.Buffer
	z, err := flate.NewWriter(&raw, flate.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	zeros := make([]byte, block)
	// cut writes p and flushes: the compressed bytes of p.
	cut := func(p []byte) []byte {
		start := raw.Len()
		_, _ = z.Write(p)
		if err := z.Flush(); err != nil {
			t.Fatal(err)
		}
		return raw.Bytes()[start:]
	}
	idat := []byte{0x78, 0xda} // zlib header, best compression
	idat = append(idat, cut(zeros[:1])...)
	if q := (n - 1) / block; q > 0 {
		// Compressed after one zero, the block refers to nothing
		// before it but that zero, so it repeats as it is.
		one := slices.Clone(cut(zeros))
		for range q {
			idat = append(idat, one...)
		}
	}
	idat = append(idat, cut(zeros[:(n-1)%block])...)
	start := raw.Len()
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	idat = append(idat, raw.Bytes()[start:]...)
	idat = binary.BigEndian.AppendUint32(idat, uint32(n%65521)<<16|1) //nolint:gosec // G115: below 65521.
	chunk("IDAT", idat)
	chunk("IEND", nil)
	return out.Bytes()
}

// A picture within the pixel cap whose decoded bytes are not (7000 ×
// 7000 pixels of 16-bit RGBA: 392 MB from a 400 KB file) is refused as
// too large before it is decoded.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestDownscaleRefusesTooManyDecodedBytes(t *testing.T) {
	data := blackPNG(t, 7000, 7000)
	within(t, func(ctx context.Context) {
		if _, _, _, _, err := DownscaleContext(ctx, data, 1024); !errors.Is(err, ErrTooLarge) {
			t.Errorf("err %v, want ErrTooLarge", err)
		}
	})
}

// A picture of 16 bits per channel within the caps is still shrunk (the
// larger one has a repeated block of zeros, as the 7000 × 7000 one).
func TestDownscaleShrinksA16BitPicture(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{400, 200}, {1200, 600}} {
		data := blackPNG(t, size[0], size[1])
		if img, err := png.Decode(bytes.NewReader(data)); err != nil || img.Bounds().Dx() != size[0] {
			t.Fatalf("%v: generated picture %v", size, err)
		}
		if _, _, w, h, err := DownscaleContext(t.Context(), data, 100); err != nil || w != 100 || h != 50 {
			t.Errorf("%v: %d×%d %v", size, w, h, err)
		}
	}
}

// The decoded bytes of a picture follow its color model: the bytes per
// pixel the standard decoders hold it in.
func TestDecodedBytesFollowTheColorModel(t *testing.T) {
	t.Parallel()
	pal := color.Palette{color.Black, color.White}
	for _, c := range []struct {
		img  image.Image
		want int64
	}{
		{image.NewGray(image.Rect(0, 0, 10, 10)), 100},
		{image.NewGray16(image.Rect(0, 0, 10, 10)), 200},
		{image.NewPaletted(image.Rect(0, 0, 10, 10), pal), 100},
		{image.NewNRGBA(image.Rect(0, 0, 10, 10)), 400},
		{image.NewRGBA64(image.Rect(0, 0, 10, 10)), 800},
		{image.NewNRGBA64(image.Rect(0, 0, 10, 10)), 800},
	} {
		var b bytes.Buffer
		if err := png.Encode(&b, c.img); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := image.DecodeConfig(&b)
		if err != nil {
			t.Fatal(err)
		}
		if got := decodedBytes(cfg); got != c.want {
			t.Errorf("%T: %d bytes, want %d", c.img, got, c.want)
		}
	}
	for m, want := range map[color.Model]int64{
		color.YCbCrModel: 300, color.CMYKModel: 400, color.AlphaModel: 100, color.Alpha16Model: 200, color.RGBAModel: 400,
	} {
		if got := decodedBytes(image.Config{ColorModel: m, Width: 10, Height: 10}); got != want {
			t.Errorf("%v: %d bytes, want %d", m, got, want)
		}
	}
}
