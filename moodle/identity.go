// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// A batch answers by position: the n-th answer belongs to the n-th
// request only while Moodle reads the requests in the order they were
// sent. the host app once sent them out of order, and the submission status
// of one assignment showed up under another. So every answer is checked
// against the request it is taken for: its shape must be the function's,
// and where it names the entity (an assignment, course, course module,
// quiz or discussion id) that must be the one asked for. A batch with one
// answer that fails the check is not trusted: its answers that could not
// be confirmed are asked again one by one, and an answer that still names
// another entity is dropped with an error, never handed out.

// verdict is how an answer compares with its request.
type verdict int

const (
	// unchecked: nothing in the answer names the entity it is about.
	unchecked verdict = iota
	// matched: the answer names the entity asked for.
	matched
	// mismatched: the answer names another entity or has the shape of
	// another function's answer.
	mismatched
)

// CodeMismatch is the error code of an answer that belongs to another
// entity than the one asked for.
const CodeMismatch = "answermismatch"

func mismatchError(function string) error {
	return &Error{Msg: "Moodle's answer to " + function + " was about another item than the one asked for; it was left out",
		Code: CodeMismatch}
}

// signature is the key every answer of a function holds (Moodle requires
// it in the function's return structure); listAnswer marks a function
// that answers with a JSON list.
var signature = map[string]string{
	FnGradeItems:       "usergrades",
	FnCourseGrades:     "grades",
	FnQuizBestGrade:    "hasgrade",
	FnBBBRecordings:    "status",
	FnUserGroups:       "groups",
	FnQuizAttempts:     "attempts",
	FnQuizAttemptsOld:  "attempts",
	FnUpdatesSince:     "instances",
	FnDiscussions:      "discussions",
	FnPosts:            "posts",
	FnCalendarEvents:   "events",
	FnActionEvents:     "events",
	FnAssignments:      "courses",
	FnCourseModule:     "cm",
	FnModuleByInstance: "cm",
	FnPages:            "pages",
	FnResources:        "resources",
	FnURLs:             "urls",
	FnFolders:          "folders",
	FnQuizzes:          "quizzes",
	FnBBB:              "bigbluebuttonbns",
}

var listAnswer = map[string]bool{
	FnContents: true, FnUsersCourses: true, FnParticipants: true, FnListParticipants: true, FnForums: true,
	FnCourseProfiles: true,
}

// foreign tells whether an object answer holds the signature of another
// function (used where the function itself has no signature key).
func foreign(obj map[string]any) bool {
	for _, k := range signature {
		if _, ok := obj[k]; ok {
			return true
		}
	}
	return false
}

// checkAnswer compares an answer with its request; userID is the token's
// user, for answers that name the user. An answer whose check compares no
// id is judged by its shape alone, without decoding its values.
func checkAnswer(r Req, raw json.RawMessage, userID int64) verdict {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		return unchecked
	}
	key, signed := signature[r.Function]
	if !signed && !listAnswer[r.Function] && r.Function != FnSubmissionStatus {
		return unchecked
	}
	if !comparesIDs(r) {
		return shape(r.Function, key, t)
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return unchecked // Decode reports it as unreadable
	}
	obj, isObj := v.(map[string]any)
	list, isList := v.([]any)
	switch {
	case signed:
		if !isObj {
			return mismatched
		}
		if _, has := obj[key]; !has {
			return mismatched
		}
	case listAnswer[r.Function]:
		if !isList {
			return mismatched
		}
	case r.Function == FnSubmissionStatus:
		if !isObj || foreign(obj) {
			return mismatched
		}
	}
	var c idCheck
	p := r.Params
	switch r.Function {
	case FnSubmissionStatus:
		want := param(p, "assignid")
		la := field(obj, "lastattempt")
		c.same(want, field(la, "submission", "assignment"))
		c.same(want, field(la, "teamsubmission", "assignment"))
		c.same(want, field(obj, "feedback", "grade", "assignment"))
		user := cmp.Or(param(p, "userid"), userID)
		c.same(user, field(la, "submission", "userid"))
		c.same(user, field(obj, "feedback", "grade", "userid"))
	case FnGradeItems:
		for _, ug := range items(obj["usergrades"]) {
			c.same(param(p, "courseid"), field(ug, "courseid"))
			c.same(param(p, "userid"), field(ug, "userid"))
		}
	case FnCourseModule:
		c.same(param(p, "cmid"), field(obj, "cm", "id"))
	case FnModuleByInstance:
		c.same(param(p, "instance"), field(obj, "cm", "instance"))
		if name, ok := field(obj, "cm", "modname").(string); ok && name != "" {
			c.text(p.Get("module"), name)
		}
	case FnContents:
		if cmid := optionValue(p, "cmid"); cmid > 0 {
			for _, s := range list {
				for _, m := range items(field(s, "modules")) {
					c.same(cmid, field(m, "id"))
				}
			}
		}
	case FnAssignments:
		in := idSet(p, "courseids")
		for _, co := range items(obj["courses"]) {
			id := c.member(in, field(co, "id"))
			for _, a := range items(field(co, "assignments")) {
				c.same(id, field(a, "course"))
			}
		}
	case FnForums:
		in := idSet(p, "courseids")
		for _, f := range list {
			c.member(in, field(f, "course"))
		}
	case FnPages, FnResources, FnURLs, FnFolders, FnQuizzes, FnBBB:
		in := idSet(p, "courseids")
		for _, a := range items(obj[signature[r.Function]]) {
			c.member(in, field(a, "course"))
		}
	case FnQuizAttempts, FnQuizAttemptsOld:
		user := cmp.Or(param(p, "userid"), userID)
		for _, a := range items(obj["attempts"]) {
			c.same(param(p, "quizid"), field(a, "quiz"))
			c.same(user, field(a, "userid"))
		}
	case FnPosts:
		for _, post := range items(obj["posts"]) {
			c.same(param(p, "discussionid"), field(post, "discussionid"))
		}
	case FnUserGroups:
		for _, g := range items(obj["groups"]) {
			c.same(param(p, "courseid"), field(g, "courseid"))
		}
	case FnCourseProfiles:
		// The profile names the user, not the course: another user is a
		// mismatch, the right one confirms nothing (every profile request
		// of a batch is for the same user), so the canary guards the course.
		want := param(p, "userlist[0][userid]")
		for _, u := range list {
			if id, ok := idValue(field(u, "id")); ok && want > 0 && id != want {
				return mismatched
			}
		}
	}
	return c.v
}

