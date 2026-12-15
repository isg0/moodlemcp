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
	"math"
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

// ErrImageFormat is the error of an image in a format this package
// cannot decode (BMP, WebP). It is an ErrUnsupported too.
var ErrImageFormat error = imageFormatError{}

type imageFormatError struct{}

func (imageFormatError) Error() string {
	return "this image format cannot be downscaled; only PNG, JPEG and GIF images can"
}

// Is makes an ErrImageFormat an ErrUnsupported.
func (imageFormatError) Is(target error) bool { return target == ErrUnsupported }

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

// gzipped tells whether a name is a gzip-packed single file ("a.txt.gz")
// and names that file.
func gzipped(name string) (inner string, ok bool) {
	base := path.Base(name)
	if tarred, _ := isTar(name); tarred || !strings.HasSuffix(strings.ToLower(base), ".gz") {
		return "", false
	}
	return base[:len(base)-len(".gz")], true
}

// walkArchive calls fn for each regular file of a zip or tar archive (a
// gzip file is an archive of one file) with a function that reads it
// within the limits; fn returns false to stop.
func walkArchive(data []byte, name string, lim Limits, fn func(e Entry, read func() ([]byte, error)) bool) error {
	if inner, ok := gzipped(name); ok {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return ErrBroken
		}
		limit := lim.MaxStream
		if limit <= 0 {
			limit = math.MaxInt64 - 1
		}
		b, err := io.ReadAll(io.LimitReader(zr, limit+1))
		switch {
		case int64(len(b)) > limit:
			return ErrTooLarge
		case err != nil:
			return ErrBroken
		}
		fn(Entry{Name: inner, Size: int64(len(b)), Kind: Detect(inner, "", nil)}, func() ([]byte, error) { return b, nil })
		return nil
	}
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
// .tgz by name); a gzip file (.gz) is an archive of one file.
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

// MaxDecodedBytes bounds the memory a decoded image takes: a picture of
// 16 bits per channel within maxPixels takes up to 400 MB. A host that
// weighs reads by their memory can reserve this much for a picture it
// shrinks.
const MaxDecodedBytes = 200 << 20

// decodedBytes is the memory the standard decoders hold a picture of
// cfg in: its pixels times the bytes per pixel of its color model (8,
// the largest, for a model not listed; YCbCr counted at 3 bytes, as
// without chroma subsampling).
func decodedBytes(cfg image.Config) int64 {
	per := int64(8)
	if _, ok := cfg.ColorModel.(color.Palette); ok {
		per = 1
	} else {
		switch cfg.ColorModel {
		case color.GrayModel, color.AlphaModel:
			per = 1
		case color.Gray16Model, color.Alpha16Model:
			per = 2
		case color.YCbCrModel:
			per = 3
		case color.RGBAModel, color.NRGBAModel, color.CMYKModel:
			per = 4
		}
	}
	return int64(cfg.Width) * int64(cfg.Height) * per
}

// jpegDecodedBytes is the memory the standard JPEG decoder holds a
// picture in at its peak, from the frame header (SOF): the planes it
// decodes into (gray; YCbCr; YCbCr and a black plane for four
// components), the picture it converts them to (RGBA for an RGB JPEG,
// CMYK for four components) and, for a progressive JPEG (SOF2), the
// coefficients of every block it keeps between scans (256 bytes per
// block of 8 × 8 pixels, about 4 bytes per pixel and component). A
// frame header it cannot read counts as the largest case.
func jpegDecodedBytes(data []byte, cfg image.Config) int64 {
	w, h := int64(cfg.Width), int64(cfg.Height)
	f, ok := jpegFrameOf(data)
	if !ok {
		return w * h * (8 + 4*4)
	}
	hmax, vmax := int64(1), int64(1)
	for _, c := range f.comps {
		hmax, vmax = max(hmax, int64(c.h)), max(vmax, int64(c.v))
	}
	if len(f.comps) == 1 {
		hmax, vmax = 1, 1
	}
	mxx, myy := (w+8*hmax-1)/(8*hmax), (h+8*vmax-1)/(8*vmax)
	padded := 64 * hmax * mxx * vmax * myy
	var n int64
	switch len(f.comps) {
	case 1:
		n = padded
	case 3:
		n = 3 * padded
		if cfg.ColorModel == color.RGBAModel {
			n += 4 * w * h
		}
	default:
		n = 4*padded + 4*w*h
	}
	if f.progressive {
		for _, c := range f.comps {
			hi, vi := int64(c.h), int64(c.v)
			if len(f.comps) == 1 {
				hi, vi = 1, 1
			}
			n += 256 * mxx * myy * hi * vi
		}
	}
	return n
}

// jpegFrame is what a JPEG's frame header says about its decoding.
type jpegFrame struct {
	progressive bool
	comps       []struct{ h, v int }
}

