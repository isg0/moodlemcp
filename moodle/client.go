// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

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
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/isg0/moodlemcp/netguard"
)

// Service is the web service the official Moodle app uses.
const Service = "moodle_mobile_app"

// Public errors: their text may be shown to the user and the AI.
var (
	// ErrAuth: Moodle refused the token. The errors of a refused token
	// are an *Error that names the likely cause and wraps ErrAuth; test
	// for it with errors.Is.
	ErrAuth = errors.New("the Moodle site refused the token: it may be wrong, reset or expired, or the site has the " +
		"mobile app service off; copy the key again under Preferences, Security keys")
	// ErrNotMoodle: the address answered, but not as a Moodle base
	// address does (a redirect, a missing page, a web page).
	ErrNotMoodle = &Error{Msg: "this does not look like the Moodle base address (use the address of the Moodle home page)",
		Code: "notmoodle"}
)

// Texts of a refused token by cause.
const (
	refusedKey     = "the Moodle site refused the token: it is wrong, was reset or has expired; copy the key again under Preferences, Security keys"
	refusedService = "the Moodle site refused the token: the site has the mobile app service off or the token is not one for it; " +
		"copy the key of the Moodle mobile web service under Preferences, Security keys, or ask the site's administrators"
	refusedProfile = "the Moodle site refused the token: your Moodle profile is not complete; sign in to Moodle in a browser and complete it"
)

// Error is a public error of the remote side. Msg is a fixed text (with a
// function name at most); Code is Moodle's error code when the web service
// answered with one, reduced to letters, digits and underscores.
type Error struct {
	Msg  string
	Code string
	// err is the error it stands for (ErrAuth, a network error), for
	// errors.Is and errors.As; never shown.
	err error
	// answered: Moodle itself refused this one request with a web
	// service exception (see Refused).
	answered bool
}

func (e *Error) Error() string { return e.Msg }

// Unwrap returns the error e stands for, if any.
func (e *Error) Unwrap() error { return e.err }

// Doer sends HTTP requests: a *netguard.Client in production, anything
// that limits addresses, time and size the same way in a host.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client talks to Moodle sites.
type Client struct {
	api Doer
	// files carries StreamFile's downloads (nil: api).
	files Doer
}

// New returns a Client that sends its requests through api.
func New(api Doer) *Client { return &Client{api: api} }

// NewWithFiles is New with a second Doer for StreamFile: downloads to
// disk need a larger size cap and more time than the web service's
// answers and the files read in memory, which keep api.
func NewWithFiles(api, files Doer) *Client { return &Client{api: api, files: files} }

// filesDoer is the Doer of StreamFile.
func (c *Client) filesDoer() Doer {
	if c.files != nil {
		return c.files
	}
	return c.api
}

// pages are paths of Moodle pages people copy from the address bar; the
// base address is what comes before them. ParseSite strips them in a loop
// ("/my/index.php" is "/index.php" after "/my").
var pages = []string{
	"/login/index.php", "/course/view.php", "/course/index.php", "/my/courses.php", "/user/profile.php",
	"/user/preferences.php", "/calendar/view.php", "/grade/report/overview/index.php", "/index.php", "/my",
}

