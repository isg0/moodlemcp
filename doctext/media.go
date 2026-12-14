// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"path"
	"strings"
)

// Archives

// Entry is a file in an archive.
type Entry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	// Kind is what the entry would be read as (Detect), "" when it holds
	// no text.
	Kind string `json:"kind,omitempty"`
}

// ErrNoEntry is the error of an entry the archive does not have.
var ErrNoEntry = errors.New("the archive has no entry of this name; ask for the outline to see its entries")

// isTar tells whether a name is a tar archive, gzip-packed or not.
func isTar(name string) (tarred, gzipped bool) {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return true, true
	case strings.HasSuffix(n, ".tar"):
		return true, false
	}
	return false, false
}

// walkArchive calls fn for each regular file of a zip or tar archive with
// a function that reads it within the limits; fn returns false to stop.
func walkArchive(data []byte, name string, lim Limits, fn func(e Entry, read func() ([]byte, error)) bool) error {
	if tarred, gz := isTar(name); tarred {
		var r io.Reader = bytes.NewReader(data)
		if gz {
			zr, err := gzip.NewReader(r)
			if err != nil {
				return ErrBroken
			}
			r = io.LimitReader(zr, lim.MaxUncompressed)
		}
		tr := tar.NewReader(r)
		for n := 0; ; n++ {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return ErrBroken
			}
			if lim.MaxEntries > 0 && n >= lim.MaxEntries {
				return ErrTooLarge
			}
			if h.Typeflag != tar.TypeReg {
				continue
			}
			e := Entry{Name: h.Name, Size: h.Size, Kind: Detect(h.Name, "", nil)}
			if !fn(e, func() ([]byte, error) {
				if h.Size > lim.MaxStream {
					return nil, ErrTooLarge
				}
				b, err := io.ReadAll(io.LimitReader(tr, lim.MaxStream+1))
				if err != nil || int64(len(b)) > lim.MaxStream {
					return nil, ErrTooLarge
				}
				return b, nil
			}) {
				return nil
			}
		}
	}
	a, err := openArchive(data, lim)
	if err != nil {
		return err
	}
	for _, f := range a.z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		e := Entry{Name: f.Name, Size: int64(f.UncompressedSize64), Kind: Detect(f.Name, "", nil)} //nolint:gosec // G115: sizes in a zip directory are below 2^63.
		if !fn(e, func() ([]byte, error) { return a.read(strings.TrimPrefix(f.Name, "/")) }) {
			return nil
		}
	}
	return nil
}

// readArchive lists the entries of an archive, one line each.
func readArchive(ctx context.Context, data []byte, name string, lim Limits) (*Doc, error) {
	b := newBuilder(ctx, KindArchive, UnitLine, lim)
	err := walkArchive(data, name, lim, func(e Entry, _ func() ([]byte, error)) bool {
		kind := e.Kind
		if kind == "" {
			kind = "binary"
		}
		b.add(e.Name+"\t"+itoa(int(e.Size))+" bytes\t"+kind, 0, 0)
		return !b.stop()
	})
	if err != nil && len(b.d.lines) == 0 {
		return nil, err
	}
	return b.finish(), nil
}

// Entries lists the files of a zip or tar archive (.zip, .tar, .tar.gz,
// .tgz by name).
func Entries(data []byte, name string, lim Limits) ([]Entry, error) {
	var out []Entry
	err := walkArchive(data, name, lim, func(e Entry, _ func() ([]byte, error)) bool {
		out = append(out, e)
		return true
	})
	return out, err
}

// ExtractEntry reads one entry of an archive through Extract.
func ExtractEntry(ctx context.Context, data []byte, name, entry string, lim Limits) (*Doc, error) {
	var got []byte
	found := false
	err := walkArchive(data, name, lim, func(e Entry, read func() ([]byte, error)) bool {
		if e.Name != entry && strings.TrimPrefix(e.Name, "./") != strings.TrimPrefix(entry, "./") {
			return true
		}
		found = true
		var err error
		got, err = read()
		if err != nil {
			got = nil
		}
		return false
	})
	switch {
	case err != nil:
		return nil, err
	case !found:
		return nil, ErrNoEntry
	case got == nil:
		return nil, ErrTooLarge
	}
	if k := Detect(entry, "", got); k == KindArchive {
		// No archives in archives: one level is enough for exercise
		// templates and keeps the limits simple.
		return nil, ErrUnsupported
	}
	return Extract(ctx, got, path.Base(entry), "", lim)
}

