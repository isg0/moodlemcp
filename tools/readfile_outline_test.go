// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// outlineTitles is the titles and ranges of an outline answer.
func outlineTitles(v map[string]any) []string {
	var out []string
	for _, e := range asList(v["outline"]) {
		m := e.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v-%v", m["title"], m["from"], m["to"]))
	}
	return out
}

func asList(v any) []any { l, _ := v.([]any); return l }

// FI8-3: a flat outline of 150 slides comes in parts: the first 120
// entries and a continue value that reads the rest of the outline, and
// mode outline with pages lists the entries of those pages. Pages that
// share a title are one entry over their range.
func TestReadFileLongOutlineGoesOn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pages := make([]string, 150)
	for i := range pages {
		title := fmt.Sprintf("Topic %c%c", 'a'+i/26, 'a'+i%26)
		if i >= 1 && i <= 3 {
			title = "Shortest paths"
		}
		pages[i] = title + "\n" + strings.Repeat(fmt.Sprintf("Body text %d of the slide. ", i*7), 8)
	}
	url := e.f.AddFile(testmoodle.CourseAlgo, 967, "folien.pdf", "application/pdf", simplePDF(pages...))
	v, err := readFile(t, e, fileArg(url))
	if err != "" {
		t.Fatal(err)
	}
	got := outlineTitles(v)
	if v["mode"] != "outline" || len(got) != 120 || v["outlineCut"] != true || got[1] != "Shortest paths 2-4" || got[119] != "Topic er 122-122" {
		t.Fatalf("first part: mode %v, %d entries, cut %v, %v ... %v", v["mode"], len(got), v["outlineCut"], got[:3], got[len(got)-1])
	}
	next, _ := v["continue"].(string)
	if next == "" {
		t.Fatalf("no continue value: %v", v["continue"])
	}
	v, err = readFile(t, e, fileArg(url)+`,"continue":`+quote(next))
	got = outlineTitles(v)
	if err != "" || v["mode"] != "outline" || len(got) != 28 || got[0] != "Topic es 123-123" || got[27] != "Topic ft 150-150" ||
		v["continue"] != nil || v["outlineCut"] != nil {
		t.Errorf("rest: %s mode %v, %d entries %v, continue %v", err, v["mode"], len(got), got, v["continue"])
	}
	v, err = readFile(t, e, fileArg(url)+`,"mode":"outline","pages":"130-131"`)
	if got := outlineTitles(v); err != "" || strings.Join(got, "; ") != "Topic ez 130-130; Topic fa 131-131" || v["text"] != nil {
		t.Errorf("pages 130-131: %s %v", err, got)
	}
	for args, want := range map[string]string{
		`,"mode":"outline","continue":"L1-3"`:     "continue value",
		`,"continue":"outline x"`:                 "continue value",
		`,"mode":"outline","pages":"x"`:           "pages must look like",
		`,"continue":"outline 2 pages 9-3"`:       "pages must look like",
		`,"continue":"outline 140 pages 120-145"`: "",
	} {
		if _, err := readFile(t, e, fileArg(url)+args); want == "" && err != "" || want != "" && !strings.Contains(err, want) {
			t.Errorf("%s: %q", args, err)
		}
	}
}