// ParseSite normalizes a site URL: https (a bare host gets https://; plain
// http only with allowHTTP, for tests), no user information, query or
// fragment, no trailing slash. The address of a Moodle page (/my,
// /my/index.php, /login/index.php, /course/view.php?id=5, /index.php and
// other common pages) gives the base address before it. The addresses it resolves to are checked when the
// Doer dials.
func ParseSite(raw string, allowHTTP bool) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	bad := &Error{Msg: "the Moodle address must be the site's base URL, such as https://moodle.example.org"}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return nil, bad
	}
	if u.Scheme == "http" && !allowHTTP {
		return nil, &Error{Msg: "the Moodle address must use https:// (use --allow-private-site only for a local test site)"}
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, bad
	}
	u.Path = strings.TrimRight(u.Path, "/")
	for stripped := true; stripped; {
		stripped = false
		for _, p := range pages {
			if strings.HasSuffix(u.Path, p) {
				u.Path = strings.TrimRight(strings.TrimSuffix(u.Path, p), "/")
				u.RawQuery, u.Fragment = "", ""
				stripped = true
				break
			}
		}
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, bad
	}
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
	var b strings.Builder
	for _, k := range slices.SortedFunc(maps.Keys(v), naturalCompare) {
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

// maxBody caps one answer the client reads, whatever the Doer does: a
// host's Doer may not cap the body (netguard's does, at its MaxBytes).
const maxBody = 32 << 20

// Fixed texts of the site's state.
const (
	textRedirect    = "the address redirects; open the site in a browser and use the address it ends on"
	textMaintenance = "the Moodle site is unavailable right now (maintenance mode); try again later"
)

func (c *Client) post(ctx context.Context, target string, form url.Values) ([]byte, error) {
	// The body holds the token: never re-send it to a redirect.
	ctx = netguard.WithoutRedirects(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(encodeForm(form)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	return answerOf(ctx, c.api, req)
}

// answerOf sends a request through d and reads its answer: the body of a
// 200, else an error that says what is in the way.
func answerOf(ctx context.Context, d Doer, req *http.Request) ([]byte, error) {
	resp, err := d.Do(req)
	if err != nil {
		return nil, netFailure(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readBody(resp)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return nil, &Error{Msg: textRedirect, Code: ErrNotMoodle.Code, err: ErrNotMoodle}
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotMoodle
	case resp.StatusCode >= 500:
		// Maintenance (climaintenance answers 503 with a web page), an
		// overloaded site or a failing proxy in front of it.
		return nil, &Error{Msg: fmt.Sprintf("the Moodle site is unavailable right now (HTTP %d: maintenance, overload or a "+
			"failing proxy); try again later", resp.StatusCode), Code: "unavailable"}
	case resp.StatusCode != http.StatusOK:
		return refused(resp.StatusCode, body)
	}
	return body, nil
}

// readBody reads an answer up to maxBody (netguard.ErrTooLarge past it),
// with room for its announced length made at once.
func readBody(resp *http.Response) ([]byte, error) {
	var buf bytes.Buffer
	if n := resp.ContentLength; n > 0 && n <= maxBody {
		buf.Grow(int(n) + 1) // one more: ReadFrom wants room to see the end
	}
	if _, err := buf.ReadFrom(io.LimitReader(resp.Body, maxBody+1)); err != nil {
		return nil, err
	}
	if buf.Len() > maxBody {
		return nil, netguard.ErrTooLarge
	}
	return buf.Bytes(), nil
}

// refused reads a 4xx answer other than 404. A web service exception is
// passed on for Call to read like any other; a web page is a firewall,
// a rate limit or a login page in front of the site (a fixed text, never
// the page).
func refused(status int, body []byte) ([]byte, error) {
	t := bytes.TrimSpace(body)
	if _, ok := exception(t); ok {
		return body, nil
	}
	if len(t) > 0 && t[0] == '<' {
		return nil, &Error{Msg: fmt.Sprintf("the site refused the request (HTTP %d); a firewall or login page may be in front of Moodle", status),
			Code: "refused"}
	}
	return nil, &Error{Msg: fmt.Sprintf("Moodle answered %d", status)}
}

// netFailure gives the errors of reaching the site that the user can fix
// a text that says how; the cause stays reachable through errors.Is and
// errors.As. Timeouts, cancellation and other failures are returned as
// they are.
func netFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	var dns *net.DNSError
	switch {
	case errors.Is(err, netguard.ErrPrivateAddress):
		return &Error{Msg: "the Moodle address points to a private or reserved network address, which is not allowed " +
			"(use --allow-private-site only for a local test site)", Code: "blocked", err: err}
	case errors.As(err, &dns) && !dns.IsTimeout && !dns.IsTemporary,
		errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return &Error{Msg: "the Moodle site could not be found: check the address and your connection", Code: "unreachable", err: err}
	}
	return err
}

type wsError struct {
	Exception string `json:"exception"`
	ErrorCode string `json:"errorcode"`
	Message   string `json:"message"`
}

var authCodes = map[string]bool{"invalidtoken": true, "invalidlogin": true}

// serviceOff are the codes of a site info refused because the web
// service, or the token's access to it, is off.
var serviceOff = map[string]bool{
	"accessexception": true, "servicenotavailable": true, "webservicenotavailable": true, "enablewsdescription": true,
}

// notRefusals are codes of exceptions that do not refuse the request
// for the user: a bad request or a broken answer (Moodle's or this
// client's fault), not a decision that the user may not see it.
var notRefusals = map[string]bool{"invalidparameter": true, "invalidresponse": true, "codingerror": true}

// wsFailure turns a web service error answer into an error. Moodle's own
// message is never passed on (it may quote input); only the code is.
func wsFailure(function string, we wsError) error {
	code := safeCode(we.ErrorCode)
	switch {
	case we.ErrorCode == "usernotfullysetup":
		return &Error{Msg: refusedProfile, Code: code, err: ErrAuth}
	case authCodes[we.ErrorCode]:
		return &Error{Msg: refusedKey, Code: code, err: ErrAuth}
	case function == SiteInfoFunction && serviceOff[we.ErrorCode]:
		return &Error{Msg: refusedService, Code: code, err: ErrAuth}
	case we.ErrorCode == "sitemaintenance":
		// The site is in maintenance mode (webservice/lib.php): it is
		// unavailable, it did not refuse this request.
		return &Error{Msg: textMaintenance, Code: code}
	}
	if code == "invalidrecord" && strings.Contains(we.Message, "external_functions") {
		// Not a missing course or module: the site has no such function.
		code = "functionmissing"
	}
	return &Error{Msg: "Moodle refused " + function + " (" + code + ")", Code: code, answered: !notRefusals[code]}
}

// Refused tells whether Moodle itself answered a request with a web
// service exception that refuses it (no permission, a hidden course, a
// missing record) or does not offer its function: the site and the token
// work, Moodle just has nothing to give for it. A web page, a transport
// error, a refused token, an unreadable answer, maintenance mode and the
// exceptions of a bad request or answer (invalidparameter,
// invalidresponse, codingerror) are not a refusal.
func Refused(err error) bool {
	var me *Error
	return FeatureOff(err) || (errors.As(err, &me) && me.answered)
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
	t := bytes.TrimSpace(body)
	if we, ok := exception(t); ok {
		return wsFailure(function, we)
	}
	if len(t) > 0 && t[0] == '<' {
		// A web page, not the web service: a wrong address, or a login,
		// portal or proxy page in front of the site.
		return ErrNotMoodle
	}
	if err := json.Unmarshal(body, out); err != nil {
		return unreadable(function, err)
	}
	return nil
}

// exception reads a web service exception answer. Only an object that
// names "exception" or "errorcode" somewhere is decoded as one; any other
// answer is not read twice.
func exception(t []byte) (wsError, bool) {
	var we wsError
	if len(t) == 0 || t[0] != '{' || (!bytes.Contains(t, []byte(`"exception"`)) && !bytes.Contains(t, []byte(`"errorcode"`))) {
		return we, false
	}
	if json.Unmarshal(t, &we) != nil || (we.Exception == "" && we.ErrorCode == "") {
		return we, false
	}
	return we, true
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

// Bool is a Moodle boolean: true or false, 1 or 0, "1" or "0". Any
// other value reads as false; flags where false would show what should
// stay hidden use Hidden.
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

// Hidden is a Moodle flag that hides something (a course, a grade): true
// or false, 1 or 0, "1" or "0" as Bool, but any other value (another
// number, an unknown text, an object) reads as hidden, the careful choice.
// Callers see such an item as hidden, never as open.
type Hidden bool

// UnmarshalJSON reads every form Moodle sends; an unknown one is true.
func (h *Hidden) UnmarshalJSON(raw []byte) error {
	switch strings.Trim(string(raw), `"`) {
	case "false", "0", "", "null":
		*h = false
	default:
		*h = true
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
