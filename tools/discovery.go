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
	"unicode/utf8"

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
	moodle.FnChoices:               {"choice activities of courses", "courseids[]"},
	moodle.FnChoiceOptions:         {"a choice's options with the user's answer", "choiceid"},
	moodle.FnGroupChoiceOptions:    {"a group choice's groups (only through moodle_choices)", "choicegroupid, userid"},
	moodle.FnSubmitChoice:          {"answers a choice (write)", "choiceid, responses[]"},
	moodle.FnSubmitGroupChoice:     {"joins a group of a group choice (write)", "choicegroupid, data[][name|value]"},
	moodle.FnGlossaryEntries:       {"a glossary's entries", "id, letter (ALL), from, limit"},
	moodle.FnSubwikis:              {"a wiki's sets of pages (all, per group or per user)", "wikiid"},
	moodle.FnWikiPages:             {"a wiki's pages with their contents", "wikiid, groupid (-1: the current group), userid"},
	moodle.FnQuizReview:            {"the review of the user's finished quiz attempt (only through moodle_quiz_review)", "attemptid, page"},
	moodle.FnListParticipants:      {"an assignment's participants with submission state (teachers; only through moodle_assignment_submissions)", "assignid, groupid, filter"},
	"core_course_get_categories":   {"course categories", "criteria[][key|value]"},
	"core_block_get_course_blocks": {"a course's blocks", "courseid, returncontents"},
}

// usedBy maps each function to the tools that call it.
func (r *Registry) usedBy(function string) []string {
	var out []string
	for _, t := range r.all() {
		if slices.Contains(t.Functions, function) {
			out = append(out, t.Name)
		}
	}
	return out
}

// accessCuratedOnly is the access text of a read function when the
// caller's policy does not allow the generic call: only the curated tools
// may run it.
const accessCuratedOnly = "read (curated tools only)"

// accessCurated is the access of a function the generic call may not run
// but a curated tool (or the server itself) calls.
const accessCurated = "curated"

// zoneReason is why the server reads the zone functions itself.
const zoneReason = "the server reads it itself for the time zone (the site's zone setting, the user's own profile only); the generic call may not run it"

// curatedReason is why a denied function is still called, and by whom,
// or "" for a function no curated tool calls (and one that is not
// denied).
func (k *kit) curatedReason(fn string) string {
	if moodle.Classify(fn) != moodle.AccessDenied {
		return ""
	}
	switch {
	case fn == moodle.BatchFunction:
		return batchReason
	case slices.Contains(moodle.ZoneFunctions(), fn):
		return zoneReason
	}
	used := k.reg.usedBy(fn)
	if len(used) == 0 {
		return ""
	}
	return "only through " + strings.Join(used, ", ") + "; the generic call may not run it (" + moodle.DeniedReason(fn) + ")"
}

// access is a function's access and reason as the discovery tools show
// them: curated for a denied function a curated tool calls.
func (k *kit) access(fn string, p Policy) (access, reason string) {
	if why := k.curatedReason(fn); why != "" {
		return accessCurated, why
	}
	return k.accessText(moodle.Classify(fn), p), deniedReason(fn)
}

// accessText is how a function's access reads for the caller: a read
// function is accessCuratedOnly when the policy does not allow the
// generic call (toolAllowed).
func (k *kit) accessText(a moodle.Access, p Policy) string {
	if a == moodle.AccessRead {
		if t, ok := k.reg.lookup(ToolCallReadOnly); !ok || !toolAllowed(p, t.clone()) {
			return accessCuratedOnly
		}
	}
	return string(a)
}

// moodle_list_functions

// TokenSourceSession is an optional extension of a Session (or a Policy;
// see extension): a host that knows where the user's token came from (the
// standalone binary: MOODLE_TOKEN, a token file, the keyring) names it, and
// moodle_list_functions shows the name in its setup part. It never
// returns the token itself.
type TokenSourceSession interface {
	TokenSource() string
}

// writesText is the write mode in the setup part.
func writesText(on bool) string {
	if on {
		return "on: every write asks for confirmation"
	}
	return "off"
}

