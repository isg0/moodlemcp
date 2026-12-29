// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package testmoodle is a fake Moodle site on httptest for tests: the
// mobile web service functions the tools call, in the answer shapes of
// a supported Moodle line (4.5 by default, 5.3 with Line53 or
// MOODLEMCP_TEST_MOODLE=5.3; docs/moodle-versions.md), batching through tool_mobile_call_external_functions (answered
// in body order, as PHP does) and the write functions, which it records.
// All data is synthetic; no test contacts a real Moodle.
//
// The fake is strict where Moodle is: each function takes the parameters
// its line declares (signatures) and refuses unknown or missing
// required ones with Moodle's invalid_parameter_exception. A test fails
// when the code under test sent such a call, unless it sets
// AllowInvalid. Modes make the site fail as real ones do: an HTML page
// with an HTTP error (Outage: maintenance, a proxy error), exceptions
// with debuginfo (Debug) and requests that never get an answer (Stall).
package testmoodle

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Token is the fake's valid token. Tests look for it in every output.
const Token = "faketoken-5c1e7a9b3d2f4e6a8b0c"

// UserID is the fake user's id.
const UserID = 42

// Courses of the seeded data.
const (
	CourseAlgo = 12
	CourseDB   = 13
)

// Write is one call of a write function the fake received.
type Write struct {
	Function string
	Params   url.Values
}

// Line is a Moodle line the fake answers as: its release and version
// (as the site info names them) and what differs from 4.5.
type Line struct {
	Name    string // major.minor, as moodle.SupportedLines names it
	Release string
	Version string
}

// The lines the fake models, read in Moodle's source at the tags v4.5.17
// and v5.3.2 (docs/moodle-versions.md lists their differences).
var (
	Line45 = Line{Name: "4.5", Release: "4.5.17 (Build: 20261207)", Version: "2024100717.00"}
	Line53 = Line{Name: "5.3", Release: "5.3.2 (Build: 20261207)", Version: "2026100502.00"}
)

// Lines are the lines the fake models, oldest first.
func Lines() []Line { return []Line{Line45, Line53} }

// LineEnv names the environment variable that picks the line of New
// ("4.5", the default, or "5.3"): scripts/check.sh runs the tests once
// for each line.
const LineEnv = "MOODLEMCP_TEST_MOODLE"

// DefaultLine is the line New answers as.
func DefaultLine() Line {
	v := os.Getenv(LineEnv)
	for _, l := range Lines() {
		if l.Name == v {
			return l
		}
	}
	if v != "" {
		panic("testmoodle: " + LineEnv + " must be 4.5 or 5.3")
	}
	return Line45
}

// only53 are the functions 5.x has and 4.5 does not.
var only53 = []string{"mod_quiz_get_user_quiz_attempts"}

// Knows tells whether the line has a function at all.
func (l Line) Knows(fn string) bool { return l.Name != Line45.Name || !slices.Contains(only53, fn) }

// Functions are the functions of the fake that the line has.
func (l Line) Functions() []string {
	return slices.DeleteFunc(allFunctions(), func(fn string) bool { return !l.Knows(fn) })
}

// Fake is a Moodle site with one user.
type Fake struct {
	uploads
	Server *httptest.Server
	mu     sync.Mutex
	// Line is the Moodle line the fake answers as.
	Line Line
	// Functions are listed by the site info (AllFunctions by default);
	// Missing answer as unknown to the site even when listed.
	Functions []string
	// Blocks are each course's blocks for core_block_get_course_blocks
	// (instanceid, name, region, positionid, collapsible, dockable and
	// contents: title, content, contentformat, footer, files).
	Blocks  map[int64][]map[string]any
	Missing map[string]bool
	// Calls counts every function (inside batches too); Requests counts
	// HTTP requests to the web service (a batch is one); Writes records
	// the write calls; BatchOrders keeps the function order of each batch
	// as the body sent it.
	Calls       map[string]int
	Requests    int
	Writes      []Write
	BatchOrders [][]string
	// AlsoToken, when set, is taken like Token: a token in Moodle's own
	// form (32 hex characters), as a browser sign-in hands over.
	AlsoToken string
	// Data per function family (seeded by New; tests may change it under
	// Lock).
	Courses      []map[string]any
	Contents     map[int64][]map[string]any
	Modules      map[int64]map[string]any // by cmid: core_course_get_course_module
	Assignments  map[int64][]map[string]any
	Status       map[int64]map[string]any // by assignment id
	GradeItems   map[int64][]map[string]any
	NoGrades     map[int64]bool
	CourseGrades []map[string]any
	Events       []map[string]any
	ActionEvents []map[string]any
	ByCourses    map[string][]map[string]any // *_by_courses: activities with "course"
	BestGrades   map[int64]float64
	Groups       map[int64][]map[string]any
	Recordings   map[int64][]map[string]any
	Forums       []map[string]any
	Discussions  map[int64][]map[string]any
	Posts        map[int64]map[string]any // by discussion id: the whole answer
	Participants map[int64][]map[string]any
	// Updates are core_course_get_updates_since's instances per course.
	Updates map[int64][]map[string]any
	// QuizAttempts are the user's attempts per quiz id.
	QuizAttempts map[int64][]map[string]any
	// Choices are the choices and group choices by course module; the
	// instance id is the course module's plus 1000 (SeedChoices).
	Choices map[int64]*ChoiceData
	// Glossaries and Wikis are contents by instance id (SeedBooks).
	Glossaries map[int64][]map[string]any
	Wikis      map[int64][]WikiSet
	// QuizReviews are the reviews per attempt id (grade, additionaldata,
	// questions); a finished attempt without one is not shown (noreview).
	QuizReviews map[int64]map[string]any
	// Gradable are the courses where the user holds mod/assign:grade
	// (the capabilities filter of mod_assign_get_assignments).
	Gradable map[int64]bool
	// AssignParticipants answer mod_assign_list_participants per
	// assignment id; an assignment without an entry is refused as Moodle
	// refuses a user without mod/assign:viewgrades. A participant's
	// "groupid" is the group it belongs to: the groupid filter reads it
	// always, the answer names it (groupid, groupname) only for a team
	// submission assignment ("teamsubmission" 1 in Assignments), as
	// Moodle does. skip and limit page the list.
	AssignParticipants map[int64][]map[string]any
	// ActivityGroups answer core_group_get_activity_allowed_groups per
	// course module id (id, name, description; courseid is added); a
	// module without an entry and not in Modules is not found.
	ActivityGroups map[int64][]map[string]any
	// Reorder, when set, changes the answers of each batch before they
	// are sent (a Moodle that answers out of step, for tests of the
	// answer checks); Reordered counts the batches it changed.
	Reorder   func(responses []map[string]any) []map[string]any
	Reordered int
	// Params keeps the parameters of the last call of each function.
	Params map[string]url.Values
	// Roles are the role short names of the user (UserID) per course,
	// for core_user_get_course_user_profiles; a course without an entry
	// answers a profile without roles.
	Roles map[int64][]string
	// Zone holds the time zone values Moodle 4.5 and 5.3 declare (the
	// same in both lines): the user's profile zone for
	// core_user_get_users_by_field, the site's zone settings for
	// tool_mobile_get_config (section locationsettings).
	Zone Zone
	// Extra answers further functions by name (the generic call).
	Extra map[string]any
	// Override answers a function by name in place of its usual answer
	// (a Moodle that sends more than was asked, for tests of the
	// rechecks a tool makes of what comes back).
	Override map[string]any
	// Invalid records the calls refused for their parameters
	// ("function: reason"); the test fails if any are left at its end,
	// unless AllowInvalid is set (a test of sending bad parameters).
	Invalid      []string
	AllowInvalid bool
	// Outage, when set, answers the requests it names with its HTTP
	// status and HTML page instead of the web service.
	Outage *Outage
	// Debug adds Moodle's debuginfo (with DebugSecret in it) to every
	// exception, as a site with debugging on does.
	Debug bool
	// Stall names functions whose requests get no answer until the
	// client gives up (a single call, or a batch that holds one).
	Stall []string
	// Filter holds the data of the course filter, forum and notification
	// functions (fake_filter.go).
	Filter FilterData
	// Files are served at webservice/pluginfile.php by file path, and
	// FileReads counts their requests (fake_file.go).
	Files     map[string]File
	FileReads int
}

