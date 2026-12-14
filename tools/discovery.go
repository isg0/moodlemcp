// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// catalog describes the functions the curated tools use and a few others
// the generic call is often asked for: what they return and their main
// arguments (Moodle 4.5, moodle_mobile_app).
var catalog = map[string]struct{ summary, args string }{
	moodle.SiteInfoFunction:        {"the site, the user and the functions the token may call", "none"},
	moodle.FnUsersCourses:          {"the courses a user is enrolled in", "userid"},
	moodle.FnContents:              {"sections and activities of a course with files", "courseid; options[]: excludecontents, cmid, modname, modid"},
	moodle.FnCourseModule:          {"one activity: course, name, type, completion mode", "cmid"},
	moodle.FnModuleByInstance:      {"one activity by type and instance id", "module (assign, quiz, ...), instance"},
	moodle.FnAssignments:           {"assignments of courses with dates and instructions", "courseids[], capabilities[] (mod/assign:grade: only courses the user grades in)"},
	moodle.FnSubmissionStatus:      {"the user's submission, grading status and feedback of an assignment; a grading summary for teachers", "assignid, userid, groupid"},
	moodle.FnGradeItems:            {"the user's grade items of a course with average and rank", "courseid, userid"},
	moodle.FnCourseGrades:          {"the user's final grade per course", "userid"},
	moodle.FnCalendarEvents:        {"calendar events of courses in a window", "events[courseids][], options[timestart], options[timeend], options[userevents], options[siteevents]"},
	moodle.FnActionEvents:          {"the user's timeline of things to do", "timesortfrom, timesortto, limitnum"},
	moodle.FnForums:                {"forums of courses", "courseids[]"},
	moodle.FnDiscussions:           {"a page of a forum's discussions", "forumid, page, perpage, sortorder"},
	moodle.FnPosts:                 {"the posts of a discussion", "discussionid, sortby, sortdirection"},
	moodle.FnParticipants:          {"course participants (only through moodle_course_participants)", "courseid, options[]"},
	moodle.FnQuizzes:               {"quizzes of courses", "courseids[]"},
	moodle.FnQuizBestGrade:         {"the user's best grade of a quiz", "quizid"},
	moodle.FnPages:                 {"page activities with their content", "courseids[]"},
	moodle.FnResources:             {"file activities", "courseids[]"},
	moodle.FnURLs:                  {"link activities", "courseids[]"},
	moodle.FnFolders:               {"folder activities", "courseids[]"},
	moodle.FnUserGroups:            {"the user's own groups in a course", "courseid, userid"},
	moodle.FnCourseProfiles:        {"profiles with roles in a course; the tools ask only for the user's own role", "userlist[0][userid], userlist[0][courseid]"},
	moodle.FnBBB:                   {"BigBlueButton rooms of courses", "courseids[]"},
	moodle.FnBBBRecordings:         {"recordings of a BigBlueButton room", "bigbluebuttonbnid"},
	moodle.FnCompletionStatuses:    {"completion state of every activity of a course", "courseid, userid"},
	moodle.FnCompletionManually:    {"marks an activity done or not done (write)", "cmid, completed"},
	moodle.FnSaveSubmission:        {"saves the user's assignment submission (write)", "assignmentid, plugindata[onlinetext_editor][text|format|itemid]"},
	moodle.FnSubmitForGrading:      {"hands the submission in for grading (write)", "assignmentid, acceptsubmissionstatement"},
	moodle.FnAddPost:               {"replies to a forum post (write)", "postid, subject, message"},
	moodle.FnAddDiscussion:         {"starts a forum discussion (write)", "forumid, subject, message"},
	moodle.FnUpdatesSince:          {"what changed in a course since a time", "courseid, since, filter[]"},
	moodle.FnQuizAttempts:          {"the user's attempts of a quiz", "quizid, status (finished, unfinished, all)"},
	moodle.FnQuizAttemptsOld:       {"the user's attempts of a quiz (deprecated name)", "quizid, status"},
	moodle.FnListParticipants:      {"an assignment's participants with submission state (teachers; only through moodle_assignment_submissions)", "assignid, groupid, filter"},
	"core_course_get_categories":   {"course categories", "criteria[][key|value]"},
	"core_block_get_course_blocks": {"a course's blocks", "courseid, returncontents"},
}

// usedBy maps each function to the tools that call it.
func (r *Registry) usedBy(function string) []string {
	var out []string
	for _, t := range r.tools {
		if slices.Contains(t.Functions, function) {
			out = append(out, t.Name)
		}
	}
	return out
}

// moodle_list_functions

type listFunctionsIn struct {
	Filter string `json:"filter,omitempty"`
	Access string `json:"access,omitempty"`
}

