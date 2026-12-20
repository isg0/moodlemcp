// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A section summary's file has no size in the course's contents, so its
// version is unknown: each read fetches it again instead of answering
// an extracted text that may be out of date.
func TestReadFileSectionFileIsNotCached(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		if e.f.Files == nil {
			e.f.Files = map[string]testmoodle.File{}
		}
		e.f.Files["/5/course/section/1/plan.txt"] = testmoodle.File{MIME: "text/plain", Data: []byte("Plan")}
		e.f.Contents[testmoodle.CourseAlgo][0]["summary"] = `<a href="` + e.f.URL() + `/pluginfile.php/5/course/section/1/plan.txt">Plan</a>`
	})
	reads := fileReads(e.f)
	for range 2 {
		if v, err := readFile(t, e, fileArg("/webservice/pluginfile.php/5/course/section/1/plan.txt")); err != "" || v["text"] != "Plan\n" {
			t.Fatalf("read %v %q", v, err)
		}
	}
	if n := fileReads(e.f) - reads; n != 2 {
		t.Errorf("%d fetches for two reads, want 2", n)
	}
}

// A file or picture of exactly 5 MB is still sent as it is.
func TestReadFileOriginalAtTheAttachmentCap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	txt := e.f.AddFile(testmoodle.CourseAlgo, 983, "data.txt", "text/plain", bytes.Repeat([]byte("a\n"), tools.MaxAttachmentBytes/2))
	var ib bytes.Buffer
	if err := png.Encode(&ib, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	// Bytes after the image's end, as some exporters leave them.
	pic := append(ib.Bytes(), make([]byte, tools.MaxAttachmentBytes-ib.Len())...)
	img := e.f.AddFile(testmoodle.CourseAlgo, 984, "pic.png", "image/png", pic)
	for _, url := range []string{txt, img} {
		a, _ := callFile(t, e, fileArg(url)+`,"as":"original"`)
		if a.Err != "" || len(a.Attachments) != 1 || len(a.Attachments[0].Data) != tools.MaxAttachmentBytes {
			t.Errorf("%s: %q", url, a.Err)
		}
	}
}

// A text of 2000 tokens (8000 characters) is answered whole; one of
// 8000 tokens gets the outline without the reading hint, which only a
// longer one carries.
func TestReadFileWholeAndHintAtTheirLimits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	text := func(chars int) []byte { return bytes.Repeat([]byte("abcdefg\n"), chars/8) }
	whole := e.f.AddFile(testmoodle.CourseAlgo, 985, "short.txt", "text/plain", text(8000))
	if v, err := readFile(t, e, fileArg(whole)); err != "" || v["mode"] != "read" || v["cost"] != 2000.0 {
		t.Errorf("2000 tokens: %v %q", v["mode"], err)
	}
	long := e.f.AddFile(testmoodle.CourseAlgo, 986, "long.txt", "text/plain", text(32000))
	if v, err := readFile(t, e, fileArg(long)); err != "" || v["mode"] != "outline" || v["cost"] != 8000.0 || v["readingHint"] != nil {
		t.Errorf("8000 tokens: %v cost %v hint %v %q", v["mode"], v["cost"], v["readingHint"], err)
	}
}

// A one-word query that finds nothing gets no advice to try one word.
func TestReadFileFindOneWordWithoutHits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	url := e.f.AddFile(testmoodle.CourseAlgo, 987, "notes.txt", "text/plain", []byte("Graphs and trees\n"))
	v, err := readFile(t, e, fileArg(url)+`,"mode":"find","query":"matrix"`)
	if err != "" || v["found"] != 0.0 || strings.Contains(strings.Join(strList(v["notes"]), " "), "try one word") {
		t.Errorf("find %v %q", v, err)
	}
}
