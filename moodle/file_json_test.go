// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// A course's JSON file shaped like Moodle's error ({error, errorcode}) is
// a file: Moodle sends every file with Content-Disposition (send_file in
// lib/filelib.php, 4.5 and 5.3), its JSON errors without one
// (core_renderer_ajax). An answer without it is still read as the error.
func TestJSONFileShapedLikeAnError(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	body := []byte(`{"error":"x","errorcode":"filenotfound"}`)
	f.Lock(func() {
		if f.Files == nil {
			f.Files = map[string]testmoodle.File{}
		}
		f.Files["/77/mod_resource/content/1/e.json"] = testmoodle.File{MIME: "application/json", Data: body, Name: "e.json"}
	})
	got, err := ws.File(t.Context(), "/77/mod_resource/content/1/e.json", 1<<20)
	if err != nil || string(got.Data) != string(body) {
		t.Errorf("json file %+v %v", got, err)
	}
	f.Lock(func() {
		f.Files["/77/mod_resource/content/1/x.pdf"] = testmoodle.File{ErrorCode: "filenotfound"}
	})
	if _, err := ws.File(t.Context(), "/77/mod_resource/content/1/x.pdf", 1<<20); !errors.Is(err, moodle.ErrFileMissing) {
		t.Errorf("error answer: %v", err)
	}
}