// featureAnswers answer the functions a file fake_<feature>.go adds, by
// name; featureSeeds seed their data after seed. Each file registers its
// own in an init, so features never edit the same lines here.
var (
	featureAnswers = map[string]func(f *Fake, form url.Values) any{}
	featureSeeds   []func(f *Fake)
)

// Zone are the time zone values of the fake: "99" is Moodle's "the
// default" (the user's: the site's zone; the site's: the server's).
type Zone struct {
	// User is the profile's timezone; UserHidden leaves it out of the
	// profile, as Moodle does for a field the admin hides
	// (hiddenuserfields).
	User       string
	UserHidden bool
	// Site is the setting timezone, Force the setting forcetimezone.
	Site  string
	Force string
}

// Outage is a site that answers with a web page instead of the web
// service: Status and the HTML Body, for the functions named (every one
// when Functions is empty; a batch is tool_mobile_call_external_functions).
type Outage struct {
	Status    int
	Body      string
	Functions []string
}

// Maintenance is Moodle's climaintenance page: HTTP 503 with HTML.
func Maintenance() *Outage {
	return &Outage{Status: http.StatusServiceUnavailable, Body: "<!DOCTYPE html><html><head><title>Site under maintenance</title></head>" +
		"<body><h1>This site is undergoing maintenance and is currently not available</h1></body></html>"}
}

// ProxyError is a reverse proxy's error page: HTTP 502 with HTML.
func ProxyError() *Outage {
	return &Outage{Status: http.StatusBadGateway, Body: "<html><head><title>502 Bad Gateway</title></head>" +
		"<body><center><h1>502 Bad Gateway</h1></center><hr><center>nginx</center></body></html>"}
}

// DebugSecret is planted in every debuginfo (Debug): no output may carry it.
const DebugSecret = "debuginfo-should-not-leak SELECT * FROM mdl_user WHERE id = 42"

// AllFunctions lists every function the fake offers on its default
// line (DefaultLine), batching included.
func AllFunctions() []string { return DefaultLine().Functions() }

func allFunctions() []string {
	out := []string{
		"core_webservice_get_site_info", "tool_mobile_call_external_functions",
		"core_enrol_get_users_courses", "core_course_get_contents", "core_course_get_course_module", //nolint:misspell // British on purpose: Moodle function name
		"core_course_get_course_module_by_instance", "mod_assign_get_assignments", "mod_assign_get_submission_status",
		"gradereport_user_get_grade_items", "gradereport_overview_get_course_grades", "core_calendar_get_calendar_events",
		"core_calendar_get_action_events_by_timesort", "mod_forum_get_forums_by_courses", "mod_forum_get_forum_discussions",
		"mod_forum_get_discussion_posts", "core_enrol_get_enrolled_users", "mod_quiz_get_quizzes_by_courses", //nolint:misspell // British on purpose: Moodle function name
		"mod_quiz_get_user_best_grade", "mod_page_get_pages_by_courses", "mod_resource_get_resources_by_courses",
		"mod_url_get_urls_by_courses", "mod_folder_get_folders_by_courses", "core_group_get_course_user_groups",
		"mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses", "mod_bigbluebuttonbn_get_recordings",
		"core_completion_get_activities_completion_status", "core_message_get_messages", "core_user_get_users_by_field",
		"core_completion_update_activity_completion_status_manually", "mod_assign_save_submission",
		"mod_assign_submit_for_grading", "mod_forum_add_discussion_post", "mod_forum_add_discussion",
		"core_course_get_updates_since", "mod_quiz_get_user_quiz_attempts", "mod_quiz_get_user_attempts",
		"mod_assign_list_participants", "core_user_get_course_user_profiles", "tool_mobile_get_config",
		"core_group_get_activity_allowed_groups",
	}
	names := slices.Sorted(maps.Keys(featureAnswers))
	return append(out, names...)
}

// New starts a fake site of the default line (DefaultLine) with the
// seeded data; it stops with the test.
func New(t testing.TB) *Fake {
	t.Helper()
	return NewLine(t, DefaultLine())
}

// NewLine starts a fake site of a Moodle line with the seeded data.
func NewLine(t testing.TB, line Line) *Fake {
	t.Helper()
	f := &Fake{Line: line, Functions: line.Functions(), Missing: map[string]bool{}, Calls: map[string]int{}, Extra: map[string]any{}, Override: map[string]any{},
		Params: map[string]url.Values{}}
	f.seed()
	for _, seed := range featureSeeds {
		seed(f)
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() {
		f.Server.Close()
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.Invalid) > 0 && !f.AllowInvalid {
			t.Errorf("the fake Moodle refused parameters Moodle would refuse too: %s", strings.Join(f.Invalid, "; "))
		}
	})
	return f
}

