// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// dlCourse is the course the download tests fill (the fake's DB course,
// short name DB).
const dlCourse = testmoodle.CourseDB

// dlEnv is newEnv with a data folder (root) and the given options.
func dlEnv(t *testing.T, opts tools.Options) (*env, string) {
	t.Helper()
	f := testmoodle.New(t)
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(root, 0o750); err != nil {
		t.Fatal(err)
	}
	opts.DataDir = root
	opts.Now = func() time.Time { return time.Unix(testmoodle.Now, 0) }
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, opts)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, f: f, reg: reg, sess: &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, pol: &recPolicy{}}
	seedDownload(e.f)
	return e, root
}

// dlFile is a file of the download course.
type dlFile struct {
	ctx            int64
	path, name     string
	data           string
	size, modified int64 // size 0: the data's
}

func (d dlFile) filePath() string {
	return "/" + itoa(d.ctx) + "/mod_resource/content/1" + d.path + d.name
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// dlModule builds a module of the contents with its files.
func dlModule(f *testmoodle.Fake, id int64, name, modname string, ctx int64, files ...dlFile) map[string]any {
	var contents []map[string]any
	for _, d := range files {
		size := d.size
		if size == 0 {
			size = int64(len(d.data))
		}
		mod := cmpOr(d.modified, testmoodle.LastWeek)
		p := d.filePath()
		f.Files[p] = testmoodle.File{MIME: "application/pdf", Data: []byte(d.data)}
		contents = append(contents, map[string]any{"type": "file", "filename": d.name, "filepath": cmpStr(d.path, "/"), "filesize": size,
			"fileurl":  f.URL() + testmoodle.FileScript + (&url.URL{Path: p}).EscapedPath() + "?forcedownload=1",
			"mimetype": "application/pdf", "timemodified": mod})
	}
	return map[string]any{"id": id, "name": name, "instance": id, "modname": modname, "contextid": ctx, "contents": contents}
}

func cmpOr(a, b int64) int64 {
	if a != 0 {
		return a
	}
	return b
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// seedDownload fills the download course: a single-file resource, a
// folder with a subfolder and two names that differ only in case, slides,
// a URL activity, a reserved Windows name, a file of another context and
// an assignment's section.
func seedDownload(f *testmoodle.Fake) {
	f.Lock(func() {
		if f.Files == nil {
			f.Files = map[string]testmoodle.File{}
		}
		f.Contents[dlCourse] = []map[string]any{
			{"id": 30, "name": "General", "section": 0, "modules": []map[string]any{
				dlModule(f, 701, "Syllabus", "resource", 801, dlFile{ctx: 801, path: "/", name: "syllabus.pdf", data: "syllabus"}),
			}},
			{"id": 31, "name": "Week 1: Intro", "section": 1, "modules": []map[string]any{
				dlModule(f, 702, "Übungsblätter", "folder", 802,
					dlFile{ctx: 802, path: "/", name: "Blatt 1.pdf", data: "sheet one"},
					dlFile{ctx: 802, path: "/", name: "blatt 1.PDF", data: "sheet one upper"},
					dlFile{ctx: 802, path: "/Lösungen/", name: "Lösung 1.pdf", data: "solution one"}),
				dlModule(f, 703, "Folien Kapitel 1", "resource", 803, dlFile{ctx: 803, path: "/", name: "kap1.pptx", data: "slides"}),
				{"id": 704, "name": "Video", "instance": 704, "modname": "url", "contents": []map[string]any{{"type": "url",
					"filename": "Video", "filepath": "", "filesize": 0, "fileurl": "https://video.example/watch?v=1"}}},
				dlModule(f, 705, "CON", "resource", 805, dlFile{ctx: 805, path: "/", name: "CON.pdf", data: "reserved"}),
				dlModule(f, 706, "Stray", "resource", 806, dlFile{ctx: 999, path: "/", name: "stray.pdf", data: "elsewhere"}),
			}},
			{"id": 32, "name": "Week 2", "section": 2, "modules": []map[string]any{
				{"id": 601, "name": "DB sheet", "instance": 63, "modname": "assign", "contextid": 807},
				dlModule(f, 708, "Blatt 2", "resource", 808, dlFile{ctx: 808, path: "/", name: "blatt2.pdf", data: "sheet two"}),
			}},
		}
		// The assignment of week 2 is due in three days.
		f.Assignments[dlCourse][0]["duedate"] = testmoodle.DueSoon
	})
}

// download runs moodle_download on the download course.
func download(t *testing.T, e *env, args string) map[string]any {
	t.Helper()
	a := e.call(tools.ToolDownload, `{"courseId":13`+args+`}`, tools.Confirm{})
	if a.Err != "" {
		t.Fatalf("moodle_download: %s", a.Err)
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// statuses maps each listed path to its status.
func statuses(v map[string]any) map[string]string {
	out := map[string]string{}
	for _, f := range v["files"].([]any) {
		m := f.(map[string]any)
		out[m["path"].(string)] = m["status"].(string)
	}
	return out
}

func readOn(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // the test's own temporary folder
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func fileReads(f *testmoodle.Fake) int {
	n := 0
	f.Lock(func() { n = f.FileReads })
	return n
}

const (
	pSyllabus = "downloads/DB/00 General/syllabus.pdf"
	pSheet    = "downloads/DB/01 Week 1 Intro/Übungsblätter/Blatt 1.pdf"
	pSolution = "downloads/DB/01 Week 1 Intro/Übungsblätter/Lösungen/Lösung 1.pdf"
	pSlides   = "downloads/DB/01 Week 1 Intro/kap1.pptx"
	pCON      = "downloads/DB/01 Week 1 Intro/_CON.pdf"
	pSheet2   = "downloads/DB/02 Week 2/blatt2.pdf"
)

func TestDownloadIsOfferedOnlyWithADataFolder(t *testing.T) {
	t.Parallel()
	plain := newEnv(t)
	if _, ok := plain.reg.Lookup(tools.ToolDownload); ok {
		t.Error("moodle_download without a data folder")
	}
	e, _ := dlEnv(t, tools.Options{})
	tl, ok := e.reg.Lookup(tools.ToolDownload)
	if !ok || tl.Group != tools.GroupLocal || tl.Annotations.ReadOnly || tl.Annotations.Destructive {
		t.Fatalf("tool %+v", tl)
	}
	if !slices.ContainsFunc(e.reg.Allowed(&tools.StaticPolicy{}), func(t *tools.Tool) bool { return t.Name == tools.ToolDownload }) {
		t.Error("a host that sets the folder offers the tool without --allow-write")
	}
}

func TestDownloadSavesTheLayoutAndListsLinks(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	v := download(t, e, ``)
	st := statuses(v)
	for _, p := range []string{pSyllabus, pSheet, pSolution, pSlides, pCON, pSheet2} {
		if st[p] != "new" {
			t.Errorf("%s: %q, want new (all %v)", p, st[p], st)
		}
	}
	if readOn(t, root, pSheet) != "sheet one" || readOn(t, root, pSolution) != "solution one" || readOn(t, root, pCON) != "reserved" {
		t.Error("contents differ")
	}
	// Two names that differ only in case: the second gets a stable suffix.
	var upper string
	for p := range st {
		if strings.Contains(p, "blatt 1 [") && strings.HasSuffix(p, "].PDF") {
			upper = p
		}
	}
	if upper == "" || readOn(t, root, upper) != "sheet one upper" {
		t.Errorf("the case collision: %v", st)
	}
	if st["downloads/DB/01 Week 1 Intro/stray.pdf"] != "failed" {
		t.Errorf("a file of another context must not be fetched: %v", st)
	}
	links, _ := v["links"].([]any)
	if len(links) != 1 || !strings.Contains(string(mustJSON(t, links)), "video.example") {
		t.Errorf("links %v", links)
	}
	if v["folder"] != "downloads" || v["bytes"].(map[string]any)["written"].(float64) <= 0 {
		t.Errorf("answer %v", v)
	}
	man, err := os.ReadFile(filepath.Join(root, "downloads", ".moodlemcp-download.json")) //nolint:gosec // the test's own temporary folder
	if err != nil || !strings.Contains(string(man), `"sha256"`) || strings.Contains(string(man), testmoodle.Token) {
		t.Errorf("manifest %s %v", man, err)
	}
	// Nothing outside the data folder, and no temporary file inside it.
	entries, _ := os.ReadDir(filepath.Dir(root))
	if len(entries) != 1 {
		t.Errorf("files beside the data folder: %v", entries)
	}
	_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".part") {
			t.Errorf("temporary file left: %s", p)
		}
		return nil
	})
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// setFile changes a file of the download course on Moodle: new bytes and
// time.
func setFile(e *env, path, data string, modified int64) {
	e.f.Lock(func() {
		e.f.Files[path] = testmoodle.File{MIME: "application/pdf", Data: []byte(data)}
		for _, s := range e.f.Contents[dlCourse] {
			for _, m := range s["modules"].([]map[string]any) {
				cs, _ := m["contents"].([]map[string]any)
				for _, c := range cs {
					if u, _ := c["fileurl"].(string); strings.Contains(u, (&url.URL{Path: path}).EscapedPath()) {
						c["timemodified"], c["filesize"] = modified, len(data)
					}
				}
			}
		}
	})
}

func TestDownloadAgainFetchesOnlyChanges(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	download(t, e, ``)
	reads := fileReads(e.f)
	v := download(t, e, ``)
	if fileReads(e.f) != reads {
		t.Errorf("a second run fetched %d files", fileReads(e.f)-reads)
	}
	if n := len(v["files"].([]any)); n != 1 || v["totals"].(map[string]any)["unchanged"].(float64) < 6 {
		t.Errorf("a second run lists %d files (only the failed one expected): %v", n, v["totals"])
	}
	sheet := dlFile{ctx: 802, path: "/", name: "Blatt 1.pdf"}.filePath()
	setFile(e, sheet, "sheet one v2", testmoodle.Now-3600)
	v = download(t, e, ``)
	if statuses(v)[pSheet] != "updated" || readOn(t, root, pSheet) != "sheet one v2" || fileReads(e.f) != reads+1 {
		t.Errorf("a changed file: %v, %q, %d reads", statuses(v)[pSheet], readOn(t, root, pSheet), fileReads(e.f)-reads)
	}
}

func TestDownloadNeverOverwritesALocalEdit(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	download(t, e, ``)
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(pSheet)), []byte("my notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	sheet := dlFile{ctx: 802, path: "/", name: "Blatt 1.pdf"}.filePath()
	setFile(e, sheet, "sheet one v2", testmoodle.Now-3600)
	v := download(t, e, `,"detail":"full"`)
	beside := "downloads/DB/01 Week 1 Intro/Übungsblätter/Blatt 1 (moodle 2026-12-11).pdf"
	if statuses(v)[pSheet] != "kept-local-edit" || readOn(t, root, pSheet) != "my notes" || readOn(t, root, beside) != "sheet one v2" {
		t.Fatalf("a local edit: %v", v["files"])
	}
	if !strings.Contains(string(mustJSON(t, v["files"])), `"savedAs":"`+beside) {
		t.Errorf("savedAs missing: %v", v["files"])
	}
	reads := fileReads(e.f)
	v = download(t, e, `,"detail":"full"`)
	if statuses(v)[pSheet] != "unchanged" || fileReads(e.f) != reads {
		t.Errorf("a third run fetches the kept version again: %v", statuses(v)[pSheet])
	}
}

func TestDownloadAdoptsAnEqualFileItDidNotWrite(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	if err := os.MkdirAll(filepath.Join(root, "downloads", "DB", "00 General"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(pSyllabus)), []byte("syllabus"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := download(t, e, `,"detail":"full","sections":["0"]`)
	if statuses(v)[pSyllabus] != "unchanged" {
		t.Errorf("an equal file: %v", v["files"])
	}
	entries, _ := os.ReadDir(filepath.Join(root, "downloads", "DB", "00 General"))
	if len(entries) != 1 {
		t.Errorf("a copy was left beside an equal file: %v", entries)
	}
}

func TestDownloadSelection(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	for _, tc := range []struct {
		args string
		want []string
	}{
		{`,"kinds":["solution"]`, []string{pSolution}},
		{`,"kinds":["slides"]`, []string{pSlides}},
		{`,"sections":["2"]`, []string{pSheet2}},
		{`,"sections":["week 2"]`, []string{pSheet2}},
		{`,"due":"week"`, []string{pSheet2}},
		{`,"since":"2026-12-12"`, nil},
		{`,"subject":"Lösung"`, []string{pSolution}},
	} {
		v := download(t, e, `,"dryRun":true`+tc.args)
		var got []string
		for p := range statuses(v) {
			got = append(got, p)
		}
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.args, got, tc.want)
		}
	}
	v := download(t, e, `,"dryRun":true,"subject":"Databases"`)
	if c := v["courses"].([]any); len(c) != 1 || c[0].(map[string]any)["subject"] != "course name" {
		t.Errorf("subject by course name: %v", v["courses"])
	}
	if fileReads(e.f) != 0 {
		t.Errorf("a dry run fetched %d files", fileReads(e.f))
	}
}

func TestDownloadInto(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	v := download(t, e, `,"into":"WS26/exam","sections":["0"]`)
	if statuses(v)["downloads/WS26/exam/DB/00 General/syllabus.pdf"] != "new" || readOn(t, root, "downloads/WS26/exam/DB/00 General/syllabus.pdf") != "syllabus" {
		t.Errorf("into: %v", v["files"])
	}
	for _, bad := range []string{"../x", "/abs", "a/../../b", `C:\x`} {
		a := e.call(tools.ToolDownload, `{"courseId":13,"into":`+quote(bad)+`}`, tools.Confirm{})
		if !strings.Contains(a.Err, "into must be a folder below") {
			t.Errorf("into %q: %q", bad, a.Err)
		}
	}
}

func TestDownloadOverTheLimitsFetchesNothing(t *testing.T) {
	t.Parallel()
	for _, lim := range []tools.DownloadLimits{{Files: 2}, {TotalBytes: 20}, {FileBytes: 10}} {
		e, root := dlEnv(t, tools.Options{DownloadLimits: lim})
		v := download(t, e, ``)
		if v["planOnly"] != true || fileReads(e.f) != 0 || v["limits"] == nil {
			t.Errorf("%+v: %v", lim, v)
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(pSheet))); !os.IsNotExist(err) {
			t.Errorf("%+v: a file was written", lim)
		}
	}
}

func TestDownloadStreamLimitAndCutStream(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{DownloadLimits: tools.DownloadLimits{FileBytes: 12}})
	// Moodle's size says 6 bytes, the stream sends 40: refused on the stream.
	sheet := dlFile{ctx: 808, path: "/", name: "blatt2.pdf"}.filePath()
	e.f.Lock(func() {
		e.f.Files[sheet] = testmoodle.File{MIME: "application/pdf", Data: []byte(strings.Repeat("x", 40)), Chunked: true}
		syl := dlFile{ctx: 801, path: "/", name: "syllabus.pdf"}.filePath()
		e.f.Files[syl] = testmoodle.File{MIME: "application/pdf", Data: []byte("syllabus"), Cut: 3}
	})
	v := download(t, e, `,"sections":["0","2"]`)
	st := statuses(v)
	if st[pSheet2] != "failed" || st[pSyllabus] != "failed" {
		t.Errorf("statuses %v", v["files"])
	}
	for _, p := range []string{pSheet2, pSyllabus} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); !os.IsNotExist(err) {
			t.Errorf("%s: a partial file was kept", p)
		}
	}
	_ = filepath.WalkDir(root, func(p string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".part") {
			t.Errorf("temporary file left: %s", p)
		}
		return nil
	})
}

func TestDownloadRefusesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "downloads"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "downloads", "DB")); err != nil {
		t.Fatal(err)
	}
	v := download(t, e, ``)
	for p, s := range statuses(v) {
		if s != "failed" {
			t.Errorf("%s: %s through a symlink", p, s)
		}
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("files written outside the data folder: %v", entries)
	}
	// The download folder itself as a symlink.
	e2, root2 := dlEnv(t, tools.Options{})
	if err := os.Symlink(outside, filepath.Join(root2, "downloads")); err != nil {
		t.Fatal(err)
	}
	a := e2.call(tools.ToolDownload, `{"courseId":13}`, tools.Confirm{})
	if !strings.Contains(a.Err, "symbolic link") {
		t.Errorf("a download folder that is a symlink: %q", a.Err)
	}
}

func TestDownloadFolderMissing(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	a := e.call(tools.ToolDownload, `{"courseId":13}`, tools.Confirm{})
	if !strings.Contains(a.Err, "data folder is missing") {
		t.Errorf("err %q", a.Err)
	}
}

func TestDownloadIntoTheDataFolderItself(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{DownloadFolder: "."})
	v := download(t, e, `,"sections":["0"]`)
	if statuses(v)["DB/00 General/syllabus.pdf"] != "new" || readOn(t, root, "DB/00 General/syllabus.pdf") != "syllabus" {
		t.Errorf("folder .: %v", v["files"])
	}
}

