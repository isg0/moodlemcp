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

// moodle_read_file refuses a find without a query, the source of a
// picture, and a picture that is no image; a read tool takes no confirm
// argument.
func TestReadFileRefusesWhatCannotWork(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pdf := e.f.AddFile(testmoodle.CourseAlgo, 981, "s.pdf", "application/pdf", simplePDF("Graphen", "Bäume"))
	if a, _ := callFile(t, e, fileArg(pdf)+`,"mode":"find","query":"  "`); !strings.Contains(a.Err, "needs a query") {
		t.Errorf("find without a query: %q", a.Err)
	}
	var ib bytes.Buffer
	_ = png.Encode(&ib, image.NewGray(image.Rect(0, 0, 4, 4)))
	pic := e.f.AddFile(testmoodle.CourseAlgo, 982, "p.png", "image/png", ib.Bytes())
	if a, _ := callFile(t, e, fileArg(pic)+`,"as":"source"`); !strings.Contains(a.Err, "SVG drawings and spreadsheets") {
		t.Errorf("png as source: %q", a.Err)
	}
	broken := e.f.AddFile(testmoodle.CourseAlgo, 983, "b.png", "image/png", []byte("\x89PNG\r\n\x1a\nnot really"))
	if a, _ := callFile(t, e, fileArg(broken)+`,"as":"image"`); a.Err == "" {
		t.Error("a broken picture was sent")
	}
	e.fails(tools.ToolQuizzes, `{"courseId":12,"confirm":7}`, "unknown argument confirm")
}
