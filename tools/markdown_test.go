// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// The sidecar of the syllabus, and its manifest key.
const (
	pSyllabusMD = pSyllabus + ".md"
	mSyllabus   = "DB/00 General/syllabus.pdf"
)

// figurePDF is simplePDF where a page "[figure]" shows an image and no
// text.
func figurePDF(pages ...string) []byte {
	var objs []string
	add := func(s string) int { objs = append(objs, s); return len(objs) }
	add("<< /Type /Catalog /Pages 2 0 R >>")
	add("")
	add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	add("<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 1 >>\nstream\n\x00\nendstream")
	var kids []string
	for _, p := range pages {
		c := "q 500 0 0 700 0 0 cm /Im1 Do Q"
		if p != "[figure]" {
			c = "BT /F1 12 Tf 72 700 Td 14 TL (" + strings.ReplaceAll(p, "\n", ") Tj T* (") + ") Tj ET"
		}
		cs := add(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c), c))
		kids = append(kids, fmt.Sprintf("%d 0 R", add(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R >>", cs))))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /Resources << /Font << /F1 3 0 R >> /XObject << /Im1 4 0 R >> >> >>",
		strings.Join(kids, " "), len(kids))
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	for i, o := range objs {
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	b.WriteString("trailer\n<< /Root 1 0 R >>\n%%EOF\n")
	return b.Bytes()
}

// mdEnv is dlEnv whose syllabus is a real PDF: a page of text and a
// figure.
func mdEnv(t *testing.T) (*env, string, string) {
	t.Helper()
	e, root := dlEnv(t, tools.Options{})
	syl := dlFile{ctx: 801, path: "/", name: "syllabus.pdf"}.filePath()
	setFile(e, syl, string(figurePDF("Course syllabus\nWeek one: graphs", "[figure]")), testmoodle.LastWeek)
	return e, root, syl
}

// mdCounts is the answer's markdown counts.
func mdCounts(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	m, ok := v["markdown"].(map[string]any)
	if !ok {
		t.Fatalf("no markdown counts: %v", v)
	}
	return m
}

func num(m map[string]any, k string) int { f, _ := m[k].(float64); return int(f) }

// manifestOf reads the download manifest as JSON.
func manifestOf(t *testing.T, root string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "downloads", ".moodlemcp-download.json")) //nolint:gosec // the test's own temporary folder
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func manifestFile(t *testing.T, root, key string) map[string]any {
	t.Helper()
	f, _ := manifestOf(t, root)["files"].(map[string]any)[key].(map[string]any)
	if f == nil {
		t.Fatalf("manifest lacks %s", key)
	}
	return f
}

func skipped(v map[string]any) map[string]string {
	out := map[string]string{}
	l, _ := v["markdownSkipped"].([]any)
	for _, s := range l {
		m := s.(map[string]any)
		out[m["path"].(string)] = m["reason"].(string)
	}
	return out
}

func TestDownloadWritesMarkdownSidecars(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	v := download(t, e, `,"sections":["0","1"]`)
	md := readOn(t, root, pSyllabusMD)
	sum, _ := manifestFile(t, root, mSyllabus)["sha256"].(string)
	for _, want := range []string{
		"# syllabus.pdf\n", sum, "Pages: 2", "the file is the source",
		"<!-- page 1 -->\n## Course syllabus\nWeek one: graphs\n",
		"<!-- page 2 -->\n> ", "moodle_read_file", `"courseId":13`, `"as":"original","pages":"2"`, `moodle_graph_write op "figure"`,
		"Markdown version 10",
	} {
		if sum == "" || !strings.Contains(md, want) {
			t.Errorf("sidecar lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, `"pages":"1"`) || strings.Contains(md, testmoodle.Token) {
		t.Errorf("figure line on a text page, or the token:\n%s", md)
	}
	c := mdCounts(t, v)
	if num(c, "written") != 1 || num(c, "skipped") < 1 {
		t.Errorf("counts %v", c)
	}
	// A broken PDF and pptx: skipped with a reason, the download goes on.
	sk := skipped(v)
	if sk[pSheet] == "" || sk[pSlides] == "" || statuses(v)[pSheet] != "new" || readOn(t, root, pSheet) != "sheet one" {
		t.Errorf("skipped %v, statuses %v", sk, statuses(v))
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(pSheet+".md"))); !os.IsNotExist(err) {
		t.Errorf("a sidecar of a broken file: %v", err)
	}
	_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".part") {
			t.Errorf("temporary file left: %s", p)
		}
		return nil
	})
}

