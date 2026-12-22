// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// A phrase of three words that a line break splits after its first word
// is found inside a file.
func TestSearchInsideFilesFindsAPhraseBrokenAfterItsFirstWord(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Rules.md", "text/markdown",
		[]byte("# Rules\nOnly these are allowed: alle\nerlaubten Hilfsmittel der Liste.\n"))
	v := e.ok(tools.ToolSearch, `{"query":"\"alle erlaubten Hilfsmittel\"","includeFiles":true,"kinds":["file"]}`)
	if names := fileHitNames(v); !slices.Contains(names, "Rules.md") {
		t.Errorf("hits %v", hitsOf(v))
	}
}

// Without a courseId, the note on forums left out says how to read them:
// name a course.
func TestSearchForumCapNoteOffersACourse(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.Lock(func() {
		for i := range 22 {
			e.f.Forums = append(e.f.Forums, map[string]any{"id": 800 + i, "course": testmoodle.CourseAlgo, "type": "general",
				"name": "Forum " + strconv.Itoa(i), "intro": "", "cmid": 900 + i})
		}
	})
	v := e.ok(tools.ToolSearch, `{"query":"exam","kinds":["discussion"]}`)
	if note := str(v["note"]); !strings.Contains(note, "give a courseId") {
		t.Errorf("note %q", note)
	}
}

// A site that does not offer the blocks function still has its courses'
// summaries searched.
func TestSearchCourseTextsWithoutBlocks(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.Offer(moodle.FnCourseBlocks, false)
	e.f.Lock(func() {
		for _, co := range e.f.Courses {
			if fmt.Sprint(co["id"]) == strconv.Itoa(testmoodle.CourseAlgo) {
				co["summary"] = "<p>Zulassung mit Bonuspunkten</p>"
			}
		}
	})
	v := e.ok(tools.ToolSearch, `{"query":"Bonuspunkten","kinds":["course"]}`)
	if hits := hitsOf(v); len(hits) != 1 || hits[0]["name"] != "Course summary" {
		t.Errorf("hits %v", hits)
	}
}

// docxOfSize is a Word file of exactly size bytes that says text. A stored
// picture fills it up, which reading the text skips: 10 MB of text would
// take the race detector longer than a search may.
func docxOfSize(t *testing.T, text string, size int) []byte {
	t.Helper()
	build := func(fill int) []byte {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for _, part := range []struct {
			name string
			data []byte
		}{
			{"word/document.xml", []byte(`<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`)},
			{"word/media/image1.png", make([]byte, fill)},
		} {
			f, err := w.CreateHeader(&zip.FileHeader{Name: part.name, Method: zip.Store})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write(part.data); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	data := build(size - len(build(0)))
	if len(data) != size {
		t.Fatalf("%d bytes, want %d", len(data), size)
	}
	return data
}

// Files of exactly 10 MB each are read until they fill the budget of
// 40 MB exactly; the fifth is left out.
func TestSearchFillsItsByteBudgetExactly(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	// The site client reads up to 10 MB, as the server's does.
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }, MaxBytes: 10 << 20}))
	var err error
	if e.reg, err = tools.New(mc, tools.Options{Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }}); err != nil {
		t.Fatal(err)
	}
	data := docxOfSize(t, "The exam is on Monday.", 10<<20)
	for i := range 5 {
		e.f.AddFile(testmoodle.CourseAlgo, int64(960+i), fmt.Sprintf("Notes%d.docx", i), "application/vnd.openxmlformats-officedocument.wordprocessingml.document", data)
	}
	v := e.ok(tools.ToolSearch, `{"query":"exam","courseId":12,"includeFiles":true,"kinds":["file"]}`)
	files := obj(v["files"])
	if files["read"] != 4.0 || files["skipped"] != 1.0 || files["mb"] != 40.0 {
		t.Errorf("read %v, skipped %v, mb %v, errors %v", files["read"], files["skipped"], files["mb"], v["errors"])
	}
}

// Moodle can list a file without its size. A new version of it cannot be
// told by the size then, so its text is read each time, never kept.
func TestSearchReadsAFileOfUnknownSizeAgain(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Notes.md", "text/markdown", []byte("# Notes\nThe exam is on Monday.\n"))
	e.f.Lock(func() {
		mods := e.f.Contents[testmoodle.CourseAlgo][0]["modules"].([]map[string]any)
		mods[len(mods)-1]["contents"].([]map[string]any)[0]["filesize"] = 0
	})
	for range 2 {
		if v := e.ok(tools.ToolSearch, `{"query":"exam","courseId":12,"includeFiles":true,"kinds":["file"]}`); !slices.Contains(fileHitNames(v), "Notes.md") {
			t.Fatalf("hits %v", hitsOf(v))
		}
	}
	if e.f.FileReads != 2 {
		t.Errorf("%d file reads, want 2", e.f.FileReads)
	}
}
