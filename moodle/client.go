// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

// Package moodle talks to a Moodle site through its mobile web service
// (moodle_mobile_app) with one user's token: single calls, batches through
// tool_mobile_call_external_functions, lenient decoding of the answers, the
// read-only and write allowlists, and the redaction of tokens from
// everything handed out.
//
// The token travels only in POST bodies, never in a URL, and is never
// logged. Requests go through a Doer, normally a netguard client, which
// keeps them away from private networks.
package moodle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/netguard"
)

// Service is the web service the official Moodle app uses.
const Service = "moodle_mobile_app"

// Public errors: their text may be shown to the user and the AI.
var (
	// ErrAuth: Moodle refused the token.
	ErrAuth = errors.New("the Moodle site refused the token")
)

// Error is a public error of the remote side. Msg is a fixed text (with a
// function name at most); Code is Moodle's error code when the web service
// answered with one, reduced to letters, digits and underscores.
type Error struct {
	Msg  string
	Code string
}

func (e *Error) Error() string { return e.Msg }

// Doer sends HTTP requests: a *netguard.Client in production, anything
// that limits addresses, time and size the same way in a host.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client talks to Moodle sites.
type Client struct {
	api Doer
}

// New returns a Client that sends its requests through api.
func New(api Doer) *Client { return &Client{api: api} }

// ParseSite normalizes a site URL: https (a bare host gets https://; plain
// http only with allowHTTP, for tests), no user information, query or
// fragment, no trailing slash. The addresses it resolves to are checked
// when the Doer dials.
func ParseSite(raw string, allowHTTP bool) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	bad := &Error{Msg: "the Moodle address must be the site's base URL, such as https://moodle.example.org"}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, bad
	}
	if u.Scheme != "https" && (!allowHTTP || u.Scheme != "http") {
		return nil, bad
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}

func endpoint(base *url.URL, path string) string {
	u := *base
	u.Path = base.Path + path
	return u.String()
}

// encodeForm is url.Values.Encode in natural key order: numeric index
// segments compare as numbers, so "requests[2]" comes before
// "requests[10]". PHP keeps the body order of array keys, and a batch is
// answered in that order; Encode's plain string sort would put
// "requests[10]" before "requests[2]" and misalign the answers of a batch
// of more than ten requests.
func encodeForm(v url.Values) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, naturalCompare)
	var b strings.Builder
	for _, k := range keys {
		ek := url.QueryEscape(k)
		for _, val := range v[k] {
			if b.Len() > 0 {
				b.WriteByte('&')
			}
			b.WriteString(ek)
			b.WriteByte('=')
			b.WriteString(url.QueryEscape(val))
		}
	}
	return b.String()
}

// naturalCompare orders strings with runs of digits compared by value.
func naturalCompare(a, b string) int {
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if c := len(na) - len(nb); c != 0 {
				return c
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}
			if c := da - db; c != 0 {
				return c
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return int(a[0]) - int(b[0])
		}
		a, b = a[1:], b[1:]
	}
	return len(a) - len(b)
}

func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

func (c *Client) post(ctx context.Context, target string, form url.Values) ([]byte, error) {
	// The body holds the token: never re-send it to a redirect.
	ctx = netguard.WithoutRedirects(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(encodeForm(form)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.api.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Msg: fmt.Sprintf("Moodle answered %d", resp.StatusCode)}
	}
	return body, nil
}

type wsError struct {
	Exception string `json:"exception"`
	ErrorCode string `json:"errorcode"`
	Message   string `json:"message"`
}

var authCodes = map[string]bool{"invalidtoken": true, "invalidlogin": true, "usernotfullysetup": true}

// wsFailure turns a web service error answer into an error. Moodle's own
// message is never passed on (it may quote input); only the code is.
func wsFailure(function string, we wsError) error {
	if authCodes[we.ErrorCode] || (we.ErrorCode == "accessexception" && function == SiteInfoFunction) {
		return ErrAuth
	}
	code := safeCode(we.ErrorCode)
	if code == "invalidrecord" && strings.Contains(we.Message, "external_functions") {
		// Not a missing course or module: the site has no such function.
		code = "functionmissing"
	}
	return &Error{Msg: "Moodle refused " + function + " (" + code + ")", Code: code}
}

