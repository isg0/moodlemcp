// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"testing"
)

// Shrinking an image stops when its context ends: before decoding, and
// between the rows of the box filter.
func TestDownscaleStopsWithItsContext(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 400, 200))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, _, _, err := DownscaleContext(ctx, b.Bytes(), 100); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled before decoding: %v", err)
	}
	if _, err := boxScale(ctx.Err, image.NewGray(image.Rect(0, 0, 400, 200)), 100); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled while shrinking: %v", err)
	}
	if _, _, w, h, err := DownscaleContext(t.Context(), b.Bytes(), 100); err != nil || w != 100 || h != 50 {
		t.Errorf("live context: %d×%d %v", w, h, err)
	}
}