// setup is the setup part of moodle_list_functions: the user's time zone
// (read as the tools with times read it), the write mode, the number of
// tools the caller is offered and the token's source when the host names
// it.
func (k *kit) setup(c *call) map[string]any {
	offered, writes, local := 0, false, false
	for _, t := range k.reg.AllowedContext(c.ctx, c.p) {
		offered++
		writes = writes || t.Group == GroupWrite
		local = local || t.Name == ToolDownload
	}
	loc := c.location()
	out := map[string]any{"timezone": c.zone.name, "writes": writesText(writes), "tools": offered, "downloads": downloadsText(local)}
	if c.zone.name == "" {
		out["timezone"] = loc.String()
	}
	if c.zone.note != "" {
		out["timezoneNote"] = c.zone.note
	}
	if d := k.dataFolder(); d != "" {
		out["dataFolder"] = d
	}
	if ts, ok := extension[TokenSourceSession](c.p, c.s); ok {
		if src := strings.TrimSpace(ts.TokenSource()); src != "" {
			out["credentialSource"] = src // a key holding "token" would be dropped as a credential
		}
	}
	return out
}

// downloadsText says whether moodle_download is offered.
func downloadsText(on bool) string {
	if on {
		return "on: moodle_download saves course files into the data folder the user allowed, or into a folder the user approves"
	}
	return "off (over stdio only: the user approves a folder, or allows a data folder with --data-dir)"
}