func TestDownloadMarkdownOnlyWhenTheFileChanges(t *testing.T) {
	t.Parallel()
	e, root, syl := mdEnv(t)
	download(t, e, `,"sections":["0"]`)
	path := filepath.Join(root, filepath.FromSlash(pSyllabusMD))
	old := time.Unix(testmoodle.LastWeek, 0)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	before := readOn(t, root, pSyllabusMD)
	v := download(t, e, `,"sections":["0"]`)
	fi, err := os.Stat(path)
	if err != nil || !fi.ModTime().Equal(old) || readOn(t, root, pSyllabusMD) != before {
		t.Errorf("an unchanged file's sidecar was written again: %v", err)
	}
	if c := mdCounts(t, v); num(c, "unchanged") != 1 || num(c, "written") != 0 {
		t.Errorf("counts %v", c)
	}
	// A new version on Moodle: a new sidecar.
	setFile(e, syl, string(figurePDF("Syllabus version two")), testmoodle.Now-3600)
	v = download(t, e, `,"sections":["0"]`)
	md := readOn(t, root, pSyllabusMD)
	sum, _ := manifestFile(t, root, mSyllabus)["sha256"].(string)
	if statuses(v)[pSyllabus] != "updated" || !strings.Contains(md, "Syllabus version two") || !strings.Contains(md, sum) ||
		strings.Contains(md, "Week one") || num(mdCounts(t, v), "written") != 1 {
		t.Errorf("after a change: %v %v\n%s", statuses(v), v["markdown"], md)
	}
	// A sidecar of an older generator: written again.
	m := manifestOf(t, root)
	m["files"].(map[string]any)[mSyllabus].(map[string]any)["markdown"].(map[string]any)["version"] = 0
	if err := os.WriteFile(filepath.Join(root, "downloads", ".moodlemcp-download.json"), mustJSON(t, m), 0o600); err != nil {
		t.Fatal(err)
	}
	if v = download(t, e, `,"sections":["0"]`); num(mdCounts(t, v), "written") != 1 {
		t.Errorf("an old sidecar kept: %v", v["markdown"])
	}
	// A missing sidecar: written again.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if v = download(t, e, `,"sections":["0"]`); num(mdCounts(t, v), "written") != 1 || !strings.Contains(readOn(t, root, pSyllabusMD), "version two") {
		t.Errorf("a missing sidecar not written: %v", v["markdown"])
	}
}

func TestDownloadMarkdownOptOut(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	for _, args := range []string{`,"dryRun":true`, `,"markdown":false`} {
		v := download(t, e, args)
		if _, ok := v["markdown"]; ok || v["markdownSkipped"] != nil {
			t.Errorf("%s: markdown in the answer: %v", args, v)
		}
	}
	_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".md") {
			t.Errorf("sidecar written without markdown: %s", p)
		}
		return nil
	})
	if readOn(t, root, pSyllabus) == "" {
		t.Error("the download itself did not run")
	}
}

