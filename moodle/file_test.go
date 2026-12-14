// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

func TestFilePath(t *testing.T) {
	t.Parallel()
	base, _ := moodle.ParseSite("https://m.example.org/lms", false)
	//nolint:gosec // fake credentials: the addresses carry a test token to drop
	for raw, want := range map[string]string{
		"https://m.example.org/lms/webservice/pluginfile.php/9/mod_resource/content/1/a%20b.pdf?forcedownload=1&token=x": "/9/mod_resource/content/1/a b.pdf",
		"https://m.example.org/lms/pluginfile.php/12/course/section/3/pic.png":                                           "/12/course/section/3/pic.png",
		"https://M.EXAMPLE.ORG/lms/tokenpluginfile.php/abc123/9/mod_assign/intro/sheet.pdf":                              "/9/mod_assign/intro/sheet.pdf",
	} {
		got, err := moodle.FilePath(base, raw)
		if err != nil || got != want {
			t.Errorf("FilePath(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		"https://evil.example/lms/webservice/pluginfile.php/9/a/b/c.pdf",  // another host
		"http://m.example.org/lms/webservice/pluginfile.php/9/a/b/c.pdf",  // another scheme
		"https://m.example.org/other/webservice/pluginfile.php/9/a/b/c",   // outside the site's path
		"https://m.example.org/lms/mod/resource/view.php?id=5",            // a page, not a file
		"https://m.example.org/lms/webservice/pluginfile.php/x/a/b/c",     // no context id
		"https://m.example.org/lms/webservice/pluginfile.php/9/a/../../c", // dot segments
		"https://m.example.org/lms/webservice/pluginfile.php/9/a",         // too short
		"https://user@m.example.org/lms/pluginfile.php/9/a/b/c",           // user information
		"::not a url",
	} {
		if _, err := moodle.FilePath(base, raw); !errors.Is(err, moodle.ErrFileAddress) {
			t.Errorf("FilePath(%q): %v", raw, err)
		}
	}
	if moodle.FileContext("/77/mod_resource/content/1/x.pdf") != 77 || moodle.FileContext("x") != 0 {
		t.Error("FileContext")
	}
}

func TestFileReadsWithTokenInBody(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	url := f.AddFile(testmoodle.CourseAlgo, 900, "Skript Kapitel 1.pdf", "application/pdf", []byte("%PDF-1.4 data"))
	ws := open(t, f)
	p, err := moodle.FilePath(ws.Base, url)
	if err != nil {
		t.Fatal(err)
	}
	before := ws.Requests
	got, err := ws.File(t.Context(), p, 1<<20)
	if err != nil || string(got.Data) != "%PDF-1.4 data" || got.MIME != "application/pdf" || got.Name != "Skript Kapitel 1.pdf" {
		t.Fatalf("file %+v %v", got, err)
	}
	if ws.Requests != before+1 || f.FileReads != 1 {
		t.Errorf("requests %d", ws.Requests)
	}
	// The size limit, by Content-Length and by what is read.
	if _, err := ws.File(t.Context(), p, 5); err == nil || !strings.Contains(err.Error(), "larger than 1 MB") {
		t.Errorf("limit: %v", err)
	}
	// Without Content-Length, past the Doer's own cap (5 MB here).
	f.Lock(func() {
		f.Files["/77/mod_resource/content/1/big.bin"] = testmoodle.File{MIME: "application/octet-stream", Data: make([]byte, 6<<20), Chunked: true}
	})
	if _, err := ws.File(t.Context(), "/77/mod_resource/content/1/big.bin", 10<<20); err == nil || !strings.Contains(err.Error(), "larger than 10 MB") {
		t.Errorf("chunked: %v", err)
	}
	// Errors by Moodle's code, never its text.
	f.Lock(func() {
		f.Files["/77/mod_resource/content/1/x.pdf"] = testmoodle.File{ErrorCode: "accessexception"}
		f.Files["/77/mod_resource/content/1/y.pdf"] = testmoodle.File{ErrorCode: "nopermissions"}
		f.Files["/77/mod_resource/content/1/d.json"] = testmoodle.File{MIME: "application/json", Data: []byte(`{"error":1}`), Name: "../d.json"}
	})
	for name, want := range map[string]error{"x.pdf": moodle.ErrFileDownloads, "y.pdf": moodle.ErrFileRefused, "none.pdf": moodle.ErrFileMissing} {
		_, err := ws.File(t.Context(), "/77/mod_resource/content/1/"+name, 1<<20)
		if !errors.Is(err, want) || strings.Contains(err.Error(), "Moodle error text") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A JSON file of the course is a file, not an error; its name loses
	// any directory.
	if got, err := ws.File(t.Context(), "/77/mod_resource/content/1/d.json", 1<<20); err != nil || got.Name != "d.json" {
		t.Errorf("json file %+v %v", got, err)
	}
	if _, err := ws.File(t.Context(), "/x/../y", 1<<20); !errors.Is(err, moodle.ErrFileAddress) {
		t.Errorf("bad path %v", err)
	}
	// A wrong token.
	site := ws.Base
	other := client().NewWS(site, "wrong", ws.Info)
	if _, err := other.File(t.Context(), p, 1<<20); !errors.Is(err, moodle.ErrAuth) {
		t.Errorf("token: %v", err)
	}
}

func TestFileStatuses(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]string{http.StatusFound: "redirects", http.StatusServiceUnavailable: "unavailable",
		http.StatusNotFound: "did not find", http.StatusForbidden: "refused"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "token=tok") || strings.Contains(r.URL.RawQuery, "tok") {
				t.Error("token not in the body")
			}
			if status == http.StatusFound {
				w.Header().Set("Location", "/elsewhere")
			}
			w.WriteHeader(status)
		}))
		site, _ := moodle.ParseSite(srv.URL, true)
		ws := client().NewWS(site, "tok", moodle.SiteInfo{})
		_, err := ws.File(t.Context(), "/9/mod_folder/content/0/a.txt", 100)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v", status, err)
		}
		srv.Close()
	}
}
