// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// readFile calls moodle_read_file on course 12 and decodes the answer.
func readFile(t *testing.T, e *env, args string) (map[string]any, string) {
	t.Helper()
	a := e.call(tools.ToolReadFile, `{"courseId":12,`+args+`}`, tools.Confirm{})
	if a.Err != "" {
		return nil, a.Err
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	return v, ""
}

func fileArg(url string) string { return `"fileUrl":` + quote(url) }

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

// simplePDF is a PDF with one page per text (Helvetica, WinAnsi), an
// empty text making a page without text.
func simplePDF(pages ...string) []byte {
	var objs []string
	add := func(s string) int { objs = append(objs, s); return len(objs) }
	add("<< /Type /Catalog /Pages 2 0 R >>")
	add("")
	add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	var kids []string
	for _, p := range pages {
		c := ""
		if p != "" {
			c = "BT /F1 12 Tf 72 700 Td 14 TL (" + strings.ReplaceAll(p, "\n", ") Tj T* (") + ") Tj ET"
		}
		cs := add(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c), c))
		kids = append(kids, fmt.Sprintf("%d 0 R", add(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R >>", cs))))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /Resources << /Font << /F1 3 0 R >> >> >>", strings.Join(kids, " "), len(kids))
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	for i, o := range objs {
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")
	return b.Bytes()
}

func TestReadFileSmallFileComesWhole(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedNotes()
	// The address as core_course_get_contents gives it, with a token in
	// it as the app adds one: the token is dropped and sent in the body.
	v, err := readFile(t, e, fileArg(e.f.URL()+testmoodle.NotesURL+"?forcedownload=1&token="+testmoodle.Token))
	if err != "" {
		t.Fatal(err)
	}
	if v["mode"] != "read" || !strings.Contains(v["text"].(string), "90 minutes") || v["kind"] != "markdown" || v["cost"].(float64) <= 0 {
		t.Errorf("answer %v", v)
	}
	if v["readingHint"] != nil || v["outline"] != nil {
		t.Errorf("a small file needs no outline or hint: %v", v)
	}
}

func TestReadFileOutlineSectionFindContinue(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var md strings.Builder
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&md, "# Kapitel %d\n%s\n", i, strings.Repeat(fmt.Sprintf("Inhalt von Kapitel %d über Graphen. ", i), 80))
	}
	md.WriteString("# Prüfung\nDie Klausur dauert 90 Minuten.\n")
	url := e.f.AddFile(testmoodle.CourseAlgo, 960, "skript.md", "text/markdown", []byte(md.String()))
	v, err := readFile(t, e, fileArg(url))
	if err != "" {
		t.Fatal(err)
	}
	outline, _ := v["outline"].([]any)
	if v["mode"] != "outline" || len(outline) != 13 || v["readingHint"] == nil || v["text"] != nil {
		t.Fatalf("outline answer: mode %v, %d entries, hint %v", v["mode"], len(outline), v["readingHint"])
	}
	last := outline[12].(map[string]any)
	if last["title"] != "Prüfung" || last["preview"] != nil || last["cost"].(float64) <= 0 {
		t.Errorf("entry %v", last)
	}
	if v, _ := readFile(t, e, fileArg(url)+`,"mode":"outline","detail":"full"`); v["outline"].([]any)[12].(map[string]any)["preview"] == nil {
		t.Error("detail full has previews")
	}
	v, err = readFile(t, e, fileArg(url)+`,"section":13`)
	if err != "" || !strings.Contains(v["text"].(string), "90 Minuten") || v["continue"] != nil {
		t.Errorf("section: %v %s", v, err)
	}
	v, _ = readFile(t, e, fileArg(url)+`,"query":"klausur dauert"`)
	hits, _ := v["hits"].([]any)
	if v["mode"] != "find" || v["found"].(float64) != 1 || hits[0].(map[string]any)["title"] != "Prüfung" {
		t.Errorf("find %v", v)
	}
	// A long read is cut with a continue value that reads the rest.
	v, _ = readFile(t, e, fileArg(url)+`,"pages":"1-"`)
	next, _ := v["continue"].(string)
	if next == "" || len(v["text"].(string)) > 40_000 {
		t.Fatalf("cut read %v", v["continue"])
	}
	v, err = readFile(t, e, fileArg(url)+`,"continue":`+quote(next))
	if err != "" || v["from"].(float64) <= 1 {
		t.Errorf("continue %v %s", v["from"], err)
	}
	for args, want := range map[string]string{
		`,"mode":"find"`:         "mode find needs a query",
		`,"pages":"x"`:           "pages must look like",
		`,"pages":"5-2"`:         "pages must look like",
		`,"section":99`:          "no section with this number",
		`,"continue":"L1"`:       "continue value",
		`,"entry":"a.txt"`:       "entry works only",
		`,"cells":"x!A1"`:        "no sheet",
		`,"pages":"900-"`:        "outside the document",
		`,"cells":"A1:B2"`:       "no sheet",
		`,"pages":"3"`:           "",
		`,"continue":"cells A1"`: "no sheet",
	} {
		_, err := readFile(t, e, fileArg(url)+args)
		if want == "" && err != "" || want != "" && !strings.Contains(err, want) {
			t.Errorf("%s: %q", args, err)
		}
	}
}

func TestReadFilePDF(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	url := e.f.AddFile(testmoodle.CourseAlgo, 961, "folien.pdf", "application/pdf",
		simplePDF("Graphen\n"+strings.Repeat("Ein Graph hat Knoten. ", 6), "", "B\\344ume\n"+strings.Repeat("Kreisfrei und zusammenhaengend. ", 4)))
	v, err := readFile(t, e, fileArg(url)+`,"pages":"3"`)
	if err != "" {
		t.Fatal(err)
	}
	if v["unit"] != "page" || v["units"].(float64) != 3 || !strings.Contains(v["text"].(string), "[page 3]\nBäume") {
		t.Errorf("pdf %v", v)
	}
	if lt, _ := v["littleText"].([]any); len(lt) != 1 || lt[0].(float64) != 2 {
		t.Errorf("little text pages %v", v["littleText"])
	}
	if o, _ := v["original"].(string); !strings.Contains(o, "7500-13800 tokens") {
		t.Errorf("original estimate %q", o)
	}
}

func TestReadFileSheetsArchivesImages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var zb bytes.Buffer
	w := zip.NewWriter(&zb)
	for name, body := range map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="r"><sheets><sheet name="Punkte" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Name</t></is></c><c r="B1"><v>7</v></c></row></sheetData></worksheet>`,
	} {
		f, _ := w.Create(name)
		_, _ = f.Write([]byte(body))
	}
	_ = w.Close()
	url := e.f.AddFile(testmoodle.CourseAlgo, 962, "punkte.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", zb.Bytes())
	v, err := readFile(t, e, fileArg(url)+`,"mode":"outline"`)
	if err != "" || v["samples"].(map[string]any)["1"] != "R1: Name | 7\n" {
		t.Errorf("sheet outline %v %s", v, err)
	}
	v, _ = readFile(t, e, fileArg(url)+`,"cells":"1!B1"`)
	if v["text"] != "R1: 7\n" {
		t.Errorf("cells %v", v["text"])
	}
	// An archive: its entries, then one of them.
	zb.Reset()
	w = zip.NewWriter(&zb)
	f, _ := w.Create("vorlage/Main.java")
	_, _ = f.Write([]byte("public class Main {\n  // TODO your code here\n}\n"))
	_ = w.Close()
	url = e.f.AddFile(testmoodle.CourseAlgo, 963, "vorlage.zip", "application/zip", zb.Bytes())
	v, _ = readFile(t, e, fileArg(url))
	if !strings.Contains(v["text"].(string), "vorlage/Main.java") {
		t.Errorf("listing %v", v)
	}
	v, err = readFile(t, e, fileArg(url)+`,"entry":"vorlage/Main.java"`)
	if err != "" || v["entry"] != "vorlage/Main.java" || len(v["markers"].([]any)) != 1 {
		t.Errorf("entry %v %s", v, err)
	}
	// An image: its size and the estimate, never the pixels.
	var ib bytes.Buffer
	_ = png.Encode(&ib, image.NewGray(image.Rect(0, 0, 2048, 1024)))
	url = e.f.AddFile(testmoodle.CourseAlgo, 964, "graph.png", "image/png", ib.Bytes())
	v, _ = readFile(t, e, fileArg(url))
	if v["kind"] != "image" || !strings.Contains(v["original"].(string), "about 700 tokens") || v["image"].(map[string]any)["width"].(float64) != 2048 {
		t.Errorf("image %v", v)
	}
	// Types without text.
	url = e.f.AddFile(testmoodle.CourseAlgo, 965, "talk.mp4", "video/mp4", []byte("....ftyp"))
	if _, err := readFile(t, e, fileArg(url)); !strings.Contains(err, "cannot be read as text") {
		t.Errorf("video %q", err)
	}
}

func TestReadFileRefusesOtherFiles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedNotes()
	for url, want := range map[string]string{
		"https://evil.example/webservice/pluginfile.php/77/mod_resource/content/1/notes.md": "not the address of a file on this Moodle site",
		"/webservice/pluginfile.php/78/mod_resource/content/1/other.md":                     "not part of the course's contents",
		"/mod/resource/view.php?id=5": "not the address of a file",
	} {
		if _, err := readFile(t, e, fileArg(url)); !strings.Contains(err, want) {
			t.Errorf("%s: %q", url, err)
		}
	}
	// A file linked from the course's contents (a section summary) is
	// part of it, whatever its context.
	e.f.Lock(func() {
		e.f.Files["/5/course/section/1/plan.txt"] = testmoodle.File{MIME: "text/plain", Data: []byte("Plan")}
		e.f.Contents[testmoodle.CourseAlgo][0]["summary"] = `<p><a href="` + e.f.URL() + `/pluginfile.php/5/course/section/1/plan.txt">Plan</a></p>`
	})
	if v, err := readFile(t, e, fileArg("/webservice/pluginfile.php/5/course/section/1/plan.txt")); err != "" || v["text"] != "Plan\n" {
		t.Errorf("linked file %v %q", v, err)
	}
	// Another course's file is refused before it is read.
	reads := e.f.FileReads
	a := e.call(tools.ToolReadFile, `{"courseId":13,`+fileArg(testmoodle.NotesURL)+`}`, tools.Confirm{})
	if !strings.Contains(a.Err, "not part of the course's contents") || e.f.FileReads != reads {
		t.Errorf("other course %q", a.Err)
	}
	// Too large.
	e.f.Lock(func() {
		e.f.Files[strings.TrimPrefix(testmoodle.NotesURL, testmoodle.FileScript)] = testmoodle.File{MIME: "text/plain", Data: make([]byte, 11<<20)}
	})
	if _, err := readFile(t, e, fileArg(testmoodle.NotesURL)); !strings.Contains(err, "larger than 10 MB") {
		t.Errorf("size %q", err)
	}
}

func TestReadFileScope(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedNotes()
	e.pol.Courses = []int64{testmoodle.CourseDB}
	if _, err := readFile(t, e, fileArg(testmoodle.NotesURL)); !strings.Contains(err, "not part of this connection's access") {
		t.Errorf("scope %q", err)
	}
	if e.f.FileReads != 0 {
		t.Error("a file of a course out of scope was read")
	}
}