func (k *kit) listFunctionsTool() *Tool {
	return &Tool{
		Name: ToolListFunctions, Title: "Moodle site, user and functions", Group: GroupDiscovery,
		Description: "The Moodle site (name, address, release, language, whether moodlemcp supports that release), the " +
			"signed-in user (name, user id), how many " +
			"web service functions the token may call and whether batching is on; then those functions, each marked " +
			"read (the generic moodle_call_readonly may run it), write (a confirmed write tool may run it) or denied, " +
			"with the reason. filter matches part of the name and access picks one kind; the site part always comes.",
		InputSchema: obj(map[string]any{
			"filter": strProp("part of the function name, such as forum or grade", 0, 100),
			"access": map[string]any{"type": "string", "enum": []string{"all", "read", "write", "denied"}, "description": "only this access (default all)"},
		}),
		Annotations: readAnn, Functions: []string{moodle.SiteInfoFunction},
		Handler: func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
			var in listFunctionsIn
			if err := decodeArgs(r.Args, &in); err != nil {
				return nil, err
			}
			c, err := k.open(ctx, s, p, moodle.SiteInfoFunction)
			if err != nil {
				return nil, err
			}
			filter := strings.ToLower(strings.TrimSpace(in.Filter))
			counts := map[string]int{}
			list := []map[string]any{}
			for _, f := range c.ws.Info.Functions {
				a := moodle.Classify(f.Name)
				counts[string(a)]++
				if filter != "" && !strings.Contains(f.Name, filter) {
					continue
				}
				if in.Access != "" && in.Access != "all" && in.Access != string(a) {
					continue
				}
				item := map[string]any{"name": f.Name, "access": a}
				if why := moodle.DeniedReason(f.Name); why != "" {
					item["reason"] = why
				}
				list = append(list, item)
			}
			slices.SortFunc(list, func(a, b map[string]any) int { return strings.Compare(a["name"].(string), b["name"].(string)) })
			i := c.ws.Info
			return c.result(map[string]any{
				"site": i.SiteName, "siteUrl": i.SiteURL, "release": i.Release, "version": i.Version, "lang": i.Lang,
				"support":  moodle.SupportText(i.Release),
				"user":     map[string]any{"id": i.UserID, "username": i.Username, "fullName": i.FullName},
				"callable": len(i.Functions), "batching": c.ws.Batching(),
				"functions": list, "count": len(list), "totals": counts, "stored": false,
			}), nil
		},
	}
}

// moodle_describe_function

type describeIn struct {
	Function string `json:"function"`
}

func (k *kit) describeTool() *Tool {
	t := &Tool{
		Name: ToolDescribe, Title: "Describe a Moodle function", Group: GroupDiscovery,
		Description: "What is known about one web service function: whether the site offers it to the token, its " +
			"version, how this server treats it (read, write or denied, and why), what it returns, its main arguments " +
			"and which tools use it.",
		InputSchema: obj(map[string]any{"function": map[string]any{"type": "string", "pattern": "^[a-z0-9_]{3,100}$",
			"description": "web service function name"}}, "function"),
		Annotations: readAnn, Functions: []string{moodle.SiteInfoFunction},
	}
	t.Handler = func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
		var in describeIn
		if err := decodeArgs(r.Args, &in); err != nil {
			return nil, err
		}
		fn := strings.TrimSpace(in.Function)
		c, err := k.open(ctx, s, p, moodle.SiteInfoFunction)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"function": fn, "offered": false, "access": moodle.Classify(fn), "stored": false}
		for _, f := range c.ws.Info.Functions {
			if f.Name == fn {
				out["offered"], out["version"] = true, f.Version
			}
		}
		if why := moodle.DeniedReason(fn); why != "" {
			out["reason"] = why
		}
		if d, ok := moodle.WriteDescription(fn); ok {
			out["writes"] = d
		}
		if e, ok := catalog[fn]; ok {
			out["returns"], out["arguments"] = e.summary, e.args
		}
		if used := k.reg.usedBy(fn); len(used) > 0 {
			out["usedBy"] = used
		}
		return c.result(out), nil
	}
	return t
}

// moodle_call_readonly

