// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// Shrinking a picture may take doctext.MaxDecodedBytes, far more than the
// 10 MB a file read holds of the budget: one registry shrinks one picture
// at a time, and a second one waits until its deadline.
func TestPicturesShrinkOneAtATime(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewGray(image.Rect(0, 0, 2000, 10))); err != nil {
		t.Fatal(err)
	}
	url := f.AddFile(testmoodle.CourseAlgo, 975, "tafel.png", "image/png", pic.Bytes())
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := New(mc, Options{Timeout: 300 * time.Millisecond, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	sess := &StaticSession{SiteURL: site, TokenValue: testmoodle.Token}
	args, _ := json.Marshal(map[string]any{"courseId": testmoodle.CourseAlgo, "fileUrl": url, "as": "image"})
	read := func() string {
		t.Helper()
		a, err := reg.Call(t.Context(), sess, &StaticPolicy{}, ToolReadFile, args, Confirm{})
		if err != nil {
			t.Fatal(err)
		}
		return a.Err
	}
	if err := reg.decodes.acquire(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if e := read(); !strings.Contains(e, "budget for files") {
		t.Fatalf("shrank a picture while another one did: %q", e)
	}
	reg.decodes.release(1)
	if e := read(); e != "" {
		t.Fatalf("with no other picture: %q", e)
	}
	if !reg.decodes.tryAcquire(1) {
		t.Fatal("a finished read kept the picture slot")
	}
	reg.decodes.release(1)
}
