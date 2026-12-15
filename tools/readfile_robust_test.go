// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// twoSheets is an xlsx whose first sheet holds "first" values and whose
// second sheet holds rows of "second" values, rows of them on each.
func twoSheets(t *testing.T, rows int) []byte {
	t.Helper()
	sheet := func(word string) string {
		var b strings.Builder
		b.WriteString(`<worksheet><sheetData>`)
		for r := 1; r <= rows; r++ {
			fmt.Fprintf(&b, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>%s %d %s</t></is></c></row>`, r, r, word, r,
				strings.Repeat("x", 60))
		}
		b.WriteString(`</sheetData></worksheet>`)
		return b.String()
	}
	var zb bytes.Buffer
	w := zip.NewWriter(&zb)
	for name, body := range map[string]string{
		"xl/workbook.xml": `<workbook xmlns:r="r"><sheets><sheet name="Eins" r:id="rId1"/><sheet name="Zwei" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId2" Target="worksheets/sheet2.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": sheet("first"),
		"xl/worksheets/sheet2.xml": sheet("second"),
	} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return zb.Bytes()
}

// F-FILE 5: the continue value of a cell range on sheet 2 goes on with
// sheet 2, for values and for formulas.
func TestReadFileCellsContinueStaysOnItsSheet(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	url := e.f.AddFile(testmoodle.CourseAlgo, 966, "zwei.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		twoSheets(t, 600))
	for _, as := range []string{"", `,"as":"source"`} {
		v, err := readFile(t, e, fileArg(url)+`,"cells":"2!A1:A600"`+as)
		if err != "" || !strings.HasPrefix(v["text"].(string), "R1: second 1 ") {
			t.Fatalf("first part %q %v", err, v["text"])
		}
		cursor, _ := v["continue"].(string)
		if cursor == "" {
			t.Fatalf("no continue value: %v", v)
		}
		for range 10 {
			v, err = readFile(t, e, fileArg(url)+`,"continue":`+quote(cursor))
			if err != "" {
				t.Fatalf("continue %q: %s", cursor, err)
			}
			if text := v["text"].(string); strings.Contains(text, "first") || !strings.Contains(text, "second") {
				t.Fatalf("continue %q read another sheet: %.80q", cursor, text)
			}
			if cursor, _ = v["continue"].(string); cursor == "" {
				break
			}
		}
		if !strings.Contains(v["text"].(string), "R600: second 600 ") || cursor != "" {
			t.Errorf("the last part does not end the range: %q %.80q", cursor, v["text"])
		}
	}
}

// SEC 9 / F-FILE 9: a link in this course's contents to a file of another
// course's context is refused before the file is read, and so is a link
// to an activity context that is not one of this course's activities.
func TestReadFileRefusesLinksIntoOtherCourses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	other := map[string]string{
		// Course DB's section 3 (its course context made up).
		"/6/course/section/3/loesung.pdf": "Solution of another course",
		// An activity context that is not one of course 12's.
		"/77/mod_resource/content/1/geheim.txt": "Another course's file",
	}
	var links strings.Builder
	e.f.Lock(func() {
		if e.f.Files == nil {
			e.f.Files = map[string]testmoodle.File{}
		}
		for p, body := range other {
			e.f.Files[p] = testmoodle.File{MIME: "text/plain", Data: []byte(body)}
			links.WriteString(`<a href="` + e.f.URL() + `/pluginfile.php` + p + `">x</a>`)
		}
		e.f.Contents[testmoodle.CourseAlgo][0]["summary"] = "<p>" + links.String() + "</p>"
	})
	for p := range other {
		reads := e.f.FileReads
		if _, err := readFile(t, e, fileArg("/webservice/pluginfile.php"+p)); !strings.Contains(err, "not part of the course's contents") {
			t.Errorf("%s: %q", p, err)
		}
		if e.f.FileReads != reads {
			t.Errorf("%s was read", p)
		}
	}
	// A link to a file of this course's own section stays readable.
	e.f.Lock(func() {
		e.f.Files["/5/course/section/2/plan.txt"] = testmoodle.File{MIME: "text/plain", Data: []byte("Plan")}
		e.f.Contents[testmoodle.CourseAlgo][1]["summary"] = `<a href="` + e.f.URL() + `/pluginfile.php/5/course/section/2/plan.txt">Plan</a>`
	})
	if v, err := readFile(t, e, fileArg("/webservice/pluginfile.php/5/course/section/2/plan.txt")); err != "" || v["text"] != "Plan\n" {
		t.Errorf("own section's file %v %q", v, err)
	}
}
