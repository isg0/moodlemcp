// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// A batch answers by position: the n-th answer belongs to the n-th
// request only while Moodle reads the requests in the order they were
// sent. A client once sent them out of order, and the submission status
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
	FnGradeItems:         "usergrades",
	FnCourseGrades:       "grades",
	FnQuizBestGrade:      "hasgrade",
	FnBBBRecordings:      "status",
	FnUserGroups:         "groups",
	FnActivityGroups:     "groups",
	FnQuizAttempts:       "attempts",
	FnQuizAttemptsOld:    "attempts",
	FnQuizReview:         "questions",
	FnUpdatesSince:       "instances",
	FnDiscussions:        "discussions",
	FnPosts:              "posts",
	FnCalendarEvents:     "events",
	FnActionEvents:       "events",
	FnAssignments:        "courses",
	FnCourseModule:       "cm",
	FnModuleByInstance:   "cm",
	FnPages:              "pages",
	FnResources:          "resources",
	FnURLs:               "urls",
	FnFolders:            "folders",
	FnQuizzes:            "quizzes",
	FnBBB:                "bigbluebuttonbns",
	FnGlossaryEntries:    "entries",
	FnSubwikis:           "subwikis",
	FnWikiPages:          "pages",
	FnMobileConfig:       "settings",
	FnChoices:            "choices",
	FnChoiceOptions:      "options",
	FnGroupChoiceOptions: "options",
	FnNotifications:      "notifications",
}

var listAnswer = map[string]bool{
	FnContents: true, FnUsersCourses: true, FnParticipants: true, FnListParticipants: true, FnForums: true,
	FnCourseProfiles: true, FnUserByField: true,
}

// foreign tells whether an object answer holds the signature of another
// function (used where the function itself has no signature key).
func foreign(top map[string]present) bool {
	for _, k := range signature {
		if _, ok := top[k]; ok {
			return true
		}
	}
	return false
}

