// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"errors"
	"strings"
	"testing"
)

func TestUploadName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Blatt 5 – Lösung (1).pdf": "Blatt 5 – Lösung (1).pdf", "a&b<c>.pdf": "abc.pdf", "x\n'y'.zip": "xy.zip",
		"..": "", ".": "", ":": "", "a..b.pdf": "a..b.pdf",
	} {
		if got := UploadName(in); got != want {
			t.Errorf("UploadName(%q) = %q, want %q", in, got, want)
		}
	}
}

// Only an answer that names the file as it was sent counts as stored.
func TestUploadedAnswers(t *testing.T) {
	t.Parallel()
	if id, err := uploaded([]byte(` [{"itemid":7,"filename":"a.pdf","filesize":3}]`), "a.pdf", 3); id != 7 || err != nil {
		t.Errorf("a stored file: %d %v", id, err)
	}
	if id, err := uploaded([]byte(`[{"itemid":7,"filename":"a.pdf"}]`), "a.pdf", 3); id != 7 || err != nil {
		t.Errorf("a stored file without its size: %d %v", id, err)
	}
	for answer, want := range map[string]string{
		`[]`: "did not confirm",
		`[{"itemid":7,"filename":"a.pdf"},{"itemid":7,"filename":"b.pdf"}]`: "did not confirm",
		`[{"itemid":7,"filename":"b.pdf","filesize":3}]`:                    "differently",
		`[{"itemid":7,"filename":"a.pdf","filesize":2}]`:                    "differently",
		`[{"itemid":0,"filename":"a.pdf","filesize":3}]`:                    "differently",
		`[{"filename":"a.pdf","errortype":"filenameexist"}]`:                "filenameexist",
		`[{"filename":"a.pdf","errortype":"fileoversized"}]`:                "larger than this Moodle site",
		`{"error":"x","errorcode":"accessexception"}`:                       "does not accept file uploads",
		`<html>`: "",
		`{`:      "",
	} {
		if _, err := uploaded([]byte(answer), "a.pdf", 3); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", answer, err, want)
		}
	}
	if _, err := uploaded([]byte(`{"error":"x","errorcode":"invalidtoken"}`), "a.pdf", 3); !errors.Is(err, ErrAuth) {
		t.Errorf("a refused token: %v", err)
	}
}

// Only a tool that may save submissions uploads files.
func TestUploadNeedsTheWriteFunction(t *testing.T) {
	t.Parallel()
	ws := (&Client{}).NewWS(nil, "t", SiteInfo{}).Only(FnSubmissionStatus)
	if _, err := ws.Upload(t.Context(), 0, "/", "a.pdf", 1, strings.NewReader("a")); !errors.Is(err, ErrNotForTool) {
		t.Errorf("a read tool uploaded: %v", err)
	}
}
