// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/isg0/moodlemcp/netguard"
)

// UploadScript receives files of web service clients.
const UploadScript = "/webservice/upload.php"

// ErrUploadsOff is the error of a site whose web service takes no files.
var ErrUploadsOff = &Error{Msg: "this Moodle site does not accept file uploads from apps; hand the files in on the website", Code: "uploadsoff"}

// UploadName is the name Moodle keeps of an uploaded file (clean_param
// with PARAM_FILE): without control characters and & < > " ` | ' : \ /.
// It is "" for a name nothing is left of.
func UploadName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("&<>\"`|':\\/", r) {
			return -1
		}
		return r
	}, name)
	if name == "." || name == ".." {
		return ""
	}
	return name
}

// Upload puts one file into the user's draft area itemID (0 makes a new
// one) and returns the area's id. A draft area is private and changes
// nothing in a course until a write function names it, so only a session
// that may save submissions uploads. body must hold exactly size bytes;
// folder is the path in the area ("/" its top). The token goes in the
// body; redirects are not followed, nothing is retried.
func (s *WS) Upload(ctx context.Context, itemID int64, folder, name string, size int64, body io.Reader) (int64, error) {
	if s.only != nil && !s.only[FnSaveSubmission] {
		return 0, ErrNotForTool
	}
	var envelope bytes.Buffer // its writes never fail
	form := multipart.NewWriter(&envelope)
	for _, kv := range [][2]string{{"token", s.token}, {"itemid", itoa(itemID)}, {"filearea", "draft"}, {"filepath", folder}} {
		_ = form.WriteField(kv[0], kv[1])
	}
	_, _ = form.CreateFormFile("file_1", name)
	split := envelope.Len()
	_ = form.Close()
	head, tail := envelope.Bytes()[:split], envelope.Bytes()[split:]

	target := strings.TrimRight(s.Base.String(), "/") + UploadScript
	ctx = netguard.WithoutRedirects(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target,
		io.MultiReader(bytes.NewReader(head), body, bytes.NewReader(tail)))
	if err != nil {
		return 0, err
	}
	req.ContentLength = int64(envelope.Len()) + size
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	s.mu.Lock()
	s.Requests++
	s.mu.Unlock()
	answer, err := answerOf(ctx, s.c.filesDoer(), req)
	if err != nil {
		return 0, err
	}
	return uploaded(answer, name, size)
}

// uploaded reads the answer to one uploaded file: Moodle lists it with
// its draft area, or with an errortype when it did not take it.
func uploaded(answer []byte, name string, size int64) (int64, error) {
	t := bytes.TrimSpace(answer)
	if we, ok := exception(t); ok {
		if we.ErrorCode == "accessexception" {
			return 0, ErrUploadsOff
		}
		return 0, wsFailure("upload.php", we)
	}
	if len(t) > 0 && t[0] == '<' {
		return 0, ErrNotMoodle
	}
	var files []struct {
		ItemID    int64  `json:"itemid"`
		FileName  string `json:"filename"`
		FileSize  *int64 `json:"filesize"`
		ErrorType string `json:"errortype"`
	}
	if err := json.Unmarshal(t, &files); err != nil {
		return 0, unreadable("upload.php", err)
	}
	if len(files) != 1 {
		return 0, &Error{Msg: "Moodle did not confirm the uploaded file", Code: "upload"}
	}
	switch f := files[0]; {
	case f.ErrorType == "fileoversized":
		return 0, &Error{Msg: "a file is larger than this Moodle site accepts", Code: f.ErrorType}
	case f.ErrorType != "":
		return 0, &Error{Msg: "Moodle did not take the file (" + safeCode(f.ErrorType) + ")", Code: safeCode(f.ErrorType)}
	case f.ItemID <= 0 || f.FileName != name || f.FileSize != nil && *f.FileSize != size:
		return 0, &Error{Msg: "Moodle stored the uploaded file differently than it was sent", Code: "upload"}
	default:
		return f.ItemID, nil
	}
}

// SubmissionPlugin is one part of a submission: its files (type file) or
// its text (onlinetext).
type SubmissionPlugin struct {
	Type      string `json:"type"`
	FileAreas []struct {
		Files []SubmissionFile `json:"files"`
	} `json:"fileareas"`
	EditorFields []struct {
		Name   string `json:"name"`
		Text   string `json:"text"`
		Format int64  `json:"format"`
	} `json:"editorfields"`
}

// SubmissionFile is one file of a submission.
type SubmissionFile struct {
	Name string `json:"filename"`
	Path string `json:"filepath"`
	Size int64  `json:"filesize"`
	URL  string `json:"fileurl"`
}

// Files lists the files saved with a submission.
func (s *Submission) Files() []SubmissionFile {
	if s == nil {
		return nil
	}
	var out []SubmissionFile
	for _, p := range s.Plugins {
		if p.Type != "file" {
			continue
		}
		for _, a := range p.FileAreas {
			out = append(out, a.Files...)
		}
	}
	return out
}

// OnlineText is the submission's text as stored and its format; enabled
// tells whether the submission has a text part.
func (s *Submission) OnlineText() (text string, format int64, enabled bool) {
	if s == nil {
		return "", 1, false
	}
	for _, p := range s.Plugins {
		if p.Type != "onlinetext" {
			continue
		}
		for _, f := range p.EditorFields {
			if f.Name == "onlinetext" {
				return f.Text, f.Format, true
			}
		}
		return "", 1, true
	}
	return "", 1, false
}

// StoredSubmission reads the user's submission with its text exactly as
// Moodle stores it (no filters, no rewritten file links, no language
// picked): what may be sent back without changing it.
func (s *WS) StoredSubmission(ctx context.Context, assignID int64) (*SubmissionStatus, error) {
	if err := s.gate(FnSubmissionStatus); err != nil {
		return nil, err
	}
	if err := s.Need(FnSubmissionStatus); err != nil {
		return nil, err
	}
	var out SubmissionStatus
	err := s.call(ctx, FnSubmissionStatus, url.Values{"assignid": {itoa(assignID)},
		"moodlewssettingraw": {"1"}, "moodlewssettingfileurl": {"0"}}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SaveFilesReq saves the files of a draft area as the user's submission:
// they replace all its files. Moodle's text part takes a missing text for
// an empty one, so where the part is on (withText) the text goes along.
func SaveFilesReq(assignID, draftID int64, withText bool, text string, format int64) Req {
	p := url.Values{"assignmentid": {itoa(assignID)}, "plugindata[files_filemanager]": {itoa(draftID)}}
	if withText {
		p.Set("plugindata[onlinetext_editor][text]", text)
		p.Set("plugindata[onlinetext_editor][format]", itoa(format))
		p.Set("plugindata[onlinetext_editor][itemid]", "0")
	}
	return Req{Function: FnSaveSubmission, Params: p}
}