// checkAnswer compares an answer with its request; userID is the token's
// user, for answers that name the user. The shape is judged by the
// top-level keys (or the first byte of a list); where ids are compared,
// only the id fields are read (idView), never a tree of every value.
func checkAnswer(r Req, raw json.RawMessage, userID int64) verdict {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		return unchecked
	}
	key, signed := signature[r.Function]
	if !signed && !listAnswer[r.Function] && r.Function != FnSubmissionStatus {
		return unchecked
	}
	if v := shape(r.Function, key, t); v != unchecked || !comparesIDs(r) {
		return v
	}
	var c idCheck
	p := r.Params
	if listAnswer[r.Function] {
		var list []idItem
		if !decodeIDs(t, &list) {
			return unchecked // Decode reports it as unreadable
		}
		switch r.Function {
		case FnContents:
			if cmid := optionValue(p, "cmid"); cmid > 0 {
				for _, s := range list {
					for _, m := range s.Modules {
						c.same(cmid, m.ID)
					}
				}
			}
		case FnForums:
			in := idSet(p, "courseids")
			for _, f := range list {
				c.member(in, f.Course)
			}
		case FnUserByField:
			// The tools ask only for the user's own profile by id.
			want := param(p, "values[0]")
			for _, u := range list {
				c.same(want, u.ID)
			}
		case FnCourseProfiles:
			// The profile names the user, not the course: another user is
			// a mismatch, the right one confirms nothing (every profile
			// request of a batch is for the same user), so the canary
			// guards the course.
			want := param(p, "userlist[0][userid]")
			for _, u := range list {
				if u.ID.ok && want > 0 && u.ID.n != want {
					return mismatched
				}
			}
		}
		return c.v
	}
	var obj idView
	if !decodeIDs(t, &obj) {
		return unchecked
	}
	switch r.Function {
	case FnSubmissionStatus:
		want := param(p, "assignid")
		la := obj.LastAttempt
		c.same(want, la.Submission.Assignment)
		c.same(want, la.TeamSubmission.Assignment)
		c.same(want, obj.Feedback.Grade.Assignment)
		user := cmp.Or(param(p, "userid"), userID)
		c.same(user, la.Submission.UserID)
		c.same(user, obj.Feedback.Grade.UserID)
	case FnGradeItems:
		for _, ug := range obj.UserGrades {
			c.same(param(p, "courseid"), ug.CourseID)
			c.same(param(p, "userid"), ug.UserID)
		}
	case FnCourseModule:
		c.same(param(p, "cmid"), obj.CM.ID)
	case FnModuleByInstance:
		c.same(param(p, "instance"), obj.CM.Instance)
		if obj.CM.ModName != "" {
			c.text(p.Get("module"), obj.CM.ModName)
		}
	case FnAssignments:
		in := idSet(p, "courseids")
		for _, co := range obj.Courses {
			id := c.member(in, co.ID)
			for _, a := range co.Assignments {
				c.same(id, a.Course)
			}
		}
	case FnPages, FnResources, FnURLs, FnFolders, FnQuizzes, FnBBB, FnChoices:
		in := idSet(p, "courseids")
		for _, a := range obj.activities(r.Function) {
			c.member(in, a.Course)
		}
	case FnQuizAttempts, FnQuizAttemptsOld:
		user := cmp.Or(param(p, "userid"), userID)
		for _, a := range obj.Attempts {
			c.same(param(p, "quizid"), a.Quiz)
			c.same(user, a.UserID)
		}
	case FnPosts:
		for _, post := range obj.Posts {
			c.same(param(p, "discussionid"), post.DiscussionID)
		}
	case FnGlossaryEntries:
		for _, e := range obj.Entries {
			c.either(param(p, "id"), e.SourceID, e.GlossaryID)
		}
	case FnSubwikis:
		for _, s := range obj.Subwikis {
			c.same(param(p, "wikiid"), s.WikiID)
		}
	case FnUserGroups:
		for _, g := range obj.Groups {
			c.same(param(p, "courseid"), g.CourseID)
		}
	}
	return c.v
}

// idView holds the id fields of the object answers checkAnswer compares;
// everything else in an answer is skipped while reading.
type idView struct {
	LastAttempt struct {
		Submission     idPair `json:"submission"`
		TeamSubmission idPair `json:"teamsubmission"`
	} `json:"lastattempt"`
	Feedback struct {
		Grade idPair `json:"grade"`
	} `json:"feedback"`
	UserGrades []struct {
		CourseID jsonID `json:"courseid"`
		UserID   jsonID `json:"userid"`
	} `json:"usergrades"`
	CM struct {
		ID       jsonID `json:"id"`
		Instance jsonID `json:"instance"`
		ModName  string `json:"modname"`
	} `json:"cm"`
	Courses []struct {
		ID          jsonID   `json:"id"`
		Assignments []idItem `json:"assignments"`
	} `json:"courses"`
	Attempts []struct {
		Quiz   jsonID `json:"quiz"`
		UserID jsonID `json:"userid"`
	} `json:"attempts"`
	Posts []struct {
		DiscussionID jsonID `json:"discussionid"`
	} `json:"posts"`
	Groups []struct {
		CourseID jsonID `json:"courseid"`
	} `json:"groups"`
	Entries []struct {
		GlossaryID jsonID `json:"glossaryid"`
		SourceID   jsonID `json:"sourceglossaryid"`
	} `json:"entries"`
	Subwikis []struct {
		WikiID jsonID `json:"wikiid"`
	} `json:"subwikis"`
	Pages     []idItem `json:"pages"`
	Resources []idItem `json:"resources"`
	URLs      []idItem `json:"urls"`
	Folders   []idItem `json:"folders"`
	Quizzes   []idItem `json:"quizzes"`
	BBB       []idItem `json:"bigbluebuttonbns"`
	Choices   []idItem `json:"choices"`
}