type callIn struct {
	Function  string         `json:"function"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

func (k *kit) callReadOnlyTool() *Tool {
	return &Tool{
		Name: ToolCallReadOnly, Title: "Call a read-only Moodle function", Group: GroupDiscovery,
		Description: "Call one allowlisted read-only Moodle web service function (core_*_get_*, mod_*_get_*, " +
			"gradereport_*, core_calendar_get_*) with JSON arguments, for example gradereport_user_get_grades_table " +
			"{courseid: 12} or core_completion_get_activities_completion_status {courseid: 12, userid: <your id>}. " +
			"moodle_list_functions shows what is allowed and your user id. Write, administration, messaging and " +
			"user lookup functions are refused before Moodle is asked, and so is any user id argument other than " +
			"your own user id (0 and null too); a missing user id of the grade report is filled with yours. Answers lose tokens, e-mail addresses, profile pictures and other people's user ids; " +
			"names and what else Moodle shows you stay. Answers above the output cap are cut.",
		InputSchema: obj(map[string]any{
			"function":  map[string]any{"type": "string", "description": "web service function name", "pattern": "^[a-z0-9_]{3,100}$"},
			"arguments": map[string]any{"type": "object", "description": "the function's parameters as JSON (lists and objects allowed)"},
		}, "function"),
		Annotations: readAnn,
		Handler: func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
			var in callIn
			if err := decodeArgs(r.Args, &in); err != nil {
				return nil, err
			}
			fn := strings.TrimSpace(in.Function)
			// The allowlist check runs first: a refused function never
			// reaches Moodle.
			if err := moodle.CheckReadOnly(fn); err != nil {
				return nil, inputError(refusal(fn, err))
			}
			params, err := moodle.FormParams(in.Arguments)
			if err != nil {
				return nil, inputError(err.Error())
			}
			for name := range params {
				if moodle.TokenParam(name) {
					return nil, inputError("arguments must not carry a token or steer the web service call")
				}
			}
			// The generic call opens without Only: it runs any function
			// the read-only allowlist passes (checked above).
			c, err := k.openUnrestricted(ctx, s, p)
			if err != nil {
				return nil, err
			}
			if nullUserArg(in.Arguments) {
				return &Result{Requests: c.ws.Requests}, errOwnUserOnly
			}
			if err := ownUserOnly(params, c.ws.Info.UserID); err != nil {
				return &Result{Requests: c.ws.Requests}, err
			}
			if name, ok := everyoneWhenAbsent[fn]; ok && len(params[name]) == 0 {
				params.Set(name, strconv.FormatInt(c.ws.Info.UserID, 10))
			}
			res, err := c.one(moodle.Req{Function: fn, Params: params})
			if err != nil {
				return &Result{Requests: c.ws.Requests}, err
			}
			// A huge answer is refused before it is decoded and
			// redacted: cleaning megabytes to show a few kilobytes costs
			// more than the call is worth.
			if len(res.Raw) > maxCallRawBytes {
				return &Result{Requests: c.ws.Requests}, errCallTooLarge
			}
			clean, err := moodle.Redact(res.Raw, c.ws.Token())
			if err == nil {
				clean, err = stripPeople(clean, c.ws.Info.UserID)
			}
			if err != nil {
				return &Result{Requests: c.ws.Requests}, &moodle.Error{Msg: "Moodle sent an unreadable answer to " + fn}
			}
			out := map[string]any{"function": fn, "bytes": len(clean), "stored": false}
			if len(clean) > maxCallBytes {
				out["truncated"] = true
				out["text"] = moodle.Clip(string(clean), maxCallBytes/2)
			} else {
				out["result"] = clean
			}
			return c.result(out), nil
		},
	}
}

// everyoneWhenAbsent are the allowlisted read functions whose user id
// parameter, when absent or 0, means every user the caller may see: a
// teacher's token would read every student's grades. The generic call
// sends the caller's own id when the argument is missing (and refuses 0
// and null, see ownUserOnly and nullUserArg).
//
// Read in Moodle's source (v4.5.17 and v5.3.2) for every function of the
// read-only allowlist: grade/report/user/classes/external/user.php
// declares userid VALUE_DEFAULT 0 ("Return grades only for this user
// (optional)") and get_report_data reads 0 as every user. The other
// allowlisted functions with a user id read a missing or 0 id as the
// caller (core_course_get_recent_courses, core_group_get_course_user_groups,
// gradereport_overview_get_course_grades, mod_assign_get_submission_status,
// mod_quiz_get_user_attempts, mod_quiz_get_user_quiz_attempts,
// mod_quiz_get_user_best_grade) or require it (core_enrol_get_users_courses,
// core_completion_get_*); they are sent as asked.
// core_calendar_get_action_events_by_timesort is left alone on purpose:
// it reads a missing id as the caller and refuses any given id, the
// caller's own included, without moodle/calendar:manageentries (a strict
// comparison with $USER->id).
var everyoneWhenAbsent = map[string]string{
	"gradereport_user_get_grade_items":  "userid",
	"gradereport_user_get_grades_table": "userid",
}

// errOwnUserOnly refuses a user id argument other than the caller's own.
var errOwnUserOnly = inputError("arguments may name only your own user id (see moodle_list_functions); use the teach tools for other people")

// ownUserOnly refuses a user id argument (userid, userids[], useridto,
// any case, at any depth) other than the caller's own, 0 and empty
// included: a teacher's token could read other people's data through the
// generic call; the curated teach tools show them only as names.
func ownUserOnly(params url.Values, own int64) error {
	me := strconv.FormatInt(own, 10)
	for name, values := range params {
		if !userParam(name) {
			continue
		}
		for _, v := range values {
			if strings.TrimSpace(v) != me {
				return errOwnUserOnly
			}
		}
	}
	return nil
}

// nullUserArg tells whether a user id argument (at any depth, in a list
// too) is null: FormParams drops nulls, so Moodle would read the
// parameter as missing, which is every user for the grade report.
func nullUserArg(args map[string]any) bool {
	var walk func(name string, v any) bool
	walk = func(name string, v any) bool {
		switch t := v.(type) {
		case nil:
			return userParam(name)
		case map[string]any:
			for k, e := range t {
				if walk(k, e) {
					return true
				}
			}
		case []any:
			for _, e := range t {
				if walk(name, e) {
					return true
				}
			}
		}
		return false
	}
	return walk("", args)
}

// userParam tells whether a form parameter (a[0][b]) names a user id.
func userParam(name string) bool {
	for part := range strings.SplitSeq(strings.ReplaceAll(name, "]", ""), "[") {
		if strings.HasPrefix(strings.ToLower(part), "userid") {
			return true
		}
	}
	return false
}

// personKeys mark an object as a person (an author, a participant).
var personKeys = []string{"fullname", "firstname", "lastname", "username", "email", "profileimageurl", "profileimageurlsmall"}

// reProfileLink finds a link to a user's profile page and its user id
// (user/view.php?id=7, user/profile.php?course=2&amp;id=7).
var reProfileLink = regexp.MustCompile(`user/(?:view|profile)\.php\?(?:[^\s"'<>]*?(?:&|&amp;))?id=(\d+)`)

// otherProfile tells whether s links the profile of a user other than me.
func otherProfile(s, me string) bool {
	for _, m := range reProfileLink.FindAllStringSubmatch(s, -1) {
		if m[1] != me {
			return true
		}
	}
	return false
}

// stripPeople removes from a generic answer: e-mail addresses and
// profile pictures everywhere (keys with email, profileimage or
// pictureurl, such as userpictureurl), other people's user ids (userid*
// and usermodified keys anywhere, id keys of person objects), the urls
// object of a person (profile page and picture), and any field whose key
// or text links another user's profile page (user/view.php?id=N,
// user/profile.php?id=N). Names stay: Moodle shows them to the user too.
func stripPeople(raw json.RawMessage, own int64) (json.RawMessage, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	me := strconv.FormatInt(own, 10)
	notMe := func(e any) bool { n, ok := e.(json.Number); return !ok || n.String() != me }
	var walk func(any) any
	walk = func(x any) any {
		switch t := x.(type) {
		case []any:
			out := t[:0]
			for _, e := range t {
				if s, ok := e.(string); ok && otherProfile(s, me) {
					continue
				}
				out = append(out, walk(e))
			}
			return out
		case map[string]any:
			person := slices.ContainsFunc(personKeys, func(k string) bool { _, ok := t[k]; return ok })
			for k, e := range t {
				lk := strings.ToLower(k)
				switch {
				case lk == "email" || strings.Contains(lk, "profileimage") || strings.Contains(lk, "pictureurl"),
					person && lk == "urls", otherProfile(k, me):
					delete(t, k)
				case strings.HasPrefix(lk, "userid") || lk == "usermodified" || (person && lk == "id"):
					if notMe(e) {
						delete(t, k)
					}
				default:
					if s, ok := e.(string); ok && otherProfile(s, me) {
						delete(t, k)
						continue
					}
					t[k] = walk(e)
				}
			}
		}
		return x
	}
	v = walk(v)
	return marshalPlain(v)
}

// marshalPlain marshals without escaping <, > and & (answers are JSON for
// a model, not HTML).
func marshalPlain(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// refusal is the text of a generic call the allowlist refused: the
// allowlist's fixed reason for the function when it has one, never the
// name the caller sent.
func refusal(fn string, err error) string {
	msg := err.Error()
	if why := moodle.DeniedReason(fn); why != "" && !strings.Contains(msg, why) {
		msg += ": " + why
	}
	return msg + " (read-only get functions only; see moodle_list_functions)"
}

// maxCallBytes caps the generic call's answer before the registry's cap.
const maxCallBytes = 150_000

// maxCallRawBytes caps Moodle's raw answer to the generic call; a larger
// one is refused before it is decoded.
const maxCallRawBytes = 4 * maxCallBytes

// errCallTooLarge refuses a generic answer above maxCallRawBytes.
var errCallTooLarge = inputError("Moodle's answer is too large for the generic call; narrow the arguments (one course, fewer ids, a smaller page)")
