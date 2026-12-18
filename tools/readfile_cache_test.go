// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// otherConnection is the same user's site and token on another
// connection: the caches never answer it from the first one's entries.
type otherConnection struct{ tools.StaticSession }

func (otherConnection) ID() string { return "connection 2" }

// A file read in several calls is fetched once, and its course's
// contents checked once; another connection fetches it again.
func TestReadFileCachesTextAndCheck(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var pages []string
	for i := 1; i <= 6; i++ {
		pages = append(pages, fmt.Sprintf("Seite %d\n%s", i, strings.Repeat(fmt.Sprintf("Inhalt %d. ", i), 200)))
	}
	url := e.f.AddFile(testmoodle.CourseAlgo, 964, "lang.pdf", "application/pdf", simplePDF(pages...))
	contents := e.f.Count("core_course_get_contents")
	for _, p := range []string{"1", "2", "3-4"} {
		v, err := readFile(t, e, fileArg(url)+`,"pages":"`+p+`"`)
		if err != "" || !strings.Contains(v["text"].(string), "Inhalt") {
			t.Fatalf("pages %s: %v %s", p, v, err)
		}
		// A read of pages is no place for the reading hint.
		if v["readingHint"] != nil {
			t.Errorf("pages %s: hint %v", p, v["readingHint"])
		}
	}
	if e.f.FileReads != 1 || e.f.Count("core_course_get_contents")-contents != 1 {
		t.Errorf("file fetched %d times, contents %d times", e.f.FileReads, e.f.Count("core_course_get_contents")-contents)
	}
	a, err := e.reg.Call(t.Context(), otherConnection{*e.sess}, e.pol, tools.ToolReadFile,
		json.RawMessage(`{"courseId":12,`+fileArg(url)+`,"pages":"5"}`), tools.Confirm{})
	if err != nil || a.Err != "" || e.f.FileReads != 2 {
		t.Errorf("other connection: %v %v, %d fetches", err, a, e.f.FileReads)
	}
	// Words that are nowhere together: a note says what to try.
	v, _ := readFile(t, e, fileArg(url)+`,"query":"Inhalt Klausurtermin"`)
	if notes, _ := v["notes"].([]any); v["found"].(float64) != 0 || len(notes) == 0 || !strings.Contains(fmt.Sprint(notes), "try one word") {
		t.Errorf("find without hits: %v", v)
	}
}
