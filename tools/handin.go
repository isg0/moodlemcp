// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/moodle"
)

// moodle_save_submission_files: files of the data folder become the files
// of the user's submission. Moodle replaces the whole set on every save,
// and drops files over the assignment's limits without a word, so the
// tool sends the files that stay again, checks the limits itself and
// reads the submission once more when it is saved.

type saveFilesIn struct {
	AssignmentID int64    `json:"assignmentId"`
	Files        []string `json:"files"`
	Remove       []string `json:"remove,omitempty"`
}

const (
	maxHandInFiles = 20
	// maxHandInBytes caps one file: more than Moodle sites usually take.
	maxHandInBytes = 250 << 20
	// embeddedFile marks a file inside a stored text (an image).
	embeddedFile = "@@PLUGINFILE@@"
)

// handInFile is one file of the submission as it will be saved.
type handInFile struct {
	Name string `json:"name"`
	// Folder is the folder inside the submission, for a file that has one.
	Folder string `json:"folder,omitempty"`
	Bytes  int64  `json:"bytes"`
	// Action: new, replaces (a saved file of that name) or kept.
	Action string `json:"action"`
	// From and SHA256 name a new file's source in the data folder.
	From   string `json:"from,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	url    string
}

func (f handInFile) key() string { return f.Folder + "/" + f.Name }

func (k *kit) saveFilesTool() *Tool {
	t := plannedWriteTool(k, ToolSaveFiles, "Save files to my assignment submission",
		"Puts files from the user's data folder into the user's submission of an assignment. Files already saved there stay, "+
			"unless a new one has the same name, remove names them, or the assignment takes only one file; online text stays as it is. "+
			"On sites with a separate hand-in step it stays a draft until moodle_submit_assignment. "+
			"Remember the course's rules on authorship before submitting AI-written work.",
		obj(map[string]any{
			"assignmentId": intProp("assignment id (id of moodle_assignments)", 1, 0),
			"files": map[string]any{"type": "array", "minItems": 1, "maxItems": maxHandInFiles, "uniqueItems": true,
				"items": strProp("path", 1, 1000), "description": "the files, as paths inside the data folder (algo/sheet5.pdf)"},
			"remove": map[string]any{"type": "array", "maxItems": 100, "items": strProp("name", 1, 255),
				"description": "names of saved files to take out of the submission"},
		}, "assignmentId", "files"),
		[]string{moodle.FnModuleByInstance, moodle.FnSubmissionStatus, moodle.FnAssignments, moodle.FnSaveSubmission},
		func(c *call, in saveFilesIn) (*writePlan, error) { return c.planFiles(k, in) })
	t.slow, t.zoned = true, true
	t.Functions = append(t.Functions, moodle.ZoneFunctions()...)
	return t
}

func (c *call) planFiles(k *kit, in saveFilesIn) (*writePlan, error) {
	if in.AssignmentID < 1 || len(in.Files) == 0 || len(in.Files) > maxHandInFiles {
		return nil, inputError("assignmentId must be positive, with 1 to 20 files")
	}
	cm, err := c.cmOf(moodle.ModuleByInstanceReq("assign", in.AssignmentID))
	if err != nil {
		return nil, err
	}
	as, err := c.assignState(in.AssignmentID, cm.Course)
	if err != nil {
		return nil, err
	}
	st, err := c.ws.StoredSubmission(c.ctx, in.AssignmentID)
	if err != nil {
		return nil, err
	}
	if submissionClosed(st) {
		return nil, errSubmissionClosed
	}
	own := st.Own()
	text, format, hasText := own.OnlineText()
	parts := own != nil && len(own.Plugins) > 0
	if parts && !slices.ContainsFunc(own.Plugins, func(p moodle.SubmissionPlugin) bool { return p.Type == "file" }) ||
		as.settings != nil && len(as.settings.Configs) > 0 && as.settings.Config("file", "maxfilesubmissions") == "" {
		return nil, inputError("this assignment takes no files; save text with moodle_save_submission")
	}
	if strings.Contains(text, embeddedFile) {
		return nil, inputError("the submission's online text has images or files inside, which saving from here would lose; add the files on the website")
	}
	files, err := c.newFiles(k, in.Files)
	if err != nil {
		return nil, err
	}
	limits := limitsOf(as.settings)
	files, removed, err := mergeFiles(own.Files(), files, in.Remove, limits)
	if err != nil {
		return nil, err
	}
	details := map[string]any{"assignmentId": in.AssignmentID, "assignment": cm.Name, "courseId": cm.Course,
		"filesAfterSaving": files, "currentStatus": statusOf(st, c.location())}
	if len(removed) > 0 {
		details["filesRemoved"] = removed
	}
	if text != "" {
		details["onlineText"] = "stays as it is"
	}
	return &writePlan{
		preview: &Preview{
			Summary: "Save " + plural(len(in.Files), "file") + " to your submission to \"" + cm.Name + "\" in course " + c.courseLabel(cm.Course) + ".",
			Details: details, Warning: filesWarning(as, st, files, removed, limits),
		},
		function: moodle.FnSaveSubmission,
		prepare: func() (moodle.Req, error) {
			draft, err := c.uploadFiles(k, files)
			if err != nil {
				return moodle.Req{}, err
			}
			if err := c.unchangedSince(in.AssignmentID, own); err != nil {
				return moodle.Req{}, err
			}
			return moodle.SaveFilesReq(in.AssignmentID, draft, hasText || !parts, text, format), nil
		},
		after: func(answer map[string]any) { c.checkSaved(in.AssignmentID, files, answer) },
	}, nil
}

// unchangedSince reads the submission again after the upload, which may
// take minutes: the save replaces the whole submission, and would undo
// what the user or their group changed meanwhile.
func (c *call) unchangedSince(assignID int64, was *moodle.Submission) error {
	st, err := c.ws.StoredSubmission(c.ctx, assignID)
	if err != nil {
		return inputError(errNothingSaved + "the submission could not be read again: " + PublicError(err))
	}
	now := st.Own()
	oldText, oldFormat, _ := was.OnlineText()
	text, format, _ := now.OnlineText()
	if text != oldText || format != oldFormat || !slices.Equal(now.Files(), was.Files()) ||
		was != nil && was.TimeModified != 0 && (now == nil || now.TimeModified != was.TimeModified) {
		return inputError(errNothingSaved + "it was changed meanwhile, by the user or their group; start again to see what it holds now")
	}
	return nil
}

// filesWarning names what the user should know before the files are saved.
func filesWarning(as assignView, st *moodle.SubmissionStatus, files []handInFile, removed []string, limits fileLimits) string {
	var w []string
	if as.drafts != nil && !*as.drafts {
		w = append(w, "This assignment has no separate hand-in step: saving hands the files in for grading.")
	}
	var replaced []string
	for _, f := range files {
		if f.Action == "replaces" {
			replaced = append(replaced, f.Name)
		}
	}
	if len(replaced) > 0 {
		w = append(w, "Replaces the saved "+strings.Join(replaced, ", ")+".")
	}
	if len(removed) > 0 {
		w = append(w, "Takes out of the submission: "+strings.Join(removed, ", ")+".")
	}
	if st.LastAttempt != nil && st.LastAttempt.TeamSubmission != nil {
		w = append(w, "This is a group submission: it changes for the whole group.")
	}
	if limits.unchecked != "" {
		w = append(w, limits.unchecked)
	}
	return strings.Join(w, " ")
}

// fileLimits are an assignment's limits on files (0: none known).
type fileLimits struct {
	count int
	bytes int64
	// types are the endings taken (".pdf"), nil for any.
	types []string
	// unchecked says what could not be checked, "" when all was.
	unchecked string
}

func limitsOf(a *moodle.Assignment) fileLimits {
	if a == nil || len(a.Configs) == 0 {
		return fileLimits{unchecked: "The assignment's limits on files could not be read; Moodle drops files over them."}
	}
	var l fileLimits
	l.count, _ = strconv.Atoi(a.Config("file", "maxfilesubmissions"))
	l.bytes, _ = strconv.ParseInt(a.Config("file", "maxsubmissionsizebytes"), 10, 64)
	list := a.Config("file", "filetypeslist")
	for _, t := range strings.FieldsFunc(strings.ToLower(list), func(r rune) bool { return strings.ContainsRune(",; \t\r\n", r) }) {
		switch {
		case t == "*":
			l.types = nil
			return l
		case strings.HasPrefix(t, "."):
			l.types = append(l.types, t)
		default:
			// A group (document) or a MIME type: Moodle's own table.
			l.types, l.unchecked = nil, "The assignment takes only these file types: "+moodle.Clip(list, 200)+"."
			return l
		}
	}
	return l
}

// newFiles reads names, sizes and hashes of the files to add.
func (c *call) newFiles(k *kit, rels []string) ([]handInFile, error) {
	dir, err := datadir.Open(k.reg.opts.DataDir)
	if err != nil {
		return nil, errNoDataDir
	}
	defer func() { _ = dir.Close() }()
	var out []handInFile
	for _, rel := range rels {
		if slices.ContainsFunc(strings.Split(rel, "/"), func(p string) bool { return strings.HasPrefix(p, ".") }) {
			return nil, inputError("give each file as a path inside the data folder (algo/sheet5.pdf), without hidden files or folders")
		}
		name := path.Base(rel)
		if moodle.UploadName(name) != name {
			return nil, inputError("Moodle does not take the file name " + strconv.Quote(name) + "; rename the file first")
		}
		sum, n, err := dir.Hash(rel)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, inputError(strconv.Quote(rel) + " is not in the data folder")
		case errors.Is(err, datadir.ErrPath), errors.Is(err, datadir.ErrSymlink):
			return nil, inputError(strconv.Quote(rel) + ": " + err.Error())
		case err != nil:
			return nil, inputError(strconv.Quote(rel) + " could not be read")
		case n == 0:
			return nil, inputError(strconv.Quote(rel) + " is empty")
		case n > maxHandInBytes:
			return nil, inputError(strconv.Quote(rel) + " is larger than " + sizeText(maxHandInBytes) + ", the most this tool sends")
		}
		f := handInFile{Name: name, Bytes: n, Action: "new", From: rel, SHA256: sum}
		if slices.ContainsFunc(out, func(o handInFile) bool { return o.Name == name }) {
			return nil, inputError("two of the files are named " + strconv.Quote(name) + "; a submission holds one of each name")
		}
		out = append(out, f)
	}
	return out, nil
}

// mergeFiles is the set of files after saving: the saved ones that stay,
// then the new ones. removed names the saved files that go without a new
// one of their name: those of remove, and the one file of an assignment
// that takes only one.
func mergeFiles(saved []moodle.SubmissionFile, add []handInFile, remove []string, l fileLimits) (files []handInFile, removed []string, err error) {
	for _, r := range remove {
		if !slices.ContainsFunc(saved, func(s moodle.SubmissionFile) bool { return s.Name == r }) {
			return nil, nil, inputError(strconv.Quote(r) + " is not among the submission's saved files")
		}
	}
	for _, s := range saved {
		f := handInFile{Name: s.Name, Folder: strings.Trim(s.Path, "/"), Bytes: s.Size, Action: "kept", url: s.URL}
		i := slices.IndexFunc(add, func(a handInFile) bool { return a.key() == f.key() })
		switch {
		case i >= 0:
			add[i].Action = "replaces"
		case slices.Contains(remove, s.Name), l.count == 1 && len(add) == 1:
			removed = append(removed, s.Name)
		default:
			files = append(files, f)
		}
	}
	files = append(files, add...)
	if l.count > 0 && len(files) > l.count {
		return nil, nil, inputError(fmt.Sprintf("the assignment takes %s and there would be %d; name saved files to take out in remove (saved now: %s)",
			plural(l.count, "file"), len(files), savedNames(saved)))
	}
	for _, f := range files {
		if f.Action == "kept" {
			// The limit may be lower than when it was saved.
			if l.bytes > 0 && f.Bytes > l.bytes {
				return nil, nil, inputError("the saved file " + f.Name + " has " + sizeText(f.Bytes) + ", but the assignment now takes files up to " +
					sizeText(l.bytes) + ", so Moodle would drop it on saving; name it in remove to take it out")
			}
			continue
		}
		if l.bytes > 0 && f.Bytes > l.bytes {
			return nil, nil, inputError(f.Name + " has " + sizeText(f.Bytes) + "; the assignment takes files up to " + sizeText(l.bytes))
		}
		if len(l.types) > 0 && !slices.ContainsFunc(l.types, func(t string) bool { return strings.HasSuffix(strings.ToLower(f.Name), t) }) {
			return nil, nil, inputError(f.Name + " is not of a type the assignment takes (" + strings.Join(l.types, ", ") + ")")
		}
	}
	return files, removed, nil
}

func savedNames(saved []moodle.SubmissionFile) string {
	names := make([]string, 0, len(saved))
	for _, s := range saved {
		names = append(names, s.Name)
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// errNothingSaved leads the text of a failure before the save: the files
// went at most into the user's private draft area.
const errNothingSaved = "the files could not be sent, and the submission was not changed: "

// uploadFiles puts the files into a new draft area and returns its id.
func (c *call) uploadFiles(k *kit, files []handInFile) (int64, error) {
	dir, err := datadir.Open(k.reg.opts.DataDir)
	if err != nil {
		return 0, errNoDataDir
	}
	defer func() { _ = dir.Close() }()
	var draft int64
	for _, f := range files {
		if f.From != "" {
			draft, err = c.uploadNew(dir, draft, f)
		} else {
			draft, err = c.uploadSaved(draft, f)
		}
		if err != nil {
			return 0, inputError(errNothingSaved + f.Name + ": " + PublicError(err))
		}
	}
	return draft, nil
}

// uploadNew sends a file of the data folder; one that changed since the
// preview's hash is refused.
func (c *call) uploadNew(dir *datadir.Dir, draft int64, f handInFile) (int64, error) {
	r, n, err := dir.OpenFile(f.From)
	if err != nil || n != f.Bytes {
		return 0, errFileChanged
	}
	defer func() { _ = r.Close() }()
	h := hashedReader{r: io.LimitReader(r, n), h: sha256.New()}
	id, err := c.ws.Upload(c.ctx, draft, "/", f.Name, n, h)
	if err != nil {
		return 0, err
	}
	if hex.EncodeToString(h.h.Sum(nil)) != f.SHA256 {
		return 0, errFileChanged
	}
	return id, nil
}

var errFileChanged = inputError("the file changed since the preview")

type hashedReader struct {
	r io.Reader
	h hash.Hash
}

func (h hashedReader) Read(p []byte) (int, error) {
	n, err := h.r.Read(p)
	_, _ = h.h.Write(p[:n])
	return n, err
}

// uploadSaved sends a file of the submission again, straight from its
// download.
func (c *call) uploadSaved(draft int64, f handInFile) (int64, error) {
	p, err := moodle.FilePath(c.ws.Base, f.url)
	if err != nil {
		return 0, err
	}
	folder := "/"
	if f.Folder != "" {
		folder = "/" + f.Folder + "/"
	}
	pr, pw := io.Pipe()
	fetched := make(chan error, 1)
	go func() {
		meta, err := c.ws.StreamFile(c.ctx, p, f.Bytes, pw)
		if err == nil && meta.Bytes != f.Bytes {
			err = &moodle.Error{Msg: "Moodle sent the saved file incomplete", Code: "upload"}
		}
		_ = pw.CloseWithError(err)
		fetched <- err
	}()
	id, err := c.ws.Upload(c.ctx, draft, folder, f.Name, f.Bytes, pr)
	_ = pr.Close() // ends the download when the upload failed first
	if ferr := <-fetched; ferr != nil && !errors.Is(ferr, io.ErrClosedPipe) {
		return 0, ferr // the reason the upload broke off
	}
	return id, err
}

// checkSaved reads the submission after a save, also a refused one, and
// says what it holds when that may not be what was sent.
func (c *call) checkSaved(assignID int64, want []handInFile, answer map[string]any) {
	accepted, _ := answer["accepted"].(bool)
	st, err := c.ws.StoredSubmission(c.ctx, assignID)
	if err != nil {
		answer["note"] = "The submission could not be read again after saving; check it in Moodle."
		return
	}
	var have, expect []string
	for _, s := range st.Own().Files() {
		have = append(have, fmt.Sprint(strings.Trim(s.Path, "/"), "/", s.Name, s.Size))
	}
	names := []string{}
	for _, f := range want {
		expect = append(expect, fmt.Sprint(f.key(), f.Bytes))
	}
	for _, s := range st.Own().Files() {
		names = append(names, s.Name)
	}
	slices.Sort(have)
	slices.Sort(expect)
	answer["savedFiles"] = names
	switch {
	case !accepted:
		// Moodle saves the parts of a submission one by one: the files may
		// be in although it refused another part.
		answer["note"] = "Moodle reported a problem, but may have saved the files; savedFiles is what the submission holds now."
	case !slices.Equal(have, expect):
		answer["note"] = "The submission does not hold the files that were sent (savedFiles is what Moodle has); check it in Moodle."
	}
}
