// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import (
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Uploads and file submissions, as Moodle 4.5 does them
// (webservice/upload.php, mod/assign/submission/file/locallib.php).

// UploadScript receives uploaded files.
const UploadScript = "/webservice/upload.php"

// DraftFile is one file of a draft area or a submission.
type DraftFile struct {
	Path, Name string
	Data       []byte
}

// uploads is the fake's part for uploaded files.
type uploads struct {
	// Drafts are the draft areas by item id, Uploads counts the files sent.
	Drafts  map[int64][]DraftFile
	Uploads int
	// UploadsOff: the service takes no files (uploadfiles is off).
	UploadsOff bool
	// UploadLimit is the site's largest file (0: none).
	UploadLimit int
	// OnUpload runs before an upload is stored (without the lock).
	OnUpload func()
	rawText  bool
}

func (f *Fake) serveUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.RawQuery != "" {
		http.Error(w, "post only, nothing in the URL", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil { //nolint:gosec // test: the body is capped above
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if f.OnUpload != nil {
		f.OnUpload()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests++
	switch {
	case r.FormValue("token") != Token:
		fileError(w, http.StatusOK, "invalidtoken")
		return
	case f.UploadsOff:
		fileError(w, http.StatusOK, "accessexception")
		return
	}
	item, _ := strconv.ParseInt(r.FormValue("itemid"), 10, 64)
	if item <= 0 {
		item = 9000 + int64(len(f.Drafts))
	}
	if f.Drafts == nil {
		f.Drafts = map[int64][]DraftFile{}
	}
	out := []map[string]any{}
	for _, hs := range r.MultipartForm.File {
		for _, h := range hs {
			file, err := h.Open()
			if err != nil {
				continue
			}
			data, _ := io.ReadAll(file)
			_ = file.Close()
			f.Uploads++
			d := DraftFile{Path: r.FormValue("filepath"), Name: h.Filename, Data: data}
			row := map[string]any{"filename": d.Name}
			switch {
			case f.UploadLimit > 0 && len(data) > f.UploadLimit:
				row["errortype"], row["error"] = "fileoversized", "too big"
			case hasDraft(f.Drafts[item], d):
				row["errortype"], row["error"] = "filenameexist", "exists"
			default:
				f.Drafts[item] = append(f.Drafts[item], d)
				row = map[string]any{"component": "user", "filearea": "draft", "itemid": item, "filepath": d.Path,
					"filename": d.Name, "filesize": len(data)}
			}
			out = append(out, row)
		}
	}
	writeJSON(w, out)
}

func hasDraft(fs []DraftFile, d DraftFile) bool {
	for _, x := range fs {
		if x.Path == d.Path && x.Name == d.Name {
			return true
		}
	}
	return false
}

// SeedSubmission gives an assignment a file and a text part: configs are
// the settings of the file part, files and text what is saved.
func (f *Fake) SeedSubmission(assignID int64, configs map[string]string, text string, files ...DraftFile) {
	f.Lock(func() {
		if a := f.assignment(assignID); a != nil {
			rows := []map[string]any{{"plugin": "onlinetext", "subtype": "assignsubmission", "name": "enabled", "value": "1"}}
			for k, v := range configs {
				rows = append(rows, map[string]any{"plugin": "file", "subtype": "assignsubmission", "name": k, "value": v})
			}
			a["configs"] = rows
		}
		f.setParts(assignID, text, 1, files)
	})
}

func (f *Fake) assignment(id int64) map[string]any {
	for _, as := range f.Assignments {
		for _, a := range as {
			if toInt(a["id"]) == id {
				return a
			}
		}
	}
	return nil
}

// setParts sets the saved parts of a submission; the caller holds the lock.
func (f *Fake) setParts(assignID int64, text string, format int64, files []DraftFile) {
	if f.Files == nil {
		f.Files = map[string]File{}
	}
	rows := []map[string]any{}
	for _, d := range files {
		p := "/900/assignsubmission_file/submission_files/" + strconv.FormatInt(assignID, 10) + d.Path + d.Name
		f.Files[p] = File{Data: d.Data, MIME: "application/octet-stream"}
		rows = append(rows, map[string]any{"filename": d.Name, "filepath": d.Path, "filesize": len(d.Data),
			"fileurl": f.Server.URL + FileScript + (&url.URL{Path: p}).EscapedPath()})
	}
	if sub := f.submission(assignID); sub != nil {
		sub["plugins"] = []map[string]any{
			{"type": "onlinetext", "name": "Online text", "editorfields": []map[string]any{
				{"name": "onlinetext", "description": "Online text", "text": text, "format": format}}},
			{"type": "file", "name": "Files", "fileareas": []map[string]any{{"area": "submission_files", "files": rows}}},
		}
	}
}

func (f *Fake) submission(assignID int64) map[string]any {
	la, _ := f.Status[assignID]["lastattempt"].(map[string]any)
	if team, ok := la["teamsubmission"].(map[string]any); ok {
		return team
	}
	sub, _ := la["submission"].(map[string]any)
	return sub
}

// saveSubmission replaces the files with those of the draft area and the
// text with the one sent; a missing text empties it, and files over the
// assignment's number or size are dropped without a word, as Moodle does.
func (f *Fake) saveSubmission(form url.Values) any {
	id, _ := strconv.ParseInt(form.Get("assignmentid"), 10, 64)
	draft, err := strconv.ParseInt(form.Get("plugindata[files_filemanager]"), 10, 64)
	if err != nil {
		return []any{}
	}
	count, size := f.fileConfig(id, "maxfilesubmissions"), f.fileConfig(id, "maxsubmissionsizebytes")
	var files []DraftFile
	for _, d := range f.Drafts[draft] {
		if size > 0 && len(d.Data) > size || count > 0 && len(files) >= count {
			continue
		}
		files = append(files, d)
	}
	format, _ := strconv.ParseInt(form.Get("plugindata[onlinetext_editor][format]"), 10, 64)
	f.setParts(id, form.Get("plugindata[onlinetext_editor][text]"), format, files)
	return []any{}
}

func (f *Fake) fileConfig(assignID int64, name string) int {
	rows, _ := f.assignment(assignID)["configs"].([]map[string]any)
	for _, c := range rows {
		if c["name"] == name {
			v, _ := c["value"].(string)
			n, _ := strconv.Atoi(v)
			return n
		}
	}
	return 0
}

// statusText gives the online text the form an app gets by default: file
// links written out. Only a call that asks for the raw text gets the
// stored one.
func (f *Fake) statusText(st map[string]any) map[string]any {
	la, _ := st["lastattempt"].(map[string]any)
	if f.rawText || la == nil {
		return st
	}
	for _, k := range []string{"submission", "teamsubmission"} {
		sub, _ := la[k].(map[string]any)
		parts, ok := sub["plugins"].([]map[string]any)
		if !ok {
			continue
		}
		out := make([]map[string]any, 0, len(parts))
		for _, p := range parts {
			if fields, ok := p["editorfields"].([]map[string]any); ok {
				field := maps.Clone(fields[0])
				text, _ := field["text"].(string)
				field["text"] = strings.ReplaceAll(text, "@@PLUGINFILE@@", f.Server.URL+FileScript)
				p = maps.Clone(p)
				p["editorfields"] = []map[string]any{field}
			}
			out = append(out, p)
		}
		sub["plugins"] = out // a copy already (withStatusIDs)
	}
	return st
}