// comparesIDs tells whether checkAnswer compares an id of r's answer.
func comparesIDs(r Req) bool {
	switch r.Function {
	case FnSubmissionStatus, FnGradeItems, FnCourseModule, FnModuleByInstance, FnAssignments, FnForums,
		FnPages, FnResources, FnURLs, FnFolders, FnQuizzes, FnBBB, FnQuizAttempts, FnQuizAttemptsOld, FnPosts,
		FnUserGroups, FnCourseProfiles:
		return true
	case FnContents:
		return optionValue(r.Params, "cmid") > 0
	}
	return false
}

// present reads any JSON value and keeps nothing of it.
type present struct{}

func (*present) UnmarshalJSON([]byte) error { return nil }

// shape is checkAnswer for answers it compares no id of: a list answer by
// its first byte, an object answer by its top-level keys (key: the
// function's signature key).
func shape(function, key string, t []byte) verdict {
	if listAnswer[function] {
		if t[0] != '[' {
			return mismatched
		}
		return unchecked
	}
	if t[0] != '{' {
		return mismatched
	}
	var top map[string]present
	if json.Unmarshal(t, &top) != nil {
		return unchecked // Decode reports it as unreadable
	}
	if _, has := top[key]; !has {
		return mismatched
	}
	return unchecked
}

// idCheck collects the comparisons of one answer.
type idCheck struct{ v verdict }

// same compares an id of the answer (nil or 0: absent) with the wanted
// one (0: unknown).
func (c *idCheck) same(want int64, got any) {
	id, ok := idValue(got)
	if want <= 0 || !ok || id == 0 {
		return
	}
	c.note(id == want)
}

func (c *idCheck) text(want, got string) {
	if want == "" {
		return
	}
	c.note(strings.EqualFold(want, got))
}

// member checks that an id of the answer is one of those asked for and
// returns it (0 when absent).
func (c *idCheck) member(in map[int64]bool, got any) int64 {
	id, ok := idValue(got)
	if len(in) == 0 || !ok || id == 0 {
		return 0
	}
	c.note(in[id])
	return id
}

func (c *idCheck) note(ok bool) {
	switch {
	case !ok:
		c.v = mismatched
	case c.v == unchecked:
		c.v = matched
	}
}

// field walks an answer's objects; nil when a key is missing.
func field(v any, path ...string) any {
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func items(v any) []any {
	l, _ := v.([]any)
	return l
}

// idValue reads an id sent as a number or as a numeric string.
func idValue(v any) (int64, bool) {
	var s string
	switch x := v.(type) {
	case json.Number:
		s = x.String()
	case string:
		s = strings.TrimSpace(x)
	default:
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil || f != float64(int64(f)) {
			return 0, false
		}
		n = int64(f)
	}
	return n, true
}

func param(p url.Values, key string) int64 {
	n, _ := strconv.ParseInt(p.Get(key), 10, 64)
	return n
}

// optionValue is the value of a named option ("options[0][name]=cmid").
func optionValue(p url.Values, name string) int64 {
	for i := 0; ; i++ {
		k := "options[" + strconv.Itoa(i) + "]"
		n, ok := p[k+"[name]"]
		if !ok {
			return 0
		}
		if len(n) > 0 && n[0] == name {
			return param(p, k+"[value]")
		}
	}
}

func idSet(p url.Values, prefix string) map[int64]bool {
	in := map[int64]bool{}
	for i := 0; ; i++ {
		v := p.Get(prefix + "[" + strconv.Itoa(i) + "]")
		if v == "" {
			return in
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			in[n] = true
		}
	}
}
