// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// doerFunc answers a request without a network.
type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func answering(body string) doerFunc {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func sessionAt(d Doer, base *url.URL, functions ...string) *WS {
	var info SiteInfo
	for _, f := range functions {
		info.Functions = append(info.Functions, SiteFunction{Name: f})
	}
	return New(d).NewWS(base, "tok", info)
}

// TestUploadRequest: the file goes whole to the site's upload script, its
// length is announced, and the token is in the body, not in the address.
func TestUploadRequest(t *testing.T) {
	t.Parallel()
	base := &url.URL{Scheme: "https", Host: "m.example.org", Path: "/moodle/"}
	ws := sessionAt(doerFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.String(); r.Method != http.MethodPost || got != "https://m.example.org/moodle/webservice/upload.php" {
			t.Errorf("%s %s", r.Method, got)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || int64(len(raw)) != r.ContentLength {
			t.Errorf("%d bytes sent, %d announced, %v", len(raw), r.ContentLength, err)
		}
		r.Body = io.NopCloser(strings.NewReader(string(raw)))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		if want := map[string][]string{"token": {"tok"}, "itemid": {"9"}, "filearea": {"draft"}, "filepath": {"/a/"}}; !reflect.DeepEqual(r.MultipartForm.Value, want) {
			t.Errorf("fields = %v, want %v", r.MultipartForm.Value, want)
		}
		f, h, err := r.FormFile("file_1")
		if err != nil {
			t.Fatal(err)
		}
		if b, err := io.ReadAll(f); string(b) != "answers" || h.Filename != "a.pdf" || err != nil {
			t.Errorf("file %q: %q, %v", h.Filename, b, err)
		}
		return answering(`[{"itemid":9,"filename":"a.pdf","filesize":7}]`)(r)
	}), base)
	if id, err := ws.Upload(t.Context(), 9, "/a/", "a.pdf", 7, strings.NewReader("answers")); id != 9 || err != nil {
		t.Errorf("Upload = %d, %v", id, err)
	}
	if ws.Requests != 1 {
		t.Errorf("counted %d requests, want 1", ws.Requests)
	}
}

func TestUploadFailures(t *testing.T) {
	t.Parallel()
	site := &url.URL{Scheme: "https", Host: "m.example.org"}
	down := errors.New("down")
	broken := doerFunc(func(*http.Request) (*http.Response, error) { return nil, down })
	for name, c := range map[string]struct {
		d    Doer
		base *url.URL
		want error // nil: any
	}{
		"no such host":    {broken, &url.URL{Scheme: "https", Host: "a b"}, nil},
		"no connection":   {broken, site, down},
		"a login page":    {answering(`<html>`), site, ErrNotMoodle},
		"an empty answer": {answering(``), site, nil},
	} {
		id, err := sessionAt(c.d, c.base).Upload(t.Context(), 0, "/", "a.pdf", 1, strings.NewReader("a"))
		if id != 0 || err == nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: %d, %v, want %v", name, id, err, c.want)
		}
	}
}

