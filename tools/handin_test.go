// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// handInEnv is a data folder with files, writes on, and assignment 61
// with a file part (configs) holding the given text and files.
func handInEnv(t *testing.T, configs map[string]string, text string, saved ...testmoodle.DraftFile) (*env, string) {
	t.Helper()
	e, root := dlEnv(t, tools.Options{})
	e.pol.Write = true
	e.f.SeedSubmission(61, configs, text, saved...)
	put(t, root, "algo/sheet1.pdf", "my solution")
	put(t, root, "code.zip", "PK code")
	return e, root
}

func put(t *testing.T, root, rel, data string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func draft(name, data string) testmoodle.DraftFile {
	return testmoodle.DraftFile{Path: "/", Name: name, Data: []byte(data)}
}

// saved reads what assignment 61 holds: "path+name=content" sorted, and
// the text.
func (e *env) saved() (files []string, text string) {
	e.t.Helper()
	var st moodle.SubmissionStatus
	e.f.Lock(func() {
		raw, _ := json.Marshal(e.f.Status[61])
		if err := json.Unmarshal(raw, &st); err != nil {
			e.t.Fatal(err)
		}
		for _, f := range st.Own().Files() {
			_, p, _ := strings.Cut(f.URL, testmoodle.FileScript)
			files = append(files, f.Path+f.Name+"="+string(e.f.Files[p].Data))
		}
	})
	slices.Sort(files)
	text, _, _ = st.Own().OnlineText()
	return files, text
}

var twenty = map[string]string{"maxfilesubmissions": "20", "maxsubmissionsizebytes": "1000", "filetypeslist": ""}

const handInArgs = `{"assignmentId":61,"files":["algo/sheet1.pdf","code.zip"]}`

func TestSaveFiles(t *testing.T) {
	t.Parallel()
	const text = `<p>See <span lang="de" class="multilang">Lösung</span> &amp; more</p>`
	e, _ := handInEnv(t, twenty, text, draft("sheet1.pdf", "old"), testmoodle.DraftFile{Path: "/src/", Name: "main.go", Data: []byte("package main")})
	p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	if e.f.Uploads != 0 {
		t.Error("a preview uploaded a file")
	}
	raw, _ := json.Marshal(p.Preview)
	if strings.Contains(string(raw), "filesRemoved") {
		t.Errorf("the preview names removed files, but none go: %s", raw)
	}
	for _, want := range []string{"Sheet 1", `"onlineText":"stays as it is"`, "Replaces the saved sheet1.pdf.", `"name":"main.go"`, `"action":"kept"`, `"from":"code.zip"`, `"action":"new"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the preview does not say %s: %s", want, raw)
		}
	}
	a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{})
	if a.Err != "" || !bytes.Contains(a.Value, []byte(`"accepted":true`)) || bytes.Contains(a.Value, []byte(`"note"`)) {
		t.Fatalf("save: %q %s", a.Err, a.Value)
	}
	files, got := e.saved()
	if want := []string{"/code.zip=PK code", "/sheet1.pdf=my solution", "/src/main.go=package main"}; !slices.Equal(files, want) {
		t.Errorf("saved %q, want %q", files, want)
	}
	if got != text {
		t.Errorf("the online text changed to %q", got)
	}
	// The confirmation is used up: a repeat sends nothing.
	if a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{}); a.Err == "" || writes(e) != 1 {
		t.Errorf("the confirmation worked twice: %q", a.Err)
	}
}

func TestSaveFilesOneFileOnly(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, map[string]string{"maxfilesubmissions": "1"}, "", draft("old.pdf", "old"))
	args := `{"assignmentId":61,"files":["algo/sheet1.pdf"]}`
	p := e.preview(tools.ToolSaveFiles, args, tools.Confirm{})
	if !strings.Contains(p.Preview.Warning, "Takes out of the submission: old.pdf.") {
		t.Errorf("the warning does not name the file that goes: %q", p.Preview.Warning)
	}
	if a := e.call(tools.ToolSaveFiles, withConfirm(args, p.Token), tools.Confirm{}); a.Err != "" {
		t.Fatal(a.Err)
	}
	if files, _ := e.saved(); !slices.Equal(files, []string{"/sheet1.pdf=my solution"}) {
		t.Errorf("saved %q", files)
	}
	e.fails(tools.ToolSaveFiles, handInArgs, "takes 1 file and there would be 2")
}

func TestSaveFilesRemove(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, map[string]string{"maxfilesubmissions": "2"}, "", draft("a.pdf", "a"), draft("b.pdf", "b"))
	e.fails(tools.ToolSaveFiles, `{"assignmentId":61,"files":["code.zip"]}`, "saved now: a.pdf, b.pdf")
	e.fails(tools.ToolSaveFiles, `{"assignmentId":61,"files":["code.zip"],"remove":["c.pdf"]}`, `"c.pdf" is not among`)
	args := `{"assignmentId":61,"files":["code.zip"],"remove":["a.pdf"]}`
	raw, _ := json.Marshal(e.preview(tools.ToolSaveFiles, args, tools.Confirm{}).Preview.Details)
	if s := string(raw); !strings.Contains(s, `"filesRemoved":["a.pdf"]`) || strings.Contains(s, "onlineText") {
		t.Errorf("the preview's details: %s", s)
	}
	if a := e.confirmed(tools.ToolSaveFiles, args); a.Err != "" {
		t.Fatal(a.Err)
	}
	if files, _ := e.saved(); !slices.Equal(files, []string{"/b.pdf=b", "/code.zip=PK code"}) {
		t.Errorf("saved %q", files)
	}
}

func TestSaveFilesRefusals(t *testing.T) {
	t.Parallel()
	limits := map[string]string{"maxfilesubmissions": "5", "maxsubmissionsizebytes": "8", "filetypeslist": ".pdf, .ZIP"}
	e, root := handInEnv(t, limits, "")
	put(t, root, "empty.pdf", "")
	put(t, root, "b/code.zip", "x")
	put(t, root, "note.txt", "x")
	put(t, root, "a&b.pdf", "x")
	put(t, root, ".secret/x.pdf", "x")
	if err := os.Symlink(filepath.Join(root, "code.zip"), filepath.Join(root, "link.zip")); err != nil {
		t.Skip("no symbolic links here")
	}
	for args, want := range map[string]string{
		`"files":["algo/sheet1.pdf"]`:         "takes files up to 8 bytes",
		`"files":["note.txt"]`:                "not of a type the assignment takes (.pdf, .zip)",
		`"files":["empty.pdf"]`:               "is empty",
		`"files":["code.zip","b/code.zip"]`:   `two of the files are named "code.zip"`,
		`"files":["a&b.pdf"]`:                 "rename the file first",
		`"files":[".secret/x.pdf"]`:           "without hidden files",
		`"files":["../code.zip"]`:             "without hidden files",
		`"files":["link.zip"]`:                "symbolic link",
		`"files":["algo"]`:                    "not a plain path",
		`"files":["missing.pdf"]`:             "is not in the data folder",
		`"files":["/etc/hostname"]`:           "not a plain path",
		`"files":[]`:                          "files",
		`"files":["code.zip"],"remove":["x"]`: "is not among",
	} {
		e.fails(tools.ToolSaveFiles, `{"assignmentId":61,`+args+`}`, want)
	}
	e.fails(tools.ToolSaveFiles, `{"assignmentId":62,"files":["code.zip"]}`, "already handed in")
	e.fails(tools.ToolSaveFiles, `{"assignmentId":4711,"files":["code.zip"]}`, "invalidrecord")
	e.fails(tools.ToolSaveFiles, `{"assignmentId":0,"files":["code.zip"]}`, "positive")
	e.fails(tools.ToolSaveFiles, `{"assignmentId":1,"files":["code.zip"]}`, "invalidrecord")
	e.pol.Courses = []int64{testmoodle.CourseDB}
	e.fails(tools.ToolSaveFiles, `{"assignmentId":61,"files":["code.zip"]}`, "not part")
	if writes(e) != 0 || e.f.Uploads != 0 {
		t.Error("a refused call sent something")
	}
}

// Saving files sends the text again, and only the website can carry the
// images inside one.
func TestSaveFilesKeepsTextWithImages(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, twenty, `<p><img src="@@PLUGINFILE@@/plot.png"></p>`)
	e.fails(tools.ToolSaveFiles, handInArgs, "images or files inside")
}

func TestSaveFilesWithoutFilePart(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, nil, "")
	e.fails(tools.ToolSaveFiles, handInArgs, "takes no files")
	// Without readable settings the submission's own parts tell.
	e.f.Lock(func() {
		delete(e.f.Assignments[testmoodle.CourseAlgo][0], "configs")
		sub := e.f.Status[61]["lastattempt"].(map[string]any)["submission"].(map[string]any)
		sub["plugins"] = sub["plugins"].([]map[string]any)[:1] // the online text
	})
	e.fails(tools.ToolSaveFiles, handInArgs, "takes no files")
}

// A first submission: Moodle shows no parts yet, and the limits come from
// the settings alone.
func TestSaveFilesFirstTime(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, twenty, "")
	e.f.Lock(func() {
		e.f.Status[61] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"},
			"canedit": true}, "warnings": []any{}}
		e.f.Assignments[testmoodle.CourseAlgo][0]["submissiondrafts"] = 0
	})
	p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	if !strings.Contains(p.Preview.Warning, "saving hands the files in for grading") {
		t.Errorf("no warning that saving hands in: %q", p.Preview.Warning)
	}
	if a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{}); a.Err != "" {
		t.Fatal(a.Err)
	}
	if files, _ := e.saved(); len(files) != 2 {
		t.Errorf("saved %q", files)
	}
}

func TestSaveFilesGroupAndUnreadLimits(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, twenty, "")
	e.f.Lock(func() {
		la := e.f.Status[61]["lastattempt"].(map[string]any)
		la["teamsubmission"] = la["submission"]
		delete(e.f.Assignments[testmoodle.CourseAlgo][0], "configs")
	})
	p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	for _, want := range []string{"changes for the whole group", "limits on files could not be read"} {
		if !strings.Contains(p.Preview.Warning, want) {
			t.Errorf("the warning %q does not say %q", p.Preview.Warning, want)
		}
	}
	e, _ = handInEnv(t, map[string]string{"maxfilesubmissions": "3", "filetypeslist": "document,.zip"}, "")
	if p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{}); !strings.Contains(p.Preview.Warning, "only these file types: document,.zip") {
		t.Errorf("the warning does not name the types: %q", p.Preview.Warning)
	}
	e, _ = handInEnv(t, map[string]string{"maxfilesubmissions": "3", "filetypeslist": "*"}, "")
	if p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{}); p.Preview.Warning != "" {
		t.Errorf("any type: %q", p.Preview.Warning)
	}
}

// A file changed after the preview, before or during the upload, is
// never saved.
func TestSaveFilesChangedFile(t *testing.T) {
	t.Parallel()
	e, root := handInEnv(t, twenty, "")
	p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	put(t, root, "code.zip", "PK CODE")
	if a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{}); !strings.Contains(a.Err, "preview changed") {
		t.Errorf("a file changed before the save: %q", a.Err)
	}
	p = e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	e.f.OnUpload = func() { put(t, root, "code.zip", "pk code") } // while sheet1.pdf goes
	if a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{}); !strings.Contains(a.Err, "was not changed: code.zip: the file changed") {
		t.Errorf("a file changed during the save: %q", a.Err)
	}
	if writes(e) != 0 {
		t.Error("the changed file was saved")
	}
}

// A failure on the way to the draft area leaves the submission alone and
// says so.
func TestSaveFilesUploadFails(t *testing.T) {
	t.Parallel()
	for want, broken := range map[string]func(f *testmoodle.Fake){
		"does not accept file uploads": func(f *testmoodle.Fake) { f.UploadsOff = true },
		"larger than this Moodle":      func(f *testmoodle.Fake) { f.UploadLimit = 8 },
		"kept.pdf: ": func(f *testmoodle.Fake) {
			for p, file := range f.Files {
				if strings.HasSuffix(p, "kept.pdf") {
					file.ErrorCode = "filenotfound"
					f.Files[p] = file
				}
			}
		},
		"kept.pdf: Moodle sent": func(f *testmoodle.Fake) {
			for p, file := range f.Files {
				if strings.HasSuffix(p, "kept.pdf") {
					file.Data = []byte("ke")
					f.Files[p] = file
				}
			}
		},
	} {
		e, _ := handInEnv(t, twenty, "", draft("kept.pdf", "kept"))
		e.f.Lock(func() { broken(e.f) })
		a := e.confirmed(tools.ToolSaveFiles, handInArgs)
		if !strings.Contains(a.Err, "the submission was not changed") || !strings.Contains(a.Err, want) {
			t.Errorf("want %q, got %q", want, a.Err)
		}
		if writes(e) != 0 {
			t.Errorf("%s: a save was sent", want)
		}
	}
}

// Moodle drops files over limits it did not show: the answer says so.
func TestSaveFilesDropped(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, map[string]string{"maxfilesubmissions": "2"}, "")
	p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	e.f.OnUpload = func() {
		e.f.Lock(func() {
			for _, c := range e.f.Assignments[testmoodle.CourseAlgo][0]["configs"].([]map[string]any) {
				if c["name"] == "maxfilesubmissions" {
					c["value"] = "1"
				}
			}
		})
	}
	a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{})
	if a.Err != "" || !bytes.Contains(a.Value, []byte("does not hold the files that were sent")) || !bytes.Contains(a.Value, []byte(`"savedFiles":["sheet1.pdf"]`)) {
		t.Errorf("a dropped file was not reported: %q %s", a.Err, a.Value)
	}
}

func TestSaveFilesNeedsDataFolderAndWrites(t *testing.T) {
	t.Parallel()
	if _, ok := writeEnv(t).reg.Lookup(tools.ToolSaveFiles); ok {
		t.Error("offered without a data folder")
	}
	e, _ := handInEnv(t, twenty, "")
	e.pol.Write = false
	if _, err := e.reg.Call(t.Context(), e.sess, e.pol, tools.ToolSaveFiles, json.RawMessage(handInArgs), tools.Confirm{}); err == nil {
		t.Error("callable without writes")
	}
}

// Someone changes the submission while the files upload: nothing is saved.
func TestSaveFilesChangedMeanwhile(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(e *env){
		"another file": func(e *env) { e.f.SeedSubmission(61, twenty, "text", draft("a.txt", "a"), draft("b.txt", "b")) },
		"other text":   func(e *env) { e.f.SeedSubmission(61, twenty, "new text", draft("a.txt", "a")) },
		"saved again": func(e *env) {
			e.f.Lock(func() {
				e.f.Status[61]["lastattempt"].(map[string]any)["submission"].(map[string]any)["timemodified"] = testmoodle.Now
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, _ := handInEnv(t, twenty, "text", draft("a.txt", "a"))
			p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
			var once sync.Once
			e.f.OnUpload = func() { once.Do(func() { change(e) }) }
			a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{})
			if !strings.Contains(a.Err, "changed meanwhile") || writes(e) != 0 {
				t.Errorf("saved over a change: %q %s, %d writes", a.Err, a.Value, writes(e))
			}
		})
	}
}

// Files of just the most bytes the assignment takes are fine, saved ones
// and new ones.
func TestSaveFilesAtTheLimit(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, map[string]string{"maxfilesubmissions": "20", "maxsubmissionsizebytes": "7"}, "", draft("kept.txt", "7 bytes"))
	e.preview(tools.ToolSaveFiles, `{"assignmentId":61,"files":["code.zip"]}`, tools.Confirm{})
}

// A saved file over a limit lowered since would be dropped by Moodle.
func TestSaveFilesKeptOverLimit(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, map[string]string{"maxfilesubmissions": "20", "maxsubmissionsizebytes": "20"}, "", draft("big.txt", strings.Repeat("x", 21)))
	e.fails(tools.ToolSaveFiles, handInArgs, "Moodle would drop it")
	e.preview(tools.ToolSaveFiles, `{"assignmentId":61,"files":["code.zip"],"remove":["big.txt"]}`, tools.Confirm{})
}