// URL is the site's base URL.
func (f *Fake) URL() string { return f.Server.URL }

// Lock runs fn with the fake's data locked.
func (f *Fake) Lock(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

// Count returns the calls of a function.
func (f *Fake) Count(fn string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Calls[fn]
}

// Offer removes or adds functions of the site info.
func (f *Fake) Offer(fn string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Functions = slices.DeleteFunc(f.Functions, func(s string) bool { return s == fn })
	if on {
		f.Functions = append(f.Functions, fn)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// servePublicConfig answers tool_mobile_get_public_config without a
// token, as every Moodle does before a login: the app is on.
func (f *Fake) servePublicConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Query().Get("info") != "tool_mobile_get_public_config" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	root := f.URL()
	writeJSON(w, []map[string]any{{"error": false, "data": map[string]any{
		"wwwroot": root, "httpswwwroot": root, "sitename": "Fake Moodle", "typeoflogin": 1,
		"enablewebservices": 1, "enablemobilewebservice": 1, "launchurl": root + "/admin/tool/mobile/launch.php",
	}}})
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, FileScript+"/") {
		f.serveFile(w, r)
		return
	}
	if r.URL.Path == UploadScript {
		f.serveUpload(w, r)
		return
	}
	if r.URL.Path == "/lib/ajax/service-nologin.php" {
		f.servePublicConfig(w, r)
		return
	}
	if r.URL.Path != "/webservice/rest/server.php" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost || r.URL.RawQuery != "" {
		http.Error(w, "post only, nothing in the URL", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	form, err := url.ParseQuery(string(body))
	if err != nil || form.Get("moodlewsrestformat") != "json" {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	fn := form.Get("wsfunction")
	if f.stalled(fn, form) {
		<-r.Context().Done() // the client gave up
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests++
	if o := f.Outage; o != nil && (len(o.Functions) == 0 || slices.Contains(o.Functions, fn)) {
		f.Calls[fn]++
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(o.Status)
		_, _ = io.WriteString(w, o.Body)
		return
	}
	if tok := form.Get("wstoken"); tok != Token && (f.AlsoToken == "" || tok != f.AlsoToken) {
		f.Calls[fn]++
		writeJSON(w, map[string]any{"exception": "moodle_exception", "errorcode": "invalidtoken", "message": "Invalid token - token not found"})
		return
	}
	f.rawText = form.Get("moodlewssettingraw") == "1" && form.Get("moodlewssettingfileurl") == "0"
	defer func() { f.rawText = false }()
	params := url.Values{}
	for k, v := range form {
		// Moodle takes the settings of an answer (moodlewssettingraw and
		// others) out of the parameters too.
		if k != "wstoken" && k != "wsfunction" && k != "moodlewsrestformat" && !strings.HasPrefix(k, "moodlewssetting") {
			params[k] = v
		}
	}
	if fn == "tool_mobile_call_external_functions" && f.offered(fn) {
		f.Calls[fn]++
		if exc := f.invalid(fn, params); exc != nil {
			writeJSON(w, exc)
			return
		}
		writeJSON(w, f.debug(f.batch(string(body))))
		return
	}
	writeJSON(w, f.debug(f.answer(fn, params)))
}

// stalled tells whether a request names a function of Stall, itself or
// in its batch.
func (f *Fake) stalled(fn string, form url.Values) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.Stall) == 0 {
		return false
	}
	if slices.Contains(f.Stall, fn) {
		return true
	}
	for k, v := range form {
		if strings.HasPrefix(k, "requests[") && strings.HasSuffix(k, "][function]") && slices.Contains(f.Stall, v[0]) {
			return true
		}
	}
	return false
}

// invalid checks the parameters of fn as Moodle does; it returns
// Moodle's exception for parameters Moodle refuses (and records them),
// nil for good ones.
func (f *Fake) invalid(fn string, params url.Values) map[string]any {
	why := checkParams(f.Line, fn, params)
	if why == "" {
		return nil
	}
	f.Invalid = append(f.Invalid, fn+": "+why)
	return map[string]any{"exception": "invalid_parameter_exception", "errorcode": "invalidparameter",
		"message": "Invalid parameter value detected", "debuginfo": why}
}

// debug gives an exception answer Moodle's debuginfo when Debug is on,
// and takes it away when it is off (Moodle sends it only with debugging
// on). A batch carries its exceptions as JSON text; those get it too.
func (f *Fake) debug(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if m["exception"] != nil {
		m = maps.Clone(m)
		if f.Debug {
			m["debuginfo"] = DebugSecret + " (" + fmt.Sprint(m["debuginfo"]) + ")"
		} else {
			delete(m, "debuginfo")
		}
		return m
	}
	if rs, ok := m["responses"].([]map[string]any); ok {
		for _, r := range rs {
			if exc, ok := r["exception"].(string); ok {
				var inner map[string]any
				if json.Unmarshal([]byte(exc), &inner) == nil {
					b, _ := json.Marshal(f.debug(inner))
					r["exception"] = string(b)
				}
			}
		}
	}
	return v
}

func (f *Fake) offered(fn string) bool { return slices.Contains(f.Functions, fn) && !f.Missing[fn] }

// batch answers tool_mobile_call_external_functions. PHP keeps the body
// order of array keys, so the requests are answered in the order their
// keys first appear in the body, not by index; it stops at the first
// failing request, as Moodle does.
func (f *Fake) batch(body string) any {
	type item struct{ fn, args string }
	byKey := map[string]*item{}
	var order []string
	for pair := range strings.SplitSeq(body, "&") {
		k, v, _ := strings.Cut(pair, "=")
		key, err1 := url.QueryUnescape(k)
		val, err2 := url.QueryUnescape(v)
		if err1 != nil || err2 != nil || !strings.HasPrefix(key, "requests[") {
			continue
		}
		idx, field, ok := strings.Cut(strings.TrimPrefix(key, "requests["), "][")
		if !ok {
			continue
		}
		it, seen := byKey[idx]
		if !seen {
			it = &item{}
			byKey[idx] = it
			order = append(order, idx)
		}
		switch strings.TrimSuffix(field, "]") {
		case "function":
			it.fn = val
		case "arguments":
			it.args = val
		}
	}
	var fns []string
	responses := []map[string]any{}
	for _, idx := range order {
		it := byKey[idx]
		fns = append(fns, it.fn)
		var args map[string]any
		if json.Unmarshal([]byte(it.args), &args) != nil {
			return map[string]any{"exception": "invalid_parameter_exception", "errorcode": "invalidparameter"}
		}
		inner := url.Values{}
		flatten("", args, inner)
		ans := f.answer(it.fn, inner)
		if m, ok := ans.(map[string]any); ok && m["exception"] != nil {
			exc, _ := json.Marshal(m)
			responses = append(responses, map[string]any{"error": true, "exception": string(exc)})
			break
		}
		data, _ := json.Marshal(ans)
		responses = append(responses, map[string]any{"error": false, "data": string(data)})
	}
	f.BatchOrders = append(f.BatchOrders, fns)
	if f.Reorder != nil {
		responses = f.Reorder(responses)
		f.Reordered++
	}
	return map[string]any{"responses": responses}
}

// flatten turns a JSON object back into REST form parameters.
func flatten(prefix string, v any, out url.Values) {
	key := func(k string) string {
		if prefix == "" {
			return k
		}
		return prefix + "[" + k + "]"
	}
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			flatten(key(k), val, out)
		}
	case []any:
		for i, val := range x {
			flatten(key(strconv.Itoa(i)), val, out)
		}
	case string:
		out.Set(prefix, x)
	case float64:
		out.Set(prefix, strconv.FormatFloat(x, 'f', -1, 64))
	case bool:
		if x {
			out.Set(prefix, "1")
		} else {
			out.Set(prefix, "0")
		}
	}
}

// Moodle's error answers.
func refuse() map[string]any {
	return map[string]any{"exception": "webservice_access_exception", "errorcode": "accessexception", "message": "Access control exception"}
}

func missing() map[string]any {
	return map[string]any{"exception": "dml_missing_record_exception", "errorcode": "invalidrecord", "message": "Can't find data record in database table external_functions."}
}

func noRecord() map[string]any {
	return map[string]any{"exception": "dml_missing_record_exception", "errorcode": "invalidrecord", "message": "Can't find data record in database table course_modules."}
}

func toInt(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
}

func nonNil(v []map[string]any) []map[string]any {
	if v == nil {
		return []map[string]any{}
	}
	return v
}

// answer runs one function (the lock held) and answers it in the shape
// of the fake's line.
func (f *Fake) answer(fn string, form url.Values) any {
	return f.forLine(fn, f.answerBase(fn, form))
}

// answerBase is answer without the fields of a line.
func (f *Fake) answerBase(fn string, form url.Values) any {
	f.Calls[fn]++
	f.Params[fn] = form
	if f.Missing[fn] || !f.Line.Knows(fn) {
		return missing()
	}
	if !slices.Contains(f.Functions, fn) {
		return refuse()
	}
	if exc := f.invalid(fn, form); exc != nil {
		return exc
	}
	if v, ok := f.Override[fn]; ok {
		return v
	}
	id := func(name string) int64 { n, _ := strconv.ParseInt(form.Get(name), 10, 64); return n }
	list := func(prefix string) []int64 {
		var out []int64
		for i := 0; ; i++ {
			v := form.Get(prefix + "[" + strconv.Itoa(i) + "]")
			if v == "" {
				return out
			}
			n, _ := strconv.ParseInt(v, 10, 64)
			out = append(out, n)
		}
	}
	if w := f.write(fn, form); w != nil {
		return w
	}
	switch fn {
	case "core_webservice_get_site_info":
		functions := []map[string]any{}
		for _, name := range f.Functions {
			functions = append(functions, map[string]any{"name": name, "version": f.Line.Version})
		}
		return map[string]any{"sitename": "Fake Moodle", "siteurl": f.URL(), "username": "student", "fullname": "Sam Student",
			"lang": "en", "userid": UserID, "functions": functions, "release": f.Line.Release, "version": f.Line.Version,
			"userprivateaccesskey": "privkey-should-not-leak"}
	case "core_enrol_get_users_courses": //nolint:misspell // British on purpose: Moodle function name
		if id("userid") != UserID {
			return map[string]any{"exception": "required_capability_exception", "errorcode": "nopermissions"}
		}
		out := make([]map[string]any, 0, len(f.Courses))
		for _, c := range f.Courses {
			c = maps.Clone(c)
			c["visible"] = visible(c)
			out = append(out, c)
		}
		return out
	case "core_course_get_contents":
		secs := nonNil(f.Contents[id("courseid")])
		if form.Get("options[0][name]") == "cmid" {
			return oneModule(secs, id("options[0][value]"))
		}
		return secs
	case "core_course_get_course_module":
		cm, ok := f.Modules[id("cmid")]
		if !ok {
			return noRecord()
		}
		return map[string]any{"cm": cm, "warnings": []any{}}
	case "core_course_get_course_module_by_instance":
		for _, cm := range f.Modules {
			if cm["modname"] == form.Get("module") && toInt(cm["instance"]) == id("instance") {
				return map[string]any{"cm": cm, "warnings": []any{}}
			}
		}
		return noRecord()
	case "mod_assign_get_assignments":
		courses := []map[string]any{}
		for _, cid := range list("courseids") {
			if form.Get("capabilities[0]") == "mod/assign:grade" && !f.Gradable[cid] {
				continue
			}
			courses = append(courses, map[string]any{"id": cid, "fullname": "", "assignments": nonNil(f.Assignments[cid])})
		}
		return map[string]any{"courses": courses, "warnings": []any{}}
	case "mod_assign_get_submission_status":
		st, ok := f.Status[id("assignid")]
		if !ok {
			st = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"}, "gradingstatus": "notgraded"}, "warnings": []any{}}
		}
		return f.statusText(withStatusIDs(st, id("assignid")))
	case "gradereport_user_get_grade_items":
		cid := id("courseid")
		if f.NoGrades[cid] {
			return map[string]any{"exception": "moodle_exception", "errorcode": "nopermissiontoviewgrades"}
		}
		return map[string]any{"usergrades": []map[string]any{{"courseid": cid, "userid": UserID, "gradeitems": nonNil(f.GradeItems[cid])}}, "warnings": []any{}}
	case "gradereport_overview_get_course_grades":
		return map[string]any{"grades": nonNil(f.CourseGrades), "warnings": []any{}}
	case "core_calendar_get_calendar_events":
		want := map[int64]bool{}
		for _, c := range list("events[courseids]") {
			want[c] = true
		}
		out := []map[string]any{}
		for _, e := range f.Events {
			if want[toInt(e["courseid"])] {
				out = append(out, e)
			}
		}
		return map[string]any{"events": out, "warnings": []any{}}
	case "core_calendar_get_action_events_by_timesort":
		return f.actionEvents(form)
	case "mod_forum_get_forums_by_courses":
		want := map[int64]bool{}
		for _, c := range list("courseids") {
			want[c] = true
		}
		out := []map[string]any{}
		for _, fo := range f.Forums {
			if want[toInt(fo["course"])] {
				out = append(out, fo)
			}
		}
		return out
	case "mod_forum_get_forum_discussions":
		return map[string]any{"discussions": nonNil(f.Discussions[id("forumid")]), "warnings": []any{}}
	case "mod_forum_get_discussion_posts":
		p, ok := f.Posts[id("discussionid")]
		if !ok {
			return noRecord()
		}
		p = maps.Clone(p)
		if posts, ok := p["posts"].([]map[string]any); ok {
			p["posts"] = withIDs(posts, "discussionid", id("discussionid"))
		}
		return p
	case "core_enrol_get_enrolled_users": //nolint:misspell // British on purpose: Moodle function name
		ps := nonNil(f.Participants[id("courseid")])
		from, limit := 0, 0
		for i := 0; form.Get("options["+strconv.Itoa(i)+"][name]") != ""; i++ {
			// Moodle's limitfrom and limitnumber options (SQL limits;
			// limitnumber 0: no limit).
			switch form.Get("options[" + strconv.Itoa(i) + "][name]") {
			case "limitfrom":
				from = int(id("options[" + strconv.Itoa(i) + "][value]"))
			case "limitnumber":
				limit = int(id("options[" + strconv.Itoa(i) + "][value]"))
			}
		}
		return page(ps, from, limit)
	case "core_course_get_updates_since":
		return map[string]any{"instances": nonNil(f.Updates[id("courseid")]), "warnings": []any{}}
	case "mod_quiz_get_user_quiz_attempts":
		return map[string]any{"attempts": withIDs(f.QuizAttempts[id("quizid")], "quiz", id("quizid"), "userid", UserID), "warnings": []any{}}
	case "mod_quiz_get_user_attempts":
		return map[string]any{"attempts": oldAttemptStates(withIDs(f.QuizAttempts[id("quizid")], "quiz", id("quizid"), "userid", UserID)),
			"warnings": []any{}}
	case "mod_assign_list_participants":
		ps, ok := f.AssignParticipants[id("assignid")]
		if !ok {
			return map[string]any{"exception": "required_capability_exception", "errorcode": "nopermissions",
				"message": "Sorry, but you do not currently have permissions to do that (View grades)."}
		}
		return f.assignParticipants(ps, id("assignid"), id("groupid"), int(id("skip")), int(id("limit")))
	case "core_group_get_activity_allowed_groups":
		gs, ok := f.ActivityGroups[id("cmid")]
		cm, known := f.Modules[id("cmid")]
		if !ok && !known {
			return noRecord()
		}
		out := withIDs(gs, "courseid", toInt(cm["course"]), "description", "", "descriptionformat", 1, "idnumber", "")
		return map[string]any{"groups": out, "canaccessallgroups": false, "warnings": []any{}}
	case "core_user_get_course_user_profiles":
		return f.profiles(form)
	case "core_user_get_users_by_field":
		return f.usersByField(form)
	case "tool_mobile_get_config":
		// admin/tool/mobile/classes/api.php get_config: the section
		// locationsettings holds timezone and forcetimezone (PARAM_RAW
		// values); an empty section holds every setting.
		settings := []map[string]any{}
		if s := form.Get("section"); s == "" || s == "locationsettings" {
			settings = append(settings, map[string]any{"name": "timezone", "value": f.Zone.Site},
				map[string]any{"name": "forcetimezone", "value": f.Zone.Force})
		}
		if form.Get("section") == "" {
			settings = append(settings, map[string]any{"name": "sitename", "value": "Fake Moodle"})
		}
		return map[string]any{"settings": settings, "warnings": []any{}}
	case "mod_quiz_get_user_best_grade":
		g, ok := f.BestGrades[id("quizid")]
		if !ok {
			return map[string]any{"hasgrade": false, "warnings": []any{}}
		}
		return map[string]any{"hasgrade": true, "grade": g, "warnings": []any{}}
	case "core_group_get_course_user_groups":
		return map[string]any{"groups": withIDs(f.Groups[id("courseid")], "courseid", id("courseid")), "warnings": []any{}}
	case "mod_bigbluebuttonbn_get_recordings":
		rows := nonNil(f.Recordings[id("bigbluebuttonbnid")])
		data, _ := json.Marshal(rows)
		return map[string]any{"status": true, "tabledata": map[string]any{"activity": "", "data": string(data)}, "warnings": []any{}}
	}
	if listName, ok := byCoursesList[fn]; ok {
		want := map[int64]bool{}
		for _, c := range list("courseids") {
			want[c] = true
		}
		out := []map[string]any{}
		for _, a := range f.ByCourses[fn] {
			if want[toInt(a["course"])] {
				out = append(out, a)
			}
		}
		return map[string]any{listName: out, "warnings": []any{}}
	}
	if answer, ok := featureAnswers[fn]; ok {
		return answer(f, form)
	}
	if v, ok := f.Extra[fn]; ok {
		return v
	}
	return refuse()
}

var byCoursesList = map[string]string{
	"mod_page_get_pages_by_courses": "pages", "mod_quiz_get_quizzes_by_courses": "quizzes",
	"mod_resource_get_resources_by_courses": "resources", "mod_url_get_urls_by_courses": "urls",
	"mod_folder_get_folders_by_courses": "folders", "mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses": "bigbluebuttonbns",
}

// write answers and records the write functions.
func (f *Fake) write(fn string, form url.Values) any {
	switch fn {
	case "core_completion_update_activity_completion_status_manually", "mod_assign_save_submission",
		"mod_assign_submit_for_grading", "mod_forum_add_discussion_post", "mod_forum_add_discussion":
	default:
		return nil
	}
	f.Writes = append(f.Writes, Write{Function: fn, Params: maps.Clone(form)})
	switch fn {
	case "core_completion_update_activity_completion_status_manually":
		return map[string]any{"status": true, "warnings": []any{}}
	case "mod_assign_save_submission":
		return f.saveSubmission(form)
	case "mod_assign_submit_for_grading":
		return []any{}
	case "mod_forum_add_discussion_post":
		return f.addedPost(form)
	default:
		return map[string]any{"discussionid": 7001, "warnings": []any{}}
	}
}

// profiles answers core_user_get_course_user_profiles as Moodle does:
// the courses of the list are keyed by user id (a user named twice gets
// the last course), a user the token may not see is refused (the fake
// knows no other user's profile), and so is a course the user may not
// enter (not enrolled, or hidden).
func (f *Fake) profiles(form url.Values) any {
	courseOf := map[int64]int64{}
	var users []int64
	for i := 0; ; i++ {
		k := "userlist[" + strconv.Itoa(i) + "]"
		if form.Get(k+"[userid]") == "" {
			break
		}
		u, _ := strconv.ParseInt(form.Get(k+"[userid]"), 10, 64)
		c, _ := strconv.ParseInt(form.Get(k+"[courseid]"), 10, 64)
		if u != UserID {
			return map[string]any{"exception": "required_capability_exception", "errorcode": "nopermissions",
				"message": "Sorry, but you do not currently have permissions to do that (View user profiles)."}
		}
		if _, seen := courseOf[u]; !seen {
			users = append(users, u)
		}
		courseOf[u] = c
	}
	out := []map[string]any{}
	for _, u := range users {
		i := slices.IndexFunc(f.Courses, func(c map[string]any) bool { return toInt(c["id"]) == courseOf[u] })
		if i < 0 || (visible(f.Courses[i]) == 0 && !slices.ContainsFunc(f.Roles[courseOf[u]], seesHidden)) {
			// Moodle's require_login: a course the user may not enter
			// (not enrolled, or hidden from a user without
			// moodle/course:viewhiddencourses).
			return map[string]any{"exception": "require_login_exception", "errorcode": "requireloginerror",
				"message": "Course or activity not accessible."}
		}
		roles := []map[string]any{}
		for i, name := range f.Roles[courseOf[u]] {
			roles = append(roles, map[string]any{"roleid": 100 + i, "name": name, "shortname": name, "sortorder": i})
		}
		out = append(out, map[string]any{"id": u, "fullname": "Sam Student", "email": "sam@example.org",
			"enrolledcourses": []map[string]any{}, "roles": roles})
	}
	return out
}

// actionEvents answers core_calendar_get_action_events_by_timesort as
// Moodle's event vault does (calendar/classes/local/api.php and
// event_vault.php, the same in 4.5 and 5.3): limitnum must be 1 to 50
// (default 20); the events whose timesort (a seeded event without one
// sorts by its timestart) lies in timesortfrom..timesortto (both
// inclusive, no upper bound without timesortto), sorted by timesort then
// id, at most limitnum of them; with aftereventid (an event of the list),
// only those after it: a later timesort, or the same timesort and a
// higher id. firstid and
// lastid name the first and the last event (null without events). Every
// event carries its timesort.
func (f *Fake) actionEvents(form url.Values) any {
	num := func(k string, def int64) int64 {
		if !form.Has(k) {
			return def
		}
		n, _ := strconv.ParseInt(form.Get(k), 10, 64)
		return n
	}
	limit := num("limitnum", 20)
	if limit < 1 || limit > 50 {
		return map[string]any{"exception": "moodle_exception", "errorcode": "Limit must be between 1 and 50 (inclusive)",
			"message": "error/Limit must be between 1 and 50 (inclusive)"}
	}
	from, to := num("timesortfrom", 0), num("timesortto", -1)
	sortOf := func(e map[string]any) int64 {
		if v, ok := e["timesort"]; ok {
			return toInt(v)
		}
		return toInt(e["timestart"])
	}
	evs := make([]map[string]any, 0, len(f.ActionEvents))
	for _, e := range f.ActionEvents {
		e = maps.Clone(e)
		e["timesort"] = sortOf(e)
		evs = append(evs, e)
	}
	slices.SortStableFunc(evs, func(a, b map[string]any) int {
		if c := toInt(a["timesort"]) - toInt(b["timesort"]); c != 0 {
			return int(max(min(c, 1), -1))
		}
		return int(max(min(toInt(a["id"])-toInt(b["id"]), 1), -1))
	})
	var after map[string]any
	if id := num("aftereventid", 0); id > 0 {
		if i := slices.IndexFunc(evs, func(e map[string]any) bool { return toInt(e["id"]) == id }); i >= 0 {
			after = evs[i]
		}
	}
	out := []map[string]any{}
	for _, e := range evs {
		ts, id := toInt(e["timesort"]), toInt(e["id"])
		switch {
		case ts < from, to >= 0 && ts > to:
			continue
		case after != nil && toInt(after["timesort"]) >= from && !afterEvent(ts, id, after):
			continue
		}
		if int64(len(out)) == limit {
			break
		}
		out = append(out, e)
	}
	ans := map[string]any{"events": out, "firstid": nil, "lastid": nil}
	if len(out) > 0 {
		ans["firstid"], ans["lastid"] = out[0]["id"], out[len(out)-1]["id"]
	}
	return ans
}

// afterEvent tells whether an event (timesort ts, id) comes after the
// event after: a later timesort, or the same and a higher id.
func afterEvent(ts, id int64, after map[string]any) bool {
	ats := toInt(after["timesort"])
	return ts > ats || (ts == ats && id > toInt(after["id"]))
}

// addedPost answers mod_forum_add_discussion_post as Moodle does: the
// new post id, warnings, the post as the forum's post exporter sends it
// (mod/forum/classes/local/exporters/post.php and author.php, 4.5 and
// 5.3) and the two success messages.
func (f *Fake) addedPost(form url.Values) any {
	parent, _ := strconv.ParseInt(form.Get("postid"), 10, 64)
	var discussion int64
	for d, p := range f.Posts {
		posts, _ := p["posts"].([]map[string]any)
		if slices.ContainsFunc(posts, func(x map[string]any) bool { return toInt(x["id"]) == parent }) {
			discussion = d
		}
	}
	const id = 9001
	site := f.URL()
	post := map[string]any{
		"id": id, "subject": form.Get("subject"), "replysubject": "Re: " + form.Get("subject"), "label": "",
		"message": form.Get("message"), "messageformat": 1,
		"author": map[string]any{"id": UserID, "fullname": "Sam Student", "isdeleted": false, "groups": []any{},
			"urls": map[string]any{"profile": site + "/user/view.php?id=42", "profileimage": site + "/pix/u/f1.png"}},
		"discussionid": discussion, "hasparent": true, "parentid": parent, "timecreated": Now, "timemodified": Now,
		"unread": nil, "isdeleted": false, "isprivatereply": false, "haswordcount": false, "wordcount": nil, "charcount": nil,
		"capabilities": map[string]any{"view": true, "edit": true, "delete": true, "split": false, "reply": true,
			"selfenrol": false, "export": false, "controlreadstatus": false, "canreplyprivately": false},
		"urls": map[string]any{"view": site + "/mod/forum/discuss.php?d=" + strconv.FormatInt(discussion, 10) + "#p9001",
			"viewisolated": site + "/mod/forum/discuss.php?d=" + strconv.FormatInt(discussion, 10) + "&parent=9001",
			"viewparent":   nil, "edit": site + "/mod/forum/post.php?edit=9001", "delete": site + "/mod/forum/post.php?delete=9001",
			"split": nil, "reply": site + "/mod/forum/post.php?reply=9001", "export": nil, "markasread": nil,
			"markasunread": nil, "discuss": site + "/mod/forum/discuss.php?d=" + strconv.FormatInt(discussion, 10)},
		"attachments": []any{}, "messageinlinefiles": []any{}, "tags": []any{},
		"html": map[string]any{"rating": nil, "taglist": nil, "authorsubheading": "<div>by Sam Student</div>"},
	}
	return map[string]any{"postid": id, "warnings": []any{}, "post": post, "messages": []map[string]any{
		{"type": "success", "message": "Your post was successfully added."},
		{"type": "success", "message": "You have 30 mins to edit it if you want to make any changes."},
	}}
}

// page is rows from the from-th on, at most limit of them (0: all).
func page(rows []map[string]any, from, limit int) []map[string]any {
	rows = rows[min(max(from, 0), len(rows)):]
	if limit > 0 && limit < len(rows) {
		rows = rows[:limit]
	}
	return rows
}

// assignParticipants answers mod_assign_list_participants: the members of
// group (0: all), a page of them (skip, limit 0: all), with the group
// named only for a team submission assignment.
func (f *Fake) assignParticipants(ps []map[string]any, assignID, group int64, skip, limit int) []map[string]any {
	team := false
	for _, as := range f.Assignments {
		for _, a := range as {
			if toInt(a["id"]) == assignID {
				team = toInt(a["teamsubmission"]) == 1
			}
		}
	}
	var in []map[string]any
	for _, p := range ps {
		if group > 0 && toInt(p["groupid"]) != group {
			continue
		}
		p = maps.Clone(p)
		if !team {
			delete(p, "groupid")
			delete(p, "groupname")
		}
		in = append(in, p)
	}
	return page(nonNil(in), skip, limit)
}

// visible is a course's visibility as the course list sends it
// (FnUsersCourses): the seeded value, else 1. A seed without one that hides the course
// from the dashboard (hidden true) is taken as hidden from students too:
// the seeds that predate the field meant a course the user may not enter.
func visible(c map[string]any) int64 {
	switch v := c["visible"].(type) {
	case nil:
		if c["hidden"] == true {
			return 0
		}
		return 1
	case bool:
		if v {
			return 1
		}
		return 0
	}
	return toInt(c["visible"])
}

// seesHidden tells whether a role holds moodle/course:viewhiddencourses
// in Moodle's default archetypes: the teacher roles, the manager and the
// course creator.
func seesHidden(role string) bool {
	switch role {
	case "teacher", "editingteacher", "manager", "coursecreator":
		return true
	}
	return false
}

// usersByField answers core_user_get_users_by_field for the field id:
// the user's own profile (user_description, user/externallib.php); other
// users are not found (the fake has nobody else to show).
func (f *Fake) usersByField(form url.Values) any {
	if form.Get("field") != "id" {
		return map[string]any{"exception": "coding_exception", "errorcode": "codingerror",
			"message": "Coding error detected, it must be fixed by a programmer: invalid field parameter"}
	}
	out := []map[string]any{}
	for i := 0; ; i++ {
		v := form.Get("values[" + strconv.Itoa(i) + "]")
		if v == "" {
			break
		}
		if n, _ := strconv.ParseInt(v, 10, 64); n != UserID {
			continue
		}
		u := map[string]any{"id": UserID, "fullname": "Sam Student", "email": "sam@example.org", "lang": "en",
			"profileimageurl": "https://moodle.invalid/pix/u/f1.png", "profileimageurlsmall": "https://moodle.invalid/pix/u/f2.png"}
		if f.Zone.User != "" && !f.Zone.UserHidden {
			u["timezone"] = f.Zone.User
		}
		out = append(out, u)
	}
	return out
}

// oldAttemptStates is what the deprecated mod_quiz_get_user_attempts
// makes of the states 5.0 added, for backward compatibility: a submitted
// attempt (waiting for grading) reads finished and a pre-created one
// (not started) in progress. 4.5 has neither state.
func oldAttemptStates(rows []map[string]any) []map[string]any {
	for _, r := range rows {
		switch r["state"] {
		case "submitted":
			r["state"] = "finished"
		case "notstarted":
			r["state"] = "inprogress"
		}
	}
	return rows
}

// oneModule is get_contents with the cmid option.
func oneModule(sections []map[string]any, cmid int64) []map[string]any {
	// Moodle answers every section with its summary; only the module's
	// own section keeps a module (core_course_get_contents, cmid option,
	// 4.5 and 5.3).
	out := make([]map[string]any, 0, len(sections))
	for _, s := range sections {
		one := maps.Clone(s)
		kept := []map[string]any{}
		mods, _ := s["modules"].([]map[string]any)
		for _, m := range mods {
			if toInt(m["id"]) == cmid {
				kept = append(kept, m)
			}
		}
		one["modules"] = kept
		out = append(out, one)
	}
	return out
}

// withIDs copies rows and sets the ids Moodle names them by (key, value
// pairs), keeping an id a test set itself.
func withIDs(rows []map[string]any, kv ...any) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		c := maps.Clone(r)
		for i := 0; i+1 < len(kv); i += 2 {
			k, _ := kv[i].(string)
			if _, set := c[k]; !set {
				c[k] = kv[i+1]
			}
		}
		out = append(out, c)
	}
	return out
}

