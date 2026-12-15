// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// fileSite is a session whose file reads get status, body, headers; length
// is the announced Content-Length (-1: none).
func fileSite(status int, body string, length int64, header http.Header) *moodle.WS {
	c := moodle.New(doerFunc(func(*http.Request) (*http.Response, error) {
		if header == nil {
			header = http.Header{}
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), ContentLength: length,
			Header: header}, nil
	}))
	return c.NewWS(edgeSite, "tok-0123456789", moodle.SiteInfo{UserID: 2})
}

const edgeFile = "/9/mod_resource/content/1/a%20b.pdf"

// A file of exactly the limit is read whole, announced or not; one byte
// more fails with the limit named, never cut short.
func TestFileLimitIsExact(t *testing.T) {
	t.Parallel()
	const limit = 100
	exact := strings.Repeat("x", limit)
	for _, length := range []int64{-1, limit} {
		fd, err := fileSite(http.StatusOK, exact, length, nil).File(t.Context(), edgeFile, limit)
		if err != nil || string(fd.Data) != exact {
			t.Errorf("exactly the limit (length %d): %d bytes, %v", length, len(fd.Data), err)
		}
	}
	for _, length := range []int64{-1, limit + 1} {
		fd, err := fileSite(http.StatusOK, exact+"y", length, nil).File(t.Context(), edgeFile, limit)
		var me *moodle.Error
		if !errors.As(err, &me) || me.Code != "filetoolarge" || fd.Data != nil {
			t.Errorf("one byte over (length %d): %d bytes, %v", length, len(fd.Data), err)
		}
	}
}

// The name comes from Content-Disposition, else from the path, unescaped.
func TestFileName(t *testing.T) {
	t.Parallel()
	fd, err := fileSite(http.StatusOK, "data", -1, http.Header{"Content-Type": {"application/pdf"}}).File(t.Context(), edgeFile, 100)
	if err != nil || fd.Name != "a b.pdf" || fd.MIME != "application/pdf" {
		t.Errorf("name from the path: %+v %v", fd, err)
	}
	h := http.Header{"Content-Disposition": {`inline; filename="Skript 1.pdf"`}}
	fd, err = fileSite(http.StatusOK, "data", -1, h).File(t.Context(), edgeFile, 100)
	if err != nil || fd.Name != "Skript 1.pdf" {
		t.Errorf("name from the header: %+v %v", fd, err)
	}
}

// HTTP 400 is a refusal, 500 an outage.
func TestFileStatusBoundaries(t *testing.T) {
	t.Parallel()
	_, err := fileSite(http.StatusBadRequest, "", -1, nil).File(t.Context(), edgeFile, 100)
	if !errors.Is(err, moodle.ErrFileRefused) {
		t.Errorf("HTTP 400: %v", err)
	}
	_, err = fileSite(http.StatusInternalServerError, "", -1, nil).File(t.Context(), edgeFile, 100)
	if err == nil || !strings.Contains(err.Error(), "unavailable right now (HTTP 500)") {
		t.Errorf("HTTP 500: %v", err)
	}
}

// Links relative to the site resolve against it; context id 0 is no
// file.
func TestFilePathRelativeAndContextZero(t *testing.T) {
	t.Parallel()
	base, _ := moodle.ParseSite("https://m.example.org/lms", false)
	for _, raw := range []string{"pluginfile.php/12/course/section/3/pic.png", "/lms/pluginfile.php/12/course/section/3/pic.png"} {
		if got, err := moodle.FilePath(base, raw); err != nil || got != "/12/course/section/3/pic.png" {
			t.Errorf("FilePath(%q) = %q, %v", raw, got, err)
		}
	}
	if _, err := moodle.FilePath(base, "https://m.example.org/lms/pluginfile.php/0/course/section/3/pic.png"); !errors.Is(err, moodle.ErrFileAddress) {
		t.Errorf("context 0: %v", err)
	}
}