type listFunctionsIn struct {
	Filter string `json:"filter,omitempty"`
	Access string `json:"access,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// usableFunctions are the functions the site offers that the caller can
// use: those the offered curated tools call (not the server's own
// batching, site and zone reads), and the other read functions when the
// generic call is offered. Both lists are sorted.
func (k *kit) usableFunctions(c *call) (curated, readOnly []string) {
	byTools, generic := map[string]bool{}, false
	for _, t := range k.reg.AllowedContext(c.ctx, c.p) {
		generic = generic || t.Name == ToolCallReadOnly
		if t.Group != GroupDiscovery {
			for _, f := range t.Functions {
				byTools[f] = true
			}
		}
	}
	own := append([]string{moodle.SiteInfoFunction, moodle.BatchFunction}, moodle.ZoneFunctions()...)
	for _, f := range c.ws.Info.Functions {
		switch {
		case byTools[f.Name] && !slices.Contains(own, f.Name):
			curated = append(curated, f.Name)
		case generic && moodle.Classify(f.Name) == moodle.AccessRead:
			readOnly = append(readOnly, f.Name)
		}
	}
	slices.Sort(curated)
	slices.Sort(readOnly)
	return nonNilList(curated), nonNilList(readOnly)
}

func (k *kit) listFunctionsTool() *Tool {
	return &Tool{
		Name: ToolListFunctions, Title: "Moodle site, user and functions", Group: GroupDiscovery,
		Description: "The Moodle site (name, address, release, whether moodlemcp supports it), the signed-in user (name, user id), " +
			"batching, the setup (time zone, writes on or off, tools offered, credentialSource; never the token), and counts of the " +
			"web service functions the token may call, with the names of those you can use: called by the curated tools, or read-only " +
			"for moodle_call_readonly. detail full, filter (part of the name) or access lists the functions, each marked read, write, " +
			"curated (only via the tools) or denied, with the reason.",
		InputSchema: obj(map[string]any{
			"filter": strProp("part of the function name, such as forum or grade", 0, 100),
			"access": map[string]any{"type": "string", "enum": []string{"all", "read", "write", "curated", "denied"}, "description": "only this access (default all)"},
			"detail": detailProp(),
		}),
		Annotations: readAnn, Functions: append([]string{moodle.SiteInfoFunction}, moodle.ZoneFunctions()...),
		Handler: func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
			var in listFunctionsIn
			if err := decodeArgs(r.Args, &in); err != nil {
				return nil, err
			}
			c, err := k.open(ctx, s, p, append([]string{moodle.SiteInfoFunction}, moodle.ZoneFunctions()...)...)
			if err != nil {
				return nil, err
			}
			c.hostZone()
			c.wantZone = !c.zone.done
			filter := strings.ToLower(strings.TrimSpace(in.Filter))
			counts := map[string]int{}
			list := []map[string]any{}
			for _, f := range c.ws.Info.Functions {
				a := moodle.Classify(f.Name)
				access, why := k.access(f.Name, p)
				if access == accessCurated {
					a = accessCurated
				}
				counts[string(a)]++
				if filter != "" && !strings.Contains(f.Name, filter) {
					continue
				}
				if in.Access != "" && in.Access != "all" && in.Access != string(a) {
					continue
				}
				item := map[string]any{"name": f.Name, "access": access}
				if why != "" {
					item["reason"] = why
				}
				list = append(list, item)
			}
			slices.SortFunc(list, func(a, b map[string]any) int { return strings.Compare(a["name"].(string), b["name"].(string)) })
			i := c.ws.Info
			out := map[string]any{
				"site": i.SiteName, "siteUrl": i.SiteURL, "release": i.Release, "version": i.Version, "lang": i.Lang,
				"support":  moodle.SupportText(i.Release),
				"user":     map[string]any{"id": i.UserID, "username": i.Username, "fullName": i.FullName},
				"callable": len(i.Functions), "batching": c.ws.Batching(),
				"byAccess": counts, "stored": false,
				"setup": k.setup(c),
			}
			if rep, _ := k.reg.DriftReport(c.ws.Base.String()); rep.Before != "" {
				out["update"] = map[string]any{"from": rep.Before, "firstSeen": rep.Since}
				if text := DriftText(rep, nil); text != "" {
					out["drift"] = text
				}
			}
			if wantsFull(in.Detail) || filter != "" || in.Access != "" && in.Access != "all" {
				out["functions"], out["count"] = list, len(list)
				return c.result(out), nil
			}
			// counts: the functions by how you can use them (byAccess: by
			// their access, which a function in detail full shows).
			byTools, readOnly := k.usableFunctions(c)
			out["counts"] = map[string]int{"total": len(i.Functions), "usedByTools": len(byTools), "callReadonly": len(readOnly),
				"other": len(i.Functions) - len(byTools) - len(readOnly)}
			out["usedByTools"], out["callReadonly"] = byTools, readOnly
			return c.result(out), nil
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
			"version, how this server treats it (read, write, curated or denied, and why), what it returns, its main arguments " +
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
		access, why := k.access(fn, p)
		out := map[string]any{"function": fn, "offered": false, "access": access, "stored": false}
		for _, f := range c.ws.Info.Functions {
			if f.Name == fn {
				out["offered"], out["version"] = true, f.Version
			}
		}
		if why != "" {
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
			"{courseid: 12}. " +
			"moodle_list_functions shows what is allowed and your user id. Write, administration, messaging and " +
			"user lookup functions are refused before Moodle is asked, and so is any user id argument other than " +
			"your own user id (0 and null too); a missing user id of the grade report is filled with yours. Answers lose tokens, meeting passcodes, e-mail fields and course members' addresses in text, profile pictures and other people's user ids; " +
			"names and what else Moodle shows you stay. Long answers are cut; curated tools answer shorter.",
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
			if nullUserArg(in.Arguments) {
				return nil, errOwnUserOnly
			}
			c, err := k.openUnrestricted(ctx, s, p)
			if err != nil {
				return nil, err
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
			c.touch(paramCourses(params)...)
			out, err := genericAnswer(fn, res.Raw, c.ws.Token(), c.ws.Info.UserID, k.reg.opts.MaxOutputBytes, c)
			if err != nil {
				return &Result{Requests: c.ws.Requests}, err
			}
			return c.result(out), nil
		},
	}
}

// reCourseParam is a course id parameter of a web service call:
// courseid, courseids[0], options[ids][0] is not one.
var reCourseParam = regexp.MustCompile(`^course(?:id|ids\[\d*\])$`)

// paramCourses are the course ids of a call's parameters.
func paramCourses(params url.Values) []int64 {
	var out []int64
	for name, vals := range params {
		if !reCourseParam.MatchString(strings.ToLower(name)) {
			continue
		}
		for _, v := range vals {
			if id, err := strconv.ParseInt(v, 10, 64); err == nil {
				out = append(out, id)
			}
		}
	}
	return out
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
// mod_quiz_get_user_best_grade) or require it (the enrolled-courses list
// and core_completion_get_*); they are sent as asked.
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

// personParents are keys whose object (or list of objects) is a person
// or a list of people: forum post authors, course contacts, participants.
// A key ending in "author" (firstpostauthor, latestpostauthor) counts too.
var personParents = map[string]bool{"author": true, "user": true, "users": true, "contacts": true,
	"participants": true, "members": true, "teachers": true}

// courseKeys mark an object as a course or an activity, never a person,
// whatever else it carries: course lists keep their ids.
var courseKeys = []string{"shortname", "category", "courseid"}

// otherUserKeys are keys that hold a user id anywhere in an answer, read
// in Moodle's source (v4.5.17, v5.3.2) of the allowlisted functions:
// userid* and usermodified everywhere, grader and
// submissiongroupmemberswhoneedtosubmit (mod_assign_get_submission_status),
// overrideby (core_completion_get_activities_completion_status),
// submissiongradeoverby, authorid (glossary entries), modifiedby,
// lastuserid and relateduserid. A value other than the caller's own id
// goes; a list keeps the caller's own id only.
var otherUserKeys = map[string]bool{"usermodified": true, "grader": true, "submissiongroupmemberswhoneedtosubmit": true,
	"overrideby": true, "submissiongradeoverby": true, "authorid": true, "modifiedby": true, "lastuserid": true,
	"relateduserid": true}

// userIDKey tells whether a key holds user ids (otherUserKeys, userid*).
func userIDKey(lk string) bool { return otherUserKeys[lk] || strings.HasPrefix(lk, "userid") }

// isPerson tells whether an object is a person: it has a profile picture
// (profileimageurl*) or a profile link (urls.profile), or it stands under
// a person key (personParents, *author); never an object with a course's
// keys (shortname, category, courseid).
func isPerson(t map[string]any, parent string) bool {
	if slices.ContainsFunc(courseKeys, func(k string) bool { _, ok := t[k]; return ok }) {
		return false
	}
	if personParents[parent] || strings.HasSuffix(parent, "author") {
		return true
	}
	for k := range t {
		if strings.HasPrefix(strings.ToLower(k), "profileimageurl") {
			return true
		}
	}
	urls, _ := t["urls"].(map[string]any)
	_, ok := urls["profile"]
	return ok
}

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

// stripPeople is stripPeopleValue on a JSON answer.
func stripPeople(raw json.RawMessage, own int64) (json.RawMessage, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return marshalPlain(stripPeopleValue(v, own, func(string) {}))
}

// stripPeopleValue removes from a decoded generic answer (numbers as
// json.Number): e-mail address fields and profile pictures everywhere
// (keys with email, profileimage or pictureurl, such as userpictureurl;
// person gets each address, whose copies in text contacts.go removes),
// other
// people's user ids (userIDKey anywhere, the id of a person object, see
// isPerson), the urls object of a person (profile page and picture), and
// any field whose key or text links another user's profile page
// (user/view.php?id=N, user/profile.php?id=N). Names stay: Moodle shows
// them to the user too. Courses keep their ids.
func stripPeopleValue(v any, own int64, person func(addr string)) any {
	me := strconv.FormatInt(own, 10)
	isMe := func(e any) bool { n, ok := e.(json.Number); return ok && n.String() == me }
	var walk func(x any, parent string) any
	walk = func(x any, parent string) any {
		switch t := x.(type) {
		case []any:
			out := t[:0]
			for _, e := range t {
				if s, ok := e.(string); ok && otherProfile(s, me) {
					continue
				}
				out = append(out, walk(e, parent))
			}
			return out
		case map[string]any:
			isP := isPerson(t, parent)
			for k, e := range t {
				lk := strings.ToLower(k)
				switch {
				case lk == "email":
					if s, ok := e.(string); ok {
						person(s)
					}
					delete(t, k)
				case strings.Contains(lk, "profileimage") || strings.Contains(lk, "pictureurl"),
					isP && lk == "urls", otherProfile(k, me):
					delete(t, k)
				case userIDKey(lk) || (isP && lk == "id"):
					if l, ok := e.([]any); ok {
						t[k] = slices.DeleteFunc(l, func(x any) bool { return !isMe(x) })
					} else if !isMe(e) {
						delete(t, k)
					}
				default:
					if s, ok := e.(string); ok && otherProfile(s, me) {
						delete(t, k)
						continue
					}
					t[k] = walk(e, lk)
				}
			}
		}
		return x
	}
	return walk(v, "")
}

// reAddress finds an e-mail address in text (also after mailto:).
var reAddress = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)

// addressRemoved stands for an address taken out of a text.
const addressRemoved = "[e-mail removed]"

// credentialKeys counts the keys of a decoded answer that name a
// credential (moodle.Credential): Redact drops them, and the generic
// answer says how many went.
func credentialKeys(v any) int {
	n := 0
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if moodle.Credential(k) {
				n++
				continue
			}
			n += credentialKeys(e)
		}
	case []any:
		for _, e := range t {
			n += credentialKeys(e)
		}
	}
	return n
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

// batchReason is why the batch function is denied to callers: the
// server calls it itself.
const batchReason = "the server uses it itself for batching (several read calls in one request); it is not called directly"

// deniedReason is the allowlist's reason a function is denied ("" when
// it is not), except for the batch function, which the allowlist's area
// rule would call "never reached" although every batch goes through it.
func deniedReason(fn string) string {
	why := moodle.DeniedReason(fn)
	if why != "" && fn == moodle.BatchFunction {
		return batchReason
	}
	return why
}

// refusal is the text of a generic call the allowlist refused: the
// allowlist's fixed reason for the function when it has one, never the
// name the caller sent.
func refusal(fn string, err error) string {
	msg := err.Error()
	if why := deniedReason(fn); why != "" && !strings.Contains(msg, why) {
		msg += ": " + why
	}
	return msg + " (read-only get functions only; see moodle_list_functions)"
}

// maxCallRawBytes caps Moodle's raw answer to the generic call; a larger
// one is refused before it is decoded.
const maxCallRawBytes = 600_000

// callHeadroom is what the generic answer's own fields (function, bytes,
// truncated, omittedBytes, note, redactedKeys) take besides Moodle's
// answer, kept free below the output cap.
const callHeadroom = 1024

// genericAnswer is the generic call's answer of Moodle's raw answer to fn:
// decoded once, credential keys dropped and counted (redactedKeys),
// tokens redacted, other people removed (stripPeopleValue). An answer
// that does not fit the output cap (limit bytes) is cut to a text whose
// JSON form, escaping included, fits below it, with truncated: true,
// omittedBytes and a note.
func genericAnswer(fn string, raw json.RawMessage, token string, own int64, limit int, c *call) (map[string]any, error) {
	if len(raw) > maxCallRawBytes {
		// Cleaning megabytes to show a few kilobytes costs more than the
		// call is worth.
		return nil, errCallTooLarge
	}
	unreadable := &moodle.Error{Msg: "Moodle sent an unreadable answer to " + fn}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return nil, unreadable
	}
	dropped := credentialKeys(v)
	person, note := func(string) {}, ""
	if c != nil {
		person = c.notePerson
	}
	v = stripPeopleValue(moodle.RedactValue(v, token), own, person)
	if c != nil {
		v, note, _ = c.maskContacts(v)
	}
	clean, err := marshalPlain(v)
	if err != nil {
		return nil, unreadable
	}
	out := map[string]any{"function": fn, "bytes": len(clean), "stored": false}
	if note != "" {
		out["emailNote"] = note
	}
	if dropped > 0 {
		out["redactedKeys"] = dropped
	}
	budget := max(limit-callHeadroom, callHeadroom)
	if len(clean) <= budget {
		out["result"] = json.RawMessage(clean)
		return out, nil
	}
	text := clipJSONText(string(clean), budget)
	out["truncated"] = true
	out["text"] = text
	out["omittedBytes"] = len(clean) - len(text)
	out["note"] = "the answer is cut at the output cap; narrow the arguments (one course, fewer ids, a smaller page) for the rest"
	return out, nil
}

// clipJSONText cuts s at a rune boundary so that s as a JSON string
// (quotes, backslashes and control characters escaped, U+2028 and U+2029
// as \u escapes) takes at most n bytes.
func clipJSONText(s string, n int) string {
	size := 2 // the quotes
	for i, r := range s {
		w := utf8.RuneLen(r)
		switch {
		case r == '"' || r == '\\' || r == '\n' || r == '\r' || r == '\t':
			w = 2
		case r < 0x20 || r == 0x2028 || r == 0x2029 || r == utf8.RuneError:
			w = 6
		}
		if size+w > n {
			return s[:i]
		}
		size += w
	}
	return s
}

// errCallTooLarge refuses a generic answer above maxCallRawBytes.
var errCallTooLarge = inputError("Moodle's answer is too large for the generic call; narrow the arguments (one course, fewer ids, a smaller page)")
