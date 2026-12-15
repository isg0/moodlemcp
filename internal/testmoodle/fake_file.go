// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Files of the site. Moodle 4.5 and 5.3 serve the files of
// web service clients from webservice/pluginfile.php/<path> with the
// token as a parameter (POST before GET); errors are JSON (error,
// errorcode), a missing file with HTTP 404.

// FileScript is Moodle's file script for web service clients.
const FileScript = "/webservice/pluginfile.php"

// File is a file the fake serves.
type File struct {
	MIME string
	Data []byte
	// Name, when set, is sent as the Content-Disposition file name (else
	// the last part of the path, as Moodle does).
	Name string
	// Chunked leaves out Content-Length (Moodle sends it).
	Chunked bool
	// Cut sends only the first Cut bytes of a declared length (a
	// connection that breaks).
	Cut int
	// ErrorCode, when set, answers Moodle's JSON error with this code
	// (HTTP 200, as an exception of the file script is).
	ErrorCode string
}

// FileContext is the context id of the files AddFile makes.
const FileContext = 77

// Notes is a short Markdown file SeedNotes adds to an activity of
// CourseAlgo, at NotesPath (NotesURL relative to the site).
const (
	NotesPath = "/" + "77" + "/mod_resource/content/1/notes.md"
	NotesURL  = FileScript + NotesPath
	NotesCMID = 951
)

// SeedNotes adds the notes file.
func (f *Fake) SeedNotes() {
	f.AddFile(CourseAlgo, NotesCMID, "notes.md", "text/markdown",
		[]byte("# Exam rules\nThe exam is written; 90 minutes.\n\n## Admission\nHalf of the sheet points.\n"))
}

// AddFile adds a file to an activity (a new resource module in the first
// section of the course, with the context id FileContext) and returns the
// address core_course_get_contents gives it.
func (f *Fake) AddFile(courseID, cmid int64, name, mime string, data []byte) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Files == nil {
		f.Files = map[string]File{}
	}
	p := "/" + itoa64(FileContext) + "/mod_resource/content/1/" + name
	f.Files[p] = File{MIME: mime, Data: data}
	fileURL := f.Server.URL + FileScript + (&url.URL{Path: p}).EscapedPath() + "?forcedownload=1"
	mod := map[string]any{"id": cmid, "name": name, "instance": cmid, "modname": "resource", "contextid": FileContext,
		"contents": []map[string]any{{"type": "file", "filename": name, "filepath": "/", "filesize": len(data), "fileurl": fileURL,
			"mimetype": mime, "timemodified": LastWeek}}}
	secs := f.Contents[courseID]
	if len(secs) == 0 {
		secs = []map[string]any{{"id": 900, "name": "General", "section": 0, "modules": []map[string]any{}}}
	}
	mods, _ := secs[0]["modules"].([]map[string]any)
	secs[0]["modules"] = append(mods, mod)
	f.Contents[courseID] = secs
	return fileURL
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// serveFile answers webservice/pluginfile.php as Moodle does: the token
// from the POST body (a token in the address is refused, so a client that
// puts it there fails its tests), the file by its path.
func (f *Fake) serveFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Query().Has("token") {
		http.Error(w, "post only, no token in the URL", http.StatusBadRequest)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	form, err := url.ParseQuery(string(body))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests++
	f.FileReads++
	if err != nil || form.Get("token") != Token {
		fileError(w, http.StatusOK, "invalidtoken")
		return
	}
	file, ok := f.Files[strings.TrimPrefix(r.URL.Path, FileScript)]
	switch {
	case !ok:
		fileError(w, http.StatusNotFound, "filenotfound")
		return
	case file.ErrorCode != "":
		fileError(w, http.StatusOK, file.ErrorCode)
		return
	}
	w.Header().Set("Content-Type", file.MIME)
	if !file.Chunked {
		w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
	}
	// Moodle's send_file names every file (Content-Disposition).
	name := file.Name
	if name == "" {
		name = path.Base(r.URL.Path)
	}
	w.Header().Set("Content-Disposition", `inline; filename="`+name+`"`)
	if file.Cut > 0 && file.Cut < len(file.Data) {
		_, _ = w.Write(file.Data[:file.Cut])
		return
	}
	_, _ = w.Write(file.Data)
}

// fileError is the JSON error of Moodle's file script (core_renderer_ajax
// fatal_error).
func fileError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": "Moodle error text", "errorcode": code, "stacktrace": nil,
		"debuginfo": nil, "reproductionlink": nil})
}