func TestDownloadAnswersMatchTheSchema(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{DownloadLimits: tools.DownloadLimits{Files: 1}})
	tl, _ := e.reg.Lookup(tools.ToolDownload)
	for _, args := range []string{``, `,"dryRun":true,"detail":"full","subject":"Lösung"`} {
		v := download(t, e, args)
		if err := resolved(t, tl.OutputSchema).Validate(v); err != nil {
			t.Errorf("%s: %v", args, err)
		}
	}
}

func TestListFunctionsNamesTheDownloads(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	if v := e.ok(tools.ToolListFunctions, `{"filter":"core_course"}`); !strings.Contains(string(mustJSON(t, v)), `"downloads":"on`) {
		t.Errorf("setup %v", v["setup"])
	}
	if v := newEnv(t).ok(tools.ToolListFunctions, `{"filter":"core_course"}`); !strings.Contains(string(mustJSON(t, v)), `"downloads":"off`) {
		t.Errorf("setup %v", v["setup"])
	}
}

func TestDownloadEdges(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	for args, want := range map[string]string{
		`{"courseId":13,"subject":"x y"}`:      "subject: one or more words",
		`{"courseId":13,"since":"2026-13-45"}`: "since: YYYY-MM-DD",
	} {
		if a := e.call(tools.ToolDownload, args, tools.Confirm{}); !strings.Contains(a.Err, want) {
			t.Errorf("%s: %q", args, a.Err)
		}
	}
	// Files of another site are links, never fetched.
	if a := e.call(tools.ToolDownload, `{"courseId":12,"dryRun":true}`, tools.Confirm{}); !strings.Contains(string(a.Value), "moodle.invalid") {
		t.Errorf("links %s %s", a.Value, a.Err)
	}
	// A broken manifest: existing files are the user's, new versions go
	// beside them; a name for the new version that is taken fails.
	download(t, e, `,"sections":["0","2"]`)
	if err := os.WriteFile(filepath.Join(root, "downloads", ".moodlemcp-download.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "downloads", "DB", "02 Week 2", "blatt2 (moodle 2026-12-04).pdf"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(pSyllabus)), []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := download(t, e, `,"sections":["0","2"]`)
	st := statuses(v)
	if !strings.Contains(v["note"].(string), "manifest could not be read") || st[pSheet2] != "failed" || st[pSyllabus] != "kept-local-edit" {
		t.Errorf("broken manifest: %v %v", v["note"], v["files"])
	}
	// Contents Moodle does not answer are an error of the answer.
	e.f.Offer("core_course_get_contents", false)
	if v = download(t, e, `,"dryRun":true`); v["incomplete"] != true {
		t.Errorf("no contents: %v", v)
	}
}

func TestDownloadMoreEdges(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	if a := e.call(tools.ToolDownload, `{"courseId":999}`, tools.Confirm{}); a.Err == "" {
		t.Error("a course the user is not in")
	}
	into := strings.TrimSuffix(strings.Repeat(strings.Repeat("i", 32)+"/", 6), "/")
	e.f.Lock(func() { e.f.Contents[dlCourse][0]["name"] = strings.Repeat("g", 100) })
	v := download(t, e, `,"dryRun":true,"sections":["0"],"into":"`+into+`"`)
	e.f.Lock(func() { e.f.Contents[dlCourse][0]["name"] = "General" })
	if !strings.Contains(string(mustJSON(t, v["files"])), "the path would be too long") {
		t.Errorf("a long path: %v", v["files"])
	}
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		return
	}
	download(t, e, `,"sections":["0"]`)
	p := filepath.Join(root, filepath.FromSlash(pSyllabus))
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o600) })
	setFile(e, dlFile{ctx: 801, path: "/", name: "syllabus.pdf"}.filePath(), "syllabus v2", testmoodle.Now-3600)
	if st := statuses(download(t, e, `,"sections":["0"]`)); st[pSyllabus] != "failed" {
		t.Errorf("an unreadable file: %v", st)
	}
}