// jpegFrameOf reads the first frame header (SOF0, SOF1 or SOF2, the
// ones the standard decoder takes) of a JPEG.
func jpegFrameOf(b []byte) (jpegFrame, bool) {
	if len(b) < 2 || b[0] != 0xff || b[1] != 0xd8 {
		return jpegFrame{}, false
	}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xff {
			return jpegFrame{}, false
		}
		m := b[i+1]
		switch {
		case m == 0xff:
			i++ // fill byte
			continue
		case m == 0x01 || 0xd0 <= m && m <= 0xd7:
			i += 2 // markers without a length
			continue
		}
		n := int(b[i+2])<<8 | int(b[i+3])
		if n < 2 || i+2+n > len(b) {
			return jpegFrame{}, false
		}
		seg := b[i+4 : i+2+n]
		if m == 0xc0 || m == 0xc1 || m == 0xc2 {
			if len(seg) < 6 {
				return jpegFrame{}, false
			}
			k := int(seg[5])
			if k < 1 || k > 4 || len(seg) < 6+3*k {
				return jpegFrame{}, false
			}
			f := jpegFrame{progressive: m == 0xc2}
			for j := range k {
				hv := seg[6+3*j+1]
				f.comps = append(f.comps, struct{ h, v int }{max(1, int(hv>>4)), max(1, int(hv&0x0f))})
			}
			return f, true
		}
		if m == 0xda || m == 0xd9 {
			return jpegFrame{}, false
		}
		i += 2 + n
	}
	return jpegFrame{}, false
}

// ImageInfo reads the format and size of a PNG, JPEG, GIF, WebP or BMP
// image without decoding it.
func ImageInfo(data []byte) (Image, error) {
	info, _, err := imageInfo(data)
	return info, err
}

// imageInfo is ImageInfo with the decoder's configuration (its color
// model) of a PNG, JPEG or GIF image.
func imageInfo(data []byte) (Image, image.Config, error) {
	if w, h, ok := webpSize(data); ok {
		return Image{Format: "webp", Width: w, Height: h}, image.Config{}, nil
	}
	if w, h, ok := bmpSize(data); ok {
		return Image{Format: "bmp", Width: w, Height: h}, image.Config{}, nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Image{}, image.Config{}, ErrUnsupported
	}
	return Image{Format: format, Width: cfg.Width, Height: cfg.Height}, cfg, nil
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

// bmpSize reads the size from a BMP header (a negative height marks a
// picture stored top-down; the old OS/2 header has 16-bit sizes).
func bmpSize(b []byte) (w, h int, ok bool) {
	if len(b) < 26 || string(b[:2]) != "BM" {
		return 0, 0, false
	}
	if binary.LittleEndian.Uint32(b[14:18]) == 12 {
		return int(binary.LittleEndian.Uint16(b[18:20])), int(binary.LittleEndian.Uint16(b[20:22])), true
	}
	w = int(int32(binary.LittleEndian.Uint32(b[18:22]))) //nolint:gosec // G115: BMP sizes are signed 32-bit fields.
	h = int(int32(binary.LittleEndian.Uint32(b[22:26]))) //nolint:gosec // G115: BMP sizes are signed 32-bit fields.
	return abs(w), abs(h), w != 0 && h != 0
}

// Downscale decodes a PNG, JPEG or GIF image and shrinks it with a box
// filter so its long side is at most maxSide pixels (never enlarged). It
// returns PNG for PNG and GIF, JPEG for JPEG; ErrImageFormat for WebP and
// BMP. It runs without a time limit; DownscaleContext stops when its
// context ends.
func Downscale(data []byte, maxSide int) (out []byte, mime string, w, h int, err error) {
	return downscale(func() error { return nil }, data, maxSide)
}

// DownscaleContext is Downscale bounded by a context: it stops with the
// context's error between decoding and each row of the shrinking.
func DownscaleContext(ctx context.Context, data []byte, maxSide int) (out []byte, mime string, w, h int, err error) {
	return downscale(ctx.Err, data, maxSide)
}

// downscale is Downscale that stops when stop answers an error.
func downscale(stop func() error, data []byte, maxSide int) (out []byte, mime string, w, h int, err error) {
	info, cfg, err := imageInfo(data)
	switch {
	case err != nil:
		return nil, "", 0, 0, ErrUnsupported
	case info.Format == "webp" || info.Format == "bmp":
		return nil, "", 0, 0, ErrImageFormat
	}
	need := decodedBytes(cfg)
	if info.Format == "jpeg" {
		need = jpegDecodedBytes(data, cfg)
	}
	if info.Width*info.Height > maxPixels || info.Width <= 0 || info.Height <= 0 || need > MaxDecodedBytes {
		return nil, "", 0, 0, ErrTooLarge
	}
	if err := stop(); err != nil {
		return nil, "", 0, 0, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", 0, 0, ErrBroken
	}
	img, err := boxScale(stop, src, maxSide)
	if err != nil {
		return nil, "", 0, 0, err
	}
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
// target pixel; it asks stop before each row.
func boxScale(stop func() error, src image.Image, maxSide int) (image.Image, error) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	long := max(sw, sh)
	if long <= maxSide || maxSide <= 0 {
		return src, nil
	}
	dw, dh := max(1, sw*maxSide/long), max(1, sh*maxSide/long)
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		if err := stop(); err != nil {
			return nil, err
		}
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
	return dst, nil
}

// gif decoding is registered by importing it.
var _ = gif.Decode