// FeatureOff tells whether an error means the site does not offer a
// function at all (not in the service, or unknown to its version).
func FeatureOff(err error) bool {
	var me *Error
	if !errors.As(err, &me) {
		return false
	}
	switch me.Code {
	case "accessexception", "functionmissing", "servicenotavailable", "webservicenotavailable":
		return true
	}
	return false
}

// Call runs one web service function and decodes its JSON into out.
func (c *Client) Call(ctx context.Context, base *url.URL, token, function string, params url.Values, out any) error {
	form := url.Values{}
	for k, v := range params {
		form[k] = v
	}
	form.Set("wstoken", token)
	form.Set("wsfunction", function)
	form.Set("moodlewsrestformat", "json")
	body, err := c.post(ctx, endpoint(base, "/webservice/rest/server.php"), form)
	if err != nil {
		return err
	}
	if t := bytes.TrimSpace(body); len(t) > 0 && t[0] == '{' {
		var we wsError
		if json.Unmarshal(t, &we) == nil && (we.Exception != "" || we.ErrorCode != "") {
			return wsFailure(function, we)
		}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return unreadable(function, err)
	}
	return nil
}

// CallRaw runs one web service function and returns its JSON as Moodle
// sent it (errors as in Call).
func (c *Client) CallRaw(ctx context.Context, base *url.URL, token, function string, params url.Values) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, base, token, function, params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// safeCode keeps an error code to letters, digits and underscores.
func safeCode(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 60 {
			break
		}
	}
	if b.Len() == 0 {
		return "error"
	}
	return b.String()
}

// SiteInfoFunction checks the token and lists the functions it may call.
const SiteInfoFunction = "core_webservice_get_site_info"

// SiteInfo is core_webservice_get_site_info.
type SiteInfo struct {
	SiteName string `json:"sitename"`
	SiteURL  string `json:"siteurl"`
	Username string `json:"username"`
	FullName string `json:"fullname"`
	Lang     string `json:"lang"`
	UserID   int64  `json:"userid"`
	// Release ("4.5.2+ (Build: 20250221)") and Version (2024100702.05)
	// name the site's Moodle.
	Release string `json:"release"`
	Version string `json:"version"`
	// Functions are the web service functions the token may call.
	Functions []SiteFunction `json:"functions"`
}

// SiteFunction is one function the token may call.
type SiteFunction struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Has tells whether the token may call a web service function.
func (s SiteInfo) Has(function string) bool {
	for _, f := range s.Functions {
		if f.Name == function {
			return true
		}
	}
	return false
}

// SiteInfo checks the token and returns the site and user.
func (c *Client) SiteInfo(ctx context.Context, base *url.URL, token string) (SiteInfo, error) {
	var s SiteInfo
	if err := c.Call(ctx, base, token, SiteInfoFunction, nil, &s); err != nil {
		return s, err
	}
	if s.UserID <= 0 {
		return s, &Error{Msg: "Moodle sent no user for this token"}
	}
	return s, nil
}

// Bool is a Moodle boolean: true or false, 1 or 0, "1" or "0".
type Bool bool

// UnmarshalJSON reads every form Moodle sends.
func (b *Bool) UnmarshalJSON(raw []byte) error {
	switch strings.Trim(string(raw), `"`) {
	case "true", "1":
		*b = true
	default:
		*b = false
	}
	return nil
}

// unreadable is the error of an answer that does not decode. It names
// where it broke (a field and the types, or a byte offset), never a value
// from the answer.
func unreadable(function string, err error) error {
	msg := "Moodle sent an unreadable answer to " + function
	var te *json.UnmarshalTypeError
	var se *json.SyntaxError
	switch {
	case errors.As(err, &te):
		where := te.Field
		if where == "" {
			where = "the answer"
		}
		kind, _, _ := strings.Cut(te.Value, " ") // "number 3.5": the type only
		msg += " (" + where + ": " + kind + " instead of " + te.Type.String() + ")"
	case strings.Contains(err.Error(), "unexpected end of JSON input"):
		msg += " (empty or cut off)"
	case errors.As(err, &se):
		msg += " (broken JSON at byte " + strconv.FormatInt(se.Offset, 10) + ")"
	}
	return &Error{Msg: msg}
}