// A downloads folder the user made read-only: a file still lands in a
// subfolder that can be written, but the manifest cannot, and the answer
// says so and that the next download may fetch these files again, so a
// lost record never passes silently.
func TestDownloadUnwritableManifestIsNamed(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("folder permissions do not hold on Windows or for root")
	}
	e, root := dlEnv(t, tools.Options{})
	download(t, e, `,"markdown":false`)
	dl := filepath.Join(root, "downloads")
	if err := os.Chmod(dl, 0o500); err != nil { //nolint:gosec // the test's own temporary folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dl, 0o700) }) //nolint:gosec // let the temporary folder be removed
	e.f.AddFile(dlCourse, 990, "Blatt 9.txt", "text/plain", []byte("sheet nine"))
	v := download(t, e, `,"markdown":false`)
	var added string
	for p, s := range statuses(v) {
		if s == "new" {
			added = p
		}
	}
	if added == "" || readOn(t, root, added) != "sheet nine" {
		t.Fatalf("the new file did not land: %v", statuses(v))
	}
	if !strings.Contains(fmt.Sprint(v["errors"]), "the manifest could not be written") ||
		!strings.Contains(fmt.Sprint(v["errors"]), "may fetch these files again") || v["incomplete"] != true {
		t.Errorf("no note on the manifest: %v", v)
	}
}

// A sidecar that cannot be written (the user made the folder read-only)
// is skipped with the disk's reason; the file itself stays as it is and
// the download does not fail.
func TestDownloadUnwritableSidecarIsSkipped(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("folder permissions do not hold on Windows or for root")
	}
	e, root, _ := mdEnv(t)
	download(t, e, `,"sections":["0"],"markdown":false`)
	dir := filepath.Dir(filepath.Join(root, filepath.FromSlash(pSyllabus)))
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // the test's own temporary folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // let the temporary folder be removed
	v := download(t, e, `,"sections":["0"],"detail":"full"`)
	skipped := list(v["markdownSkipped"])
	if len(skipped) != 1 || obj(skipped[0])["path"] != pSyllabus ||
		!strings.Contains(fmt.Sprint(obj(skipped[0])["reason"]), "could not be read or written in the data folder") {
		t.Errorf("skipped sidecars: %v", v["markdownSkipped"])
	}
	if st := statuses(v); st[pSyllabus] != "unchanged" {
		t.Errorf("the file: %v", st)
	}
}