// Images

// Image describes an image file.
type Image struct {
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ImageTokens estimates the model tokens of an image of w × h pixels.
func ImageTokens(w, h int) int { return (w*h + 749) / 750 }

// maxPixels bounds the images decoded (a decompression bomb guard).
const maxPixels = 50_000_000

// ImageInfo reads the format and size of a PNG, JPEG, GIF or WebP image
// without decoding it.
func ImageInfo(data []byte) (Image, error) {
	if w, h, ok := webpSize(data); ok {
		return Image{Format: "webp", Width: w, Height: h}, nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Image{}, ErrUnsupported
	}
	return Image{Format: format, Width: cfg.Width, Height: cfg.Height}, nil
}

// webpSize reads the size from a WebP header (VP8, VP8L, VP8X).
func webpSize(b []byte) (w, h int, ok bool) {
	if len(b) < 30 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	le24 := func(p []byte) int { return int(p[0]) | int(p[1])<<8 | int(p[2])<<16 }
	switch string(b[12:16]) {
	case "VP8X":
		return 1 + le24(b[24:27]), 1 + le24(b[27:30]), true
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(b[26:28]) & 0x3fff), int(binary.LittleEndian.Uint16(b[28:30]) & 0x3fff), true
	case "VP8L":
		b0, b1, b2, b3 := int(b[21]), int(b[22]), int(b[23]), int(b[24])
		return 1 + (b0 | (b1&0x3f)<<8), 1 + (b1>>6 | b2<<2 | (b3&0xf)<<10), true
	}
	return 0, 0, false
}

// Downscale decodes a PNG, JPEG or GIF image and shrinks it with a box
// filter so its long side is at most maxSide pixels (never enlarged). It
// returns PNG for PNG and GIF, JPEG for JPEG.
func Downscale(data []byte, maxSide int) (out []byte, mime string, w, h int, err error) {
	info, err := ImageInfo(data)
	if err != nil || info.Format == "webp" {
		return nil, "", 0, 0, ErrUnsupported
	}
	if info.Width*info.Height > maxPixels || info.Width <= 0 || info.Height <= 0 {
		return nil, "", 0, 0, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", 0, 0, ErrBroken
	}
	img := boxScale(src, maxSide)
	var buf bytes.Buffer
	if info.Format == "jpeg" {
		err, mime = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}), "image/jpeg"
	} else {
		err, mime = png.Encode(&buf, img), "image/png"
	}
	if err != nil {
		return nil, "", 0, 0, ErrBroken
	}
	b := img.Bounds()
	return buf.Bytes(), mime, b.Dx(), b.Dy(), nil
}

// boxScale shrinks an image by averaging the source pixels under each
// target pixel.
func boxScale(src image.Image, maxSide int) image.Image {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	long := max(sw, sh)
	if long <= maxSide || maxSide <= 0 {
		return src
	}
	dw, dh := max(1, sw*maxSide/long), max(1, sh*maxSide/long)
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := sb.Min.Y+y*sh/dh, sb.Min.Y+max((y+1)*sh/dh, y*sh/dh+1)
		for x := range dw {
			x0, x1 := sb.Min.X+x*sw/dw, sb.Min.X+max((x+1)*sw/dw, x*sw/dw+1)
			var r, g, b, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
					r += uint64(c.R)
					g += uint64(c.G)
					b += uint64(c.B)
					a += uint64(c.A)
					n++
				}
			}
			dst.SetNRGBA(x, y, color.NRGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: uint8(a / n)}) //nolint:gosec // G115: averages of 8-bit values stay below 256.
		}
	}
	return dst
}

// gif decoding is registered by importing it.
var _ = gif.Decode
