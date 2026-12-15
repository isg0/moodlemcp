// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// A BMP image asked for as image says that its format cannot be
// downscaled, not that the file cannot be read as text.
func TestReadFileBMPAsImage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bmp := make([]byte, 54)
	copy(bmp, "BM")
	bmp[18], bmp[22] = 200, 100 // width 200, height 100 (little-endian int32)
	url := e.f.AddFile(testmoodle.CourseAlgo, 974, "skizze.bmp", "image/bmp", bmp)
	if a, _ := callFile(t, e, fileArg(url)+`,"as":"image"`); !strings.Contains(a.Err, "cannot be downscaled") {
		t.Errorf("bmp as image %q", a.Err)
	}
}