// activities is the list of a *_by_courses answer.
func (v *idView) activities(function string) []idItem {
	switch function {
	case FnPages:
		return v.Pages
	case FnResources:
		return v.Resources
	case FnURLs:
		return v.URLs
	case FnFolders:
		return v.Folders
	case FnQuizzes:
		return v.Quizzes
	case FnChoices:
		return v.Choices
	}
	return v.BBB
}

// idPair is an object that names an assignment and a user.
type idPair struct {
	Assignment jsonID `json:"assignment"`
	UserID     jsonID `json:"userid"`
}

// idItem is an entry of a list answer (or of a list in an answer): a
// course module of a section, an activity or forum of a course, a
// profile.
type idItem struct {
	ID      jsonID `json:"id"`
	Course  jsonID `json:"course"`
	Modules []struct {
		ID jsonID `json:"id"`
	} `json:"modules"`
}

// jsonID is an id sent as a number or a numeric string; ok is false for
// anything else (null, absent, text), which compares nothing.
type jsonID struct {
	n  int64
	ok bool
}

// UnmarshalJSON never fails: a value that is no id is left out.
func (j *jsonID) UnmarshalJSON(b []byte) error {
	var v any = json.Number(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if json.Unmarshal(b, &s) != nil {
			return nil
		}
		v = s
	}
	j.n, j.ok = idValue(v)
	return nil
}

// decodeIDs reads the id fields of an answer into out. A value of
// another type than idView expects (a list where an object should be)
// leaves that field empty, as it compares nothing; only an answer that
// is no JSON at all fails.
func decodeIDs(t []byte, out any) bool {
	err := json.Unmarshal(t, out)
	var te *json.UnmarshalTypeError
	return err == nil || errors.As(err, &te)
}

// comparesIDs tells whether checkAnswer compares an id of r's answer.
func comparesIDs(r Req) bool {
	switch r.Function {
	case FnSubmissionStatus, FnGradeItems, FnCourseModule, FnModuleByInstance, FnAssignments, FnForums,
		FnPages, FnResources, FnURLs, FnFolders, FnQuizzes, FnBBB, FnChoices, FnQuizAttempts, FnQuizAttemptsOld, FnPosts,
		FnUserGroups, FnCourseProfiles, FnUserByField, FnGlossaryEntries, FnSubwikis:
		return true
	case FnContents:
		return optionValue(r.Params, "cmid") > 0
	}
	return false
}

// present reads any JSON value and keeps nothing of it.
type present struct{}

func (*present) UnmarshalJSON([]byte) error { return nil }

// shape judges an answer by its form: a list answer by its first byte,
// an object answer by its top-level keys (key: the function's signature
// key; none for the submission status, which must hold no other
// function's). unchecked means the form is right (or the answer is no
// JSON, which Decode reports).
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
	if key == "" {
		// The submission status has no key of its own: it must hold no
		// other function's.
		if foreign(top) {
			return mismatched
		}
		return unchecked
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
func (c *idCheck) same(want int64, got jsonID) {
	if want <= 0 || !got.ok || got.n == 0 {
		return
	}
	c.note(got.n == want)
}

// either is same for an entity with two owners: a glossary entry exported
// to the course's main glossary moved there, and is listed in its source
// too.
func (c *idCheck) either(want int64, source, owner jsonID) {
	if source.ok && source.n == want {
		owner = source
	}
	c.same(want, owner)
}

func (c *idCheck) text(want, got string) {
	if want == "" {
		return
	}
	c.note(strings.EqualFold(want, got))
}

// member checks that an id of the answer is one of those asked for and
// returns it (0 when absent).
func (c *idCheck) member(in map[int64]bool, got jsonID) int64 {
	if len(in) == 0 || !got.ok || got.n == 0 {
		return 0
	}
	c.note(in[got.n])
	return got.n
}

func (c *idCheck) note(ok bool) {
	switch {
	case !ok:
		c.v = mismatched
	case c.v == unchecked:
		c.v = matched
	}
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