// TestSubmissionParts: files and text come from their own part of the
// submission, not from comments or another plugin's field.
func TestSubmissionParts(t *testing.T) {
	t.Parallel()
	read := func(raw string) *Submission {
		s := &Submission{}
		if err := json.Unmarshal([]byte(raw), s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for name, c := range map[string]struct {
		s       *Submission
		files   []string
		text    string
		format  int64
		enabled bool
	}{
		"none": {nil, nil, "", 1, false},
		"both": {read(`{"plugins":[
			{"type":"comments","fileareas":[{"files":[{"filename":"no.pdf"}]}],"editorfields":[{"name":"onlinetext","text":"no","format":2}]},
			{"type":"file","fileareas":[{"files":[{"filename":"a.pdf"},{"filename":"b.pdf"}]}]},
			{"type":"onlinetext","editorfields":[{"name":"other","text":"no","format":2},{"name":"onlinetext","text":"mine","format":4}]}]}`),
			[]string{"a.pdf", "b.pdf"}, "mine", 4, true},
		"files only":    {read(`{"plugins":[{"type":"file","fileareas":[{"files":[{"filename":"a.pdf"}]}]}]}`), []string{"a.pdf"}, "", 1, false},
		"text part off": {read(`{"plugins":[{"type":"onlinetext"}]}`), nil, "", 1, true},
	} {
		var files []string
		for _, f := range c.s.Files() {
			files = append(files, f.Name)
		}
		if !reflect.DeepEqual(files, c.files) {
			t.Errorf("%s: files = %v, want %v", name, files, c.files)
		}
		if text, format, enabled := c.s.OnlineText(); text != c.text || format != c.format || enabled != c.enabled {
			t.Errorf("%s: text = %q, %d, %v", name, text, format, enabled)
		}
	}
}

func TestStoredSubmission(t *testing.T) {
	t.Parallel()
	site := &url.URL{Scheme: "https", Host: "m.example.org"}
	good := answering(`{"lastattempt":{"submission":{"id":3,"assignment":5,"status":"draft"}}}`)
	st, err := sessionAt(good, site, FnSubmissionStatus).StoredSubmission(t.Context(), 5)
	if err != nil || st == nil || st.LastAttempt == nil || st.LastAttempt.Submission == nil || st.LastAttempt.Submission.Status != "draft" {
		t.Errorf("StoredSubmission = %+v, %v", st, err)
	}
	var me *Error
	if st, err := sessionAt(good, site).StoredSubmission(t.Context(), 5); st != nil || !errors.As(err, &me) || me.Code != "functionmissing" {
		t.Errorf("a site without the function: %+v, %v", st, err)
	}
	if st, err := sessionAt(good, site, FnSubmissionStatus).Only(FnQuizzes).StoredSubmission(t.Context(), 5); st != nil || !errors.Is(err, ErrNotForTool) {
		t.Errorf("a tool without the function: %+v, %v", st, err)
	}
	refused := answering(`{"exception":"x","errorcode":"invalidtoken","message":"x"}`)
	if st, err := sessionAt(refused, site, FnSubmissionStatus).StoredSubmission(t.Context(), 5); st != nil || !errors.Is(err, ErrAuth) {
		t.Errorf("a refused token: %+v, %v", st, err)
	}
}

func TestAssignmentConfig(t *testing.T) {
	t.Parallel()
	var a Assignment
	if err := json.Unmarshal([]byte(`{"configs":[
		{"subtype":"assignfeedback","plugin":"file","name":"max","value":"1"},
		{"subtype":"assignsubmission","plugin":"onlinetext","name":"max","value":"2"},
		{"subtype":"assignsubmission","plugin":"file","name":"enabled","value":"3"},
		{"subtype":"assignsubmission","plugin":"file","name":"max","value":"4"}]}`), &a); err != nil {
		t.Fatal(err)
	}
	if got := a.Config("file", "max"); got != "4" {
		t.Errorf("Config = %q, want 4", got)
	}
	if got := a.Config("comments", "max"); got != "" {
		t.Errorf("a setting Moodle does not send: %q", got)
	}
}

func TestReviewHidden(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]bool{"noreview": true, "noreviewattempt": true, "nopermission": false} {
		if got := ReviewHidden(&Error{Code: code}); got != want {
			t.Errorf("ReviewHidden(%s) = %v", code, got)
		}
	}
	if ReviewHidden(errors.New("noreview")) {
		t.Error("another error counts as a hidden review")
	}
}

func TestNumText(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]numText{`null`: "", `""`: "", `"7.5"`: "7.5", `7.5`: "7.5"} {
		var got struct{ V numText }
		if err := json.Unmarshal([]byte(`{"V":`+raw+`}`), &got); err != nil || got.V != want {
			t.Errorf("%s: %q, %v, want %q", raw, got.V, err, want)
		}
	}
}

// TestExportedGlossaryEntry: an entry may name the glossary asked for as
// its source or its owner; one that names neither is another's.
func TestExportedGlossaryEntry(t *testing.T) {
	t.Parallel()
	id := func(n int64) jsonID { return jsonID{n: n, ok: true} }
	for name, c := range map[string]struct {
		source, owner jsonID
		want          int64
	}{
		"its own":              {id(0), id(5), 5},
		"exported from it":     {id(5), id(8), 5},
		"exported to it":       {id(8), id(5), 5},
		"another glossary":     {id(0), id(8), 0},
		"another, exported":    {id(9), id(8), 0},
		"a source not sent":    {jsonID{n: 5}, id(8), 0},
		"an answer without id": {jsonID{}, jsonID{}, -1},
	} {
		var got, want idCheck
		got.either(5, c.source, c.owner)
		if c.want >= 0 {
			want.note(c.want == 5)
		}
		if got != want {
			t.Errorf("%s: verdict %v, want %v", name, got.v, want.v)
		}
	}
}
