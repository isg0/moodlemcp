// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// streamPath adds a file to the fake and returns its file path.
func streamPath(t *testing.T, f *testmoodle.Fake, ws *moodle.WS, name string, data []byte) string {
	t.Helper()
	p, err := moodle.FilePath(ws.Base, f.AddFile(testmoodle.CourseAlgo, 960, name, "application/pdf", data))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStreamFileCopiesTheFile(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	p := streamPath(t, f, ws, "Blatt 1.pdf", []byte("%PDF-1.4 sheet"))
	var buf bytes.Buffer
	meta, err := ws.StreamFile(t.Context(), p, 100, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if buf.String() != "%PDF-1.4 sheet" || meta.Name != "Blatt 1.pdf" || meta.Bytes != int64(buf.Len()) || meta.MIME != "application/pdf" {
		t.Errorf("meta %+v, body %q", meta, buf.String())
	}
}

func TestStreamFileLimits(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	declared := streamPath(t, f, ws, "big.pdf", bytes.Repeat([]byte("x"), 50))
	var buf bytes.Buffer
	if _, err := ws.StreamFile(t.Context(), declared, 20, &buf); !strings.Contains(errText(err), "larger") || buf.Len() != 0 {
		t.Errorf("a declared size over the limit: %v, %d bytes copied", err, buf.Len())
	}
	// A size Moodle does not declare is enforced on the stream.
	chunked := streamPath(t, f, ws, "chunked.pdf", bytes.Repeat([]byte("y"), 50))
	f.Lock(func() { c := f.Files[chunked]; c.Chunked = true; f.Files[chunked] = c })
	buf.Reset()
	if _, err := ws.StreamFile(t.Context(), chunked, 20, &buf); !strings.Contains(errText(err), "larger") {
		t.Errorf("an undeclared size over the limit: %v", err)
	}
	cut := streamPath(t, f, ws, "cut.pdf", bytes.Repeat([]byte("z"), 50))
	f.Lock(func() { c := f.Files[cut]; c.Cut = 10; f.Files[cut] = c })
	if _, err := ws.StreamFile(t.Context(), cut, 100, &bytes.Buffer{}); err == nil {
		t.Error("a cut stream must fail")
	}
	missing := strings.Replace(cut, "cut.pdf", "gone.pdf", 1)
	if _, err := ws.StreamFile(t.Context(), missing, 100, &bytes.Buffer{}); !errors.Is(err, moodle.ErrFileMissing) {
		t.Errorf("a missing file: %v", err)
	}
	if _, err := ws.StreamFile(t.Context(), "/x/../y", 100, &bytes.Buffer{}); !errors.Is(err, moodle.ErrFileAddress) {
		t.Errorf("a bad path: %v", err)
	}
}

type countDoer struct {
	n atomic.Int32
	d moodle.Doer
}

func (c *countDoer) Do(r *http.Request) (*http.Response, error) { c.n.Add(1); return c.d.Do(r) }

func TestStreamFileUsesTheFilesDoer(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	guard := netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }})
	files := &countDoer{d: guard}
	site, _ := moodle.ParseSite(f.URL(), true)
	ws, err := moodle.NewWithFiles(guard, files).Open(t.Context(), site, testmoodle.Token)
	if err != nil {
		t.Fatal(err)
	}
	p := streamPath(t, f, ws, "a.pdf", []byte("abc"))
	if _, err := ws.StreamFile(t.Context(), p, 10, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if files.n.Load() != 1 {
		t.Errorf("the files doer sent %d requests, want 1", files.n.Load())
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
