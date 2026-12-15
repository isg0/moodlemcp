// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"errors"
	"testing"
)

// A BMP image is described (format and size) and refused for downscaling
// with its own error, which still is an ErrUnsupported.
func TestBMPImage(t *testing.T) {
	t.Parallel()
	bmp := make([]byte, 54)
	copy(bmp, "BM")
	bmp[18], bmp[22] = 200, 100 // width 200, height 100 (little-endian int32)
	info, err := ImageInfo(bmp)
	if err != nil || info != (Image{Format: "bmp", Width: 200, Height: 100}) {
		t.Errorf("info %+v, %v", info, err)
	}
	if _, _, _, _, err := Downscale(bmp, 100); !errors.Is(err, ErrImageFormat) || !errors.Is(err, ErrUnsupported) {
		t.Errorf("downscale: %v", err)
	}
}