// withStatusIDs copies a submission status and names the assignment and
// the user in it, as Moodle does: the submission and the grade carry
// both (a team submission only the assignment).
func withStatusIDs(st map[string]any, assignID int64) map[string]any {
	out := maps.Clone(st)
	if la, ok := st["lastattempt"].(map[string]any); ok {
		la = maps.Clone(la)
		if sub, ok := la["submission"].(map[string]any); ok {
			la["submission"] = withIDs([]map[string]any{sub}, "assignment", assignID, "userid", UserID)[0]
		}
		if team, ok := la["teamsubmission"].(map[string]any); ok {
			la["teamsubmission"] = withIDs([]map[string]any{team}, "assignment", assignID, "userid", 0)[0]
		}
		out["lastattempt"] = la
	}
	if fb, ok := st["feedback"].(map[string]any); ok {
		fb = maps.Clone(fb)
		grade, _ := fb["grade"].(map[string]any)
		if grade == nil {
			grade = map[string]any{}
		}
		fb["grade"] = withIDs([]map[string]any{grade}, "assignment", assignID, "userid", UserID)[0]
		out["feedback"] = fb
	}
	return out
}

// fields53 are the answer fields 5.3 declares beyond 4.5 that the fake
// sends (Moodle's source at v5.3.2; docs/moodle-versions.md): moodlemcp
// reads only a quiz's duedate, the others are there so the code is
// tested against them. 4.5 never sends them, also when a test seeded
// one. Left out: a module's forced lang (only when set), a course
// module's standard fields (get_course_module), the site secret (only
// for administrators) and the feedback per marker (only with marking
// allocation).
var fields53 = map[string][]string{
	"core_webservice_get_site_info":    {"usercanchangeconfig", "usercanviewconfig"},
	"core_course_get_contents":         {"candisplay"},
	"core_enrol_get_enrolled_users":    {"initials"}, //nolint:misspell // British on purpose: Moodle function name
	"mod_forum_get_forum_discussions":  {"userinitials", "usermodifiedinitials"},
	"mod_forum_get_forums_by_courses":  {"showimmediately"},
	"mod_quiz_get_quizzes_by_courses":  {"duedate", "precreateattempts"},
	"gradereport_user_get_grade_items": {"parentcategoryid"},
	"mod_quiz_get_user_best_grade":     {"feedback"},
}