func TestDownloadMarkdownNeverTakesAnotherFile(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	dir := filepath.Join(root, "downloads", "DB", "00 General")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(pSyllabusMD))
	if err := os.WriteFile(path, []byte("my notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := download(t, e, `,"sections":["0"]`)
	if readOn(t, root, pSyllabusMD) != "my notes" || skipped(v)[pSyllabus] == "" {
		t.Errorf("a file of the user's at the sidecar's name: %v", v["markdownSkipped"])
	}
	if runtime.GOOS == "windows" {
		return
	}
	// A symbolic link at the sidecar's name: never followed.
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	v = download(t, e, `,"sections":["0"]`)
	if b, _ := os.ReadFile(outside); string(b) != "outside" || skipped(v)[pSyllabus] == "" { //nolint:gosec // the test's own temporary file
		t.Errorf("through a symlink: %q %v", b, v["markdownSkipped"])
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v", err)
	}
}

func TestDownloadMarkdownSkipsFilesOverTheReadLimit(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	download(t, e, `,"sections":["0"]`)
	// The file on disk grows past what is read as text (the manifest
	// agrees, so it is still Moodle's file), and its sidecar is gone.
	big := []byte("%PDF-1.4\n" + strings.Repeat("x", 10<<20))
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(pSyllabus)), big, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(pSyllabusMD))); err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, root)
	sum := sha256.Sum256(big)
	m["files"].(map[string]any)[mSyllabus].(map[string]any)["sha256"] = hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(root, "downloads", ".moodlemcp-download.json"), mustJSON(t, m), 0o600); err != nil {
		t.Fatal(err)
	}
	v := download(t, e, `,"sections":["0"]`)
	if r := skipped(v)[pSyllabus]; !strings.Contains(r, "10 MB") {
		t.Errorf("reason %q: %v", r, v)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(pSyllabusMD))); !os.IsNotExist(err) {
		t.Errorf("a sidecar over the limit: %v", err)
	}
}

func TestDownloadMarkdownLeavesAChangedFileAndAMoodleName(t *testing.T) {
	t.Parallel()
	e, root, _ := mdEnv(t)
	// A file from Moodle named like the syllabus's sidecar.
	e.f.Lock(func() {
		s := e.f.Contents[dlCourse][0]
		s["modules"] = append(s["modules"].([]map[string]any),
			dlModule(e.f, 709, "Notes", "resource", 809, dlFile{ctx: 809, path: "/", name: "syllabus.pdf.md", data: "notes from Moodle"}))
	})
	v := download(t, e, `,"sections":["0"]`)
	if readOn(t, root, pSyllabusMD) != "notes from Moodle" || !strings.Contains(skipped(v)[pSyllabus], "from Moodle") {
		t.Errorf("a Moodle file at the sidecar's name: %v", v["markdownSkipped"])
	}
	// A file changed here (Moodle's is the same): no sidecar from it.
	e2, root2, _ := mdEnv(t)
	download(t, e2, `,"sections":["0"]`)
	if err := os.WriteFile(filepath.Join(root2, filepath.FromSlash(pSyllabus)), figurePDF("my own notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root2, filepath.FromSlash(pSyllabusMD))); err != nil {
		t.Fatal(err)
	}
	v = download(t, e2, `,"sections":["0"]`)
	if !strings.Contains(skipped(v)[pSyllabus], "changed here") {
		t.Errorf("a changed file: %v", v["markdownSkipped"])
	}
}

// deckPPTX is a presentation of one slide: a title and a picture.
func deckPPTX(t *testing.T) []byte {
	t.Helper()
	const ns = `xmlns:p="p" xmlns:a="a" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	files := []string{
		"ppt/presentation.xml", `<p:presentation ` + ns + `><p:sldIdLst><p:sldId id="256" r:id="rId2"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels", `<Relationships><Relationship Id="rId2" Target="slides/slide1.xml"/></Relationships>`,
		"ppt/slides/slide1.xml", `<p:sld ` + ns + `><p:cSld><p:spTree><p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>` +
			`<p:txBody><a:p><a:r><a:t>Graphen</a:t></a:r></a:p></p:txBody></p:sp>` +
			`<p:pic><p:nvPicPr><p:cNvPr id="4" descr="Graph"/></p:nvPicPr></p:pic></p:spTree></p:cSld></p:sld>`,
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := 0; i+1 < len(files); i += 2 {
		f, err := w.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(files[i+1]))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDownloadMarkdownOfSlides(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	setFile(e, dlFile{ctx: 803, path: "/", name: "kap1.pptx"}.filePath(), string(deckPPTX(t)), testmoodle.LastWeek)
	download(t, e, `,"kinds":["slides"]`)
	md := readOn(t, root, pSlides+".md")
	for _, want := range []string{"- Slides: 1", "<!-- slide 1 -->\n> Slide 1 is mostly a figure: fetch the file with moodle_read_file", "## Graphen"} {
		if !strings.Contains(md, want) {
			t.Errorf("lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, `"pages"`) {
		t.Errorf("pages of a pptx:\n%s", md)
	}
}
