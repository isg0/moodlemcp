// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/netguard"
)

// Files of a site
//
// Moodle serves the files of web service clients from
// webservice/pluginfile.php/<contextid>/<component>/<filearea>/...: the
// script reads the token with required_param, which takes POST before GET
// (lib/classes/param.php, 4.5 and 5.3), and the file from the path
// (get_file_argument). The token therefore travels in the POST body, as
// it does for every other request, never in the address. The service
// must allow file downloads ("downloadfiles"), as moodle_mobile_app does.
// Errors are answered as JSON (AJAX_SCRIPT): {"error", "errorcode"}; a
// missing file also with HTTP 404 (send_file_not_found). Files come with
// Content-Disposition (send_file, lib/filelib.php), errors without.

// FileScript is the path of Moodle's file script for web service clients.
const FileScript = "/webservice/pluginfile.php"

// Errors of files (fixed texts).
var (
	// ErrFileAddress: the address is not one of the site's files.
	ErrFileAddress = &Error{Msg: "this is not the address of a file on this Moodle site; use a file link from a moodlemcp answer",
		Code: "notsitefile"}
	// ErrFileMissing: Moodle has no such file (or hides it).
	ErrFileMissing = &Error{Msg: "Moodle did not find this file, or it is hidden from you", Code: "filenotfound"}
	// ErrFileRefused: Moodle refused to send the file.
	ErrFileRefused = &Error{Msg: "Moodle refused to send this file to you", Code: "filerefused"}
	// ErrFileDownloads: the service does not allow file downloads.
	ErrFileDownloads = &Error{Msg: "this Moodle site does not allow file downloads through the mobile app service", Code: "nodownloads"}
)

// filePrefixes are the file scripts whose addresses our answers carry:
// the web service one (core_course_get_contents and other fileurls), the
// browser one (links in descriptions) and the token one (with its key
// first, which RedactURL already turns into the browser one).
var filePrefixes = []string{FileScript + "/", "/pluginfile.php/", "/tokenpluginfile.php/"}

// FilePath turns the address of a file of the site into its file path
// ("/<contextid>/<component>/<filearea>/<itemid>/<name>"): the same scheme
// and host as the site (or relative to it), below its path, one of
// Moodle's file scripts. A
// key of tokenpluginfile.php and the query (token, forcedownload) are
// dropped.
func FilePath(base *url.URL, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && u.Scheme == "" && u.Host == "" {
		// A link relative to the site, as some answers carry them.
		root := *base
		root.Path += "/"
		u = root.ResolveReference(u)
	}
	if err != nil || u.User != nil || !strings.EqualFold(u.Scheme, base.Scheme) || !strings.EqualFold(u.Host, base.Host) {
		return "", ErrFileAddress
	}
	p := u.Path
	if !strings.HasPrefix(p, base.Path+"/") {
		return "", ErrFileAddress
	}
	p = strings.TrimPrefix(p, base.Path)
	for _, pre := range filePrefixes {
		rest, ok := strings.CutPrefix(p, pre)
		if !ok {
			continue
		}
		if pre == "/tokenpluginfile.php/" {
			_, rest, _ = strings.Cut(rest, "/")
		}
		return cleanFilePath(rest)
	}
	return "", ErrFileAddress
}

// cleanFilePath checks a file path: a context id first, no dot segments.
func cleanFilePath(rest string) (string, error) {
	parts := strings.Split(rest, "/")
	if len(parts) < 4 {
		return "", ErrFileAddress
	}
	if id, err := strconv.ParseInt(parts[0], 10, 64); err != nil || id <= 0 {
		return "", ErrFileAddress
	}
	for _, s := range parts {
		if s == "." || s == ".." {
			return "", ErrFileAddress
		}
	}
	return "/" + rest, nil
}

// FileContext is the context id of a file path.
func FileContext(filePath string) int64 {
	first, _, _ := strings.Cut(strings.TrimPrefix(filePath, "/"), "/")
	id, _ := strconv.ParseInt(first, 10, 64)
	return id
}

// FileData is a file read from the site.
type FileData struct {
	// Name is the file name (from Moodle's Content-Disposition, else the
	// path).
	Name string
	// MIME is the type Moodle sent, without parameters.
	MIME string
	Data []byte
}