// forLine gives an answer the fields of the fake's line (fields53): 5.3
// adds them (a value a test seeded stays), 4.5 drops them. The seeded
// data is not changed; an exception passes as it is.
func (f *Fake) forLine(fn string, ans any) any {
	names, ok := fields53[fn]
	if !ok {
		return ans
	}
	if m, isMap := ans.(map[string]any); isMap && m["exception"] != nil {
		return ans
	}
	is53 := f.Line.Name != Line45.Name
	// set gives one row the fields, from its own values where 5.3 does.
	set := func(row map[string]any) map[string]any {
		c := maps.Clone(row)
		for _, k := range names {
			if !is53 {
				delete(c, k)
				continue
			}
			if _, seeded := c[k]; seeded {
				continue
			}
			if v := value53(k, c); v != nil {
				c[k] = v
			}
		}
		return c
	}
	rows := func(v any) []map[string]any {
		list, _ := v.([]map[string]any)
		out := make([]map[string]any, 0, len(list))
		for _, r := range list {
			out = append(out, set(r))
		}
		return out
	}
	switch fn {
	case "core_course_get_contents":
		secs, _ := ans.([]map[string]any)
		out := make([]map[string]any, 0, len(secs))
		for _, sec := range secs {
			c := maps.Clone(sec)
			c["modules"] = rows(sec["modules"])
			out = append(out, c)
		}
		return out
	case "core_enrol_get_enrolled_users", "mod_forum_get_forums_by_courses": //nolint:misspell // British on purpose: Moodle function name
		return rows(ans)
	case "gradereport_user_get_grade_items":
		m, _ := ans.(map[string]any)
		m = maps.Clone(m)
		var ugs []map[string]any
		list, _ := m["usergrades"].([]map[string]any)
		for _, ug := range list {
			ug = maps.Clone(ug)
			ug["gradeitems"] = rows(ug["gradeitems"])
			ugs = append(ugs, ug)
		}
		m["usergrades"] = nonNil(ugs)
		return m
	case "core_webservice_get_site_info", "mod_quiz_get_user_best_grade":
		m, _ := ans.(map[string]any)
		if fn == "mod_quiz_get_user_best_grade" && m["hasgrade"] != true {
			return m // feedback comes with a grade only
		}
		return set(m)
	}
	// An answer with one list: discussions or quizzes.
	m, _ := ans.(map[string]any)
	m = maps.Clone(m)
	for _, k := range []string{"discussions", "quizzes"} {
		if _, has := m[k]; has {
			m[k] = rows(m[k])
		}
	}
	return m
}

// value53 is what 5.3 sends for a field of fields53 in row.
func value53(k string, row map[string]any) any {
	switch k {
	case "candisplay":
		return true
	case "initials":
		return initials(row["fullname"])
	case "userinitials":
		return initials(row["userfullname"])
	case "usermodifiedinitials":
		return initials(cmpOr(row["usermodifiedfullname"], row["userfullname"]))
	case "parentcategoryid":
		if row["itemtype"] == "course" {
			return nil // the course total has no parent category
		}
		return 1
	case "feedback":
		return map[string]any{"feedbacktext": "Well done", "feedbackformat": 1}
	case "showimmediately", "usercanchangeconfig", "usercanviewconfig":
		return false
	}
	return 0 // duedate (none), precreateattempts (off)
}

func cmpOr(a, b any) any {
	if s, _ := a.(string); s != "" {
		return a
	}
	return b
}

// initials are the first letters of the first and the last name, as
// core_user::get_initials makes them.
func initials(v any) string {
	words := strings.Fields(fmt.Sprint(v))
	if len(words) == 0 {
		return ""
	}
	first, last := []rune(words[0]), []rune(words[len(words)-1])
	if len(words) == 1 {
		return string(first[:1])
	}
	return string(first[:1]) + string(last[:1])
}