// ErrFileTooLarge is the error of a file above the size limit; it names
// the limit.
func ErrFileTooLarge(limit int64) error {
	return &Error{Msg: fmt.Sprintf("the file is larger than %d MB, the most this server reads", max(limit>>20, 1)), Code: "filetoolarge"}
}

// File reads a file of the site (a path from FilePath) of at most limit
// bytes. The token goes in the POST body; redirects are not followed.
func (s *WS) File(ctx context.Context, filePath string, limit int64) (FileData, error) {
	if _, err := cleanFilePath(strings.TrimPrefix(filePath, "/")); err != nil {
		return FileData{}, err
	}
	// The base has no query or fragment (ParseSite): the escaped path
	// goes after it as it is.
	target := strings.TrimRight(s.Base.String(), "/") + FileScript + (&url.URL{Path: filePath}).EscapedPath()
	ctx = netguard.WithoutRedirects(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(encodeForm(url.Values{"token": {s.token}})))
	if err != nil {
		return FileData{}, ErrFileAddress
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.mu.Lock()
	s.Requests++
	s.mu.Unlock()
	resp, err := s.c.api.Do(req)
	if err != nil {
		return FileData{}, netFailure(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	ctype, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK {
		return FileData{}, fileFailure(resp.StatusCode, ctype, resp.Body)
	}
	if resp.ContentLength > limit {
		return FileData{}, ErrFileTooLarge(limit)
	}
	var buf bytes.Buffer
	if n := resp.ContentLength; n > 0 {
		buf.Grow(int(n) + 1)
	}
	if _, err := buf.ReadFrom(io.LimitReader(resp.Body, limit+1)); err != nil {
		if errors.Is(err, netguard.ErrTooLarge) {
			// The Doer's own cap (the server's is the same 10 MB).
			return FileData{}, ErrFileTooLarge(limit)
		}
		return FileData{}, netFailure(ctx, err)
	}
	if int64(buf.Len()) > limit {
		return FileData{}, ErrFileTooLarge(limit)
	}
	// Moodle sends every file with Content-Disposition (send_file), its
	// JSON errors without one: a course's JSON file shaped like an error
	// stays a file.
	if resp.Header.Get("Content-Disposition") == "" {
		if err := moodleFileError(ctype, buf.Bytes()); err != nil {
			return FileData{}, err
		}
	}
	name := path.Base(filePath)
	if n, err := url.PathUnescape(name); err == nil {
		name = n
	}
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		name = path.Base(params["filename"])
	}
	return FileData{Name: name, MIME: ctype, Data: buf.Bytes()}, nil
}

// fileFailure reads a refused file request: Moodle's JSON error (by its
// code, never its text) or the HTTP status.
func fileFailure(status int, ctype string, body io.Reader) error {
	switch {
	case status >= 300 && status < 400:
		return &Error{Msg: textRedirect, Code: ErrNotMoodle.Code, err: ErrNotMoodle}
	case status >= 500:
		return &Error{Msg: fmt.Sprintf("the Moodle site is unavailable right now (HTTP %d); try again later", status), Code: "unavailable"}
	}
	b, _ := io.ReadAll(io.LimitReader(body, 64<<10))
	if err := moodleFileError(ctype, b); err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return ErrFileMissing
	}
	return ErrFileRefused
}

// moodleFileError reads the JSON error Moodle's file script answers
// (error, errorcode); nil for any other body, a JSON file of a course
// included.
func moodleFileError(ctype string, body []byte) error {
	if ctype != "application/json" || len(body) > 64<<10 {
		return nil
	}
	var e struct {
		Error     *string `json:"error"`
		ErrorCode *string `json:"errorcode"`
	}
	if json.Unmarshal(body, &e) != nil || e.Error == nil || e.ErrorCode == nil {
		return nil
	}
	switch *e.ErrorCode {
	case "invalidtoken", "invalidlogin":
		return &Error{Msg: refusedKey, Code: "invalidtoken", err: ErrAuth, answered: true}
	case "accessexception":
		return ErrFileDownloads
	case "filenotfound":
		return ErrFileMissing
	}
	return ErrFileRefused
}
