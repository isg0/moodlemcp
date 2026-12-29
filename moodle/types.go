// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Scalar is a JSON scalar read as text (Moodle sends some values as a
// number on one site and a string on another).
type Scalar string

// UnmarshalJSON takes a string, a number, a boolean or null.
func (t *Scalar) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		*t = Scalar(s)
		return nil
	}
	if string(raw) == "null" {
		*t = ""
		return nil
	}
	*t = Scalar(strings.TrimSpace(string(raw)))
	return nil
}

// IDs is the REST form of a list of ids: prefix[0]=1&prefix[1]=2.
func IDs(prefix string, list []int64) url.Values {
	p := url.Values{}
	for i, id := range list {
		p.Set(prefix+"["+strconv.Itoa(i)+"]", strconv.FormatInt(id, 10))
	}
	return p
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Courses

// Course is one course the user is enrolled in.
type Course struct {
	ID         int64    `json:"id"`
	ShortName  string   `json:"shortname"`
	FullName   string   `json:"fullname"`
	IDNumber   string   `json:"idnumber"`
	Summary    string   `json:"summary"`
	StartDate  int64    `json:"startdate"`
	EndDate    int64    `json:"enddate"`
	Category   int64    `json:"category"`
	Progress   *float64 `json:"progress"`
	Completed  Bool     `json:"completed"`
	LastAccess int64    `json:"lastaccess"`
	// Hidden: the user hid the course from the dashboard (a flag of the
	// user's own, not the course's visibility).
	Hidden Hidden `json:"hidden"`
	// Visible is the course's visibility: 0 means hidden from students
	// (only roles that may see hidden courses enter it); nil when the
	// answer has none. See Invisible.
	Visible    *Bool `json:"visible"`
	ShowGrades *Bool `json:"showgrades"`
}

// Invisible tells whether the course is hidden from students (visible 0,
// or a value that is not 1: the careful choice). Moodle refuses most reads
// of such a course to a student; a course without the field reads
// visible.
func (c Course) Invisible() bool { return c.Visible != nil && !bool(*c.Visible) }

// UsersCoursesReq lists the courses the user is enrolled in.
func UsersCoursesReq(userID int64) Req {
	return Req{Function: FnUsersCourses, Params: url.Values{"userid": {itoa(userID)}}}
}

// Course contents

// File is a file entry of a module.
type File struct {
	Type         string `json:"type"`
	FileName     string `json:"filename"`
	FilePath     string `json:"filepath"`
	FileSize     int64  `json:"filesize"`
	FileURL      string `json:"fileurl"`
	MimeType     string `json:"mimetype"`
	TimeModified int64  `json:"timemodified"`
	bad          string
}

// Module is an activity of a course section.
type Module struct {
	ID               int64          `json:"id"`
	Name             string         `json:"name"`
	Instance         int64          `json:"instance"`
	ModName          string         `json:"modname"`
	URL              string         `json:"url"`
	Description      string         `json:"description"`
	Contents         []File         `json:"contents"`
	Visible          *int           `json:"visible,omitempty"`
	UserVisible      *Bool          `json:"uservisible,omitempty"`
	AvailabilityInfo string         `json:"availabilityinfo,omitempty"`
	Dates            []ActivityDate `json:"dates,omitempty"`
	CompletionData   *Completion    `json:"completiondata,omitempty"`
	bad              string
}

// ActivityDate is one of a module's dates ("Opened:", "Due:").
type ActivityDate struct {
	Label     string `json:"label"`
	Timestamp int64  `json:"timestamp"`
	bad       string
}

// Completion is the user's completion of a module.
type Completion struct {
	State         int   `json:"state"`
	TimeCompleted int64 `json:"timecompleted"`
	IsAutomatic   *Bool `json:"isautomatic,omitempty"`
}

// Open tells whether the user can open the module.
func (m Module) Open() bool {
	return (m.UserVisible == nil || bool(*m.UserVisible)) && (m.Visible == nil || *m.Visible != 0)
}

// Section is one entry of core_course_get_contents.
type Section struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	Section          int      `json:"section"`
	Summary          string   `json:"summary"`
	Modules          []Module `json:"modules"`
	Visible          *int     `json:"visible,omitempty"`
	UserVisible      *Bool    `json:"uservisible,omitempty"`
	AvailabilityInfo string   `json:"availabilityinfo,omitempty"`
	// Component is the delegate component of a delegated section
	// ("mod_subsection"; empty for a section of the course itself), as
	// core_course_get_contents declares it in 4.5 and 5.3.
	Component string `json:"component,omitempty"`
	bad       string
}

// ContentsReq reads a course's contents: all of it, or with cmid > 0 only
// that module (in its section).
func ContentsReq(courseID, cmid int64) Req {
	p := url.Values{"courseid": {itoa(courseID)}}
	if cmid > 0 {
		p.Set("options[0][name]", "cmid")
		p.Set("options[0][value]", itoa(cmid))
	}
	return Req{Function: FnContents, Params: p}
}

// CourseModule is core_course_get_course_module(_by_instance): the course
// and name of one activity.
type CourseModule struct {
	ID       int64  `json:"id"`
	Course   int64  `json:"course"`
	Module   int64  `json:"module"`
	Name     string `json:"name"`
	ModName  string `json:"modname"`
	Instance int64  `json:"instance"`
	// Completion is the activity's completion mode: 0 none, 1 manual,
	// 2 automatic.
	Completion int `json:"completion"`
}

// CourseModuleReq reads one activity by its course module id.
func CourseModuleReq(cmid int64) Req {
	return Req{Function: FnCourseModule, Params: url.Values{"cmid": {itoa(cmid)}}}
}

// ModuleByInstanceReq reads one activity by its module type and instance.
func ModuleByInstanceReq(modName string, instance int64) Req {
	return Req{Function: FnModuleByInstance, Params: url.Values{"module": {modName}, "instance": {itoa(instance)}}}
}

// DecodeCourseModule reads either answer.
func DecodeCourseModule(r Res) (CourseModule, error) {
	var out struct {
		CM CourseModule `json:"cm"`
	}
	err := Decode(r, &out)
	return out.CM, err
}

// Assignments

// Assignment is one assignment of mod_assign_get_assignments. The times
// are Unix seconds, 0 when the assignment has none.
type Assignment struct {
	ID             int64   `json:"id"`
	CMID           int64   `json:"cmid"`
	Course         int64   `json:"course"`
	Name           string  `json:"name"`
	DueDate        int64   `json:"duedate"`
	Grade          float64 `json:"grade"`
	AllowFrom      int64   `json:"allowsubmissionsfromdate"`
	CutoffDate     int64   `json:"cutoffdate"`
	GradingDueDate int64   `json:"gradingduedate"`
	Intro          string  `json:"intro"`
	// SubmissionDrafts: the user hands in with a separate step;
	// RequireStatement: handing in needs the submission statement.
	SubmissionDrafts Bool `json:"submissiondrafts"`
	RequireStatement Bool `json:"requiresubmissionstatement"`
	// Statement is the submission statement's HTML, which Moodle sends
	// only when the assignment requires it (VALUE_OPTIONAL in 4.5 and 5.3).
	Statement string `json:"submissionstatement"`
	// Configs are the settings of the submission and feedback types.
	Configs []struct {
		Plugin  string `json:"plugin"`
		Subtype string `json:"subtype"`
		Name    string `json:"name"`
		Value   string `json:"value"`
	} `json:"configs"`
}

// Config is a setting of a submission type ("file",
// "maxfilesubmissions"), or "" when Moodle does not send it.
func (a Assignment) Config(plugin, name string) string {
	for _, c := range a.Configs {
		if c.Subtype == "assignsubmission" && c.Plugin == plugin && c.Name == name {
			return c.Value
		}
	}
	return ""
}

// AssignmentsReq reads the assignments of courses.
func AssignmentsReq(courseIDs []int64) Req {
	return Req{Function: FnAssignments, Params: IDs("courseids", courseIDs)}
}

// AssignmentsByCourse decodes mod_assign_get_assignments per course id.
func AssignmentsByCourse(r Res) (map[int64][]Assignment, error) {
	var out struct {
		Courses []struct {
			ID          int64        `json:"id"`
			Assignments []Assignment `json:"assignments"`
		} `json:"courses"`
	}
	if err := Decode(r, &out); err != nil {
		return nil, err
	}
	m := map[int64][]Assignment{}
	for _, c := range out.Courses {
		for _, a := range c.Assignments {
			// An assignment belongs to the course it is listed under;
			// one that names another course is not this course's.
			switch {
			case a.Course == 0:
				a.Course = c.ID
			case a.Course != c.ID:
				continue
			}
			m[c.ID] = append(m[c.ID], a)
		}
	}
	return m, nil
}

// SubmissionStatusReq reads the user's submission of an assignment.
func SubmissionStatusReq(assignID int64) Req {
	return Req{Function: FnSubmissionStatus, Params: url.Values{"assignid": {itoa(assignID)}}}
}

// SubmissionStatus is the part of mod_assign_get_submission_status the
// tools hand out: the user's (or the group's) submission and the grade.
type SubmissionStatus struct {
	LastAttempt *struct {
		Submission     *Submission `json:"submission"`
		TeamSubmission *Submission `json:"teamsubmission"`
		GradingStatus  string      `json:"gradingstatus"`
		Locked         Bool        `json:"locked"`
		CanEdit        Bool        `json:"canedit"`
		CanSubmit      Bool        `json:"cansubmit"`
		// SubmissionsEnabled is false for an assignment without
		// submission plugins (handed in on paper or not at all).
		SubmissionsEnabled *Bool `json:"submissionsenabled"`
		// ExtensionDueDate is an extension granted to the user.
		ExtensionDueDate *int64 `json:"extensionduedate"`
	} `json:"lastattempt"`
	Feedback *struct {
		GradeForDisplay string `json:"gradefordisplay"`
		GradedDate      int64  `json:"gradeddate"`
	} `json:"feedback"`
}

// Submission is a submission of an assignment.
type Submission struct {
	Status       string `json:"status"` // new, draft, submitted, reopened
	TimeModified int64  `json:"timemodified"`
	// Plugins are the parts the assignment takes, with what is saved.
	Plugins []SubmissionPlugin `json:"plugins"`
}

// Own is the submission that counts for the user: the group's when the
// assignment takes group submissions, else the user's, or nil. With
// group submission on, Moodle answers both records, and the individual
// one is often an empty record it created on grading (status new or
// draft, no files): the group's record holds what was handed in.
func (s *SubmissionStatus) Own() *Submission {
	if s == nil || s.LastAttempt == nil {
		return nil
	}
	if s.LastAttempt.TeamSubmission != nil {
		return s.LastAttempt.TeamSubmission
	}
	return s.LastAttempt.Submission
}

// Grades

// GradeItemsReq reads the user's own grade items of a course.
func GradeItemsReq(courseID, userID int64) Req {
	return Req{Function: FnGradeItems, Params: url.Values{"courseid": {itoa(courseID)}, "userid": {itoa(userID)}}}
}

// GradeItem is one grade item with the user's grade and the course's
// aggregates (average, rank, number of users) where the course shows them.
type GradeItem struct {
	ID              int64    `json:"id"`
	ItemName        string   `json:"itemname"`
	ItemType        string   `json:"itemtype"`
	ItemModule      string   `json:"itemmodule"`
	ItemInstance    int64    `json:"iteminstance"`
	CMID            int64    `json:"cmid"`
	WeightRaw       *float64 `json:"weightraw"`
	GradeRaw        *float64 `json:"graderaw"`
	GradeDateGraded *int64   `json:"gradedategraded"`
	GradeIsHidden   Hidden   `json:"gradeishidden"`
	GradeFormatted  string   `json:"gradeformatted"`
	GradeMin        *float64 `json:"grademin"`
	GradeMax        *float64 `json:"grademax"`
	RangeFormatted  string   `json:"rangeformatted"`
	Percentage      string   `json:"percentageformatted"`
	Letter          string   `json:"lettergradeformatted"`
	Rank            *int     `json:"rank"`
	NumUsers        *int     `json:"numusers"`
	Average         string   `json:"averageformatted"`
	Feedback        string   `json:"feedback"`
}

// GradeItems decodes the user's grade items of a course.
func GradeItems(r Res) ([]GradeItem, error) {
	var out struct {
		UserGrades []struct {
			GradeItems []GradeItem `json:"gradeitems"`
		} `json:"usergrades"`
	}
	if err := Decode(r, &out); err != nil {
		return nil, err
	}
	var items []GradeItem
	for _, u := range out.UserGrades {
		items = append(items, u.GradeItems...)
	}
	return items, nil
}

// CourseGradesReq reads the user's course grades (overview report).
func CourseGradesReq(userID int64) Req {
	return Req{Function: FnCourseGrades, Params: url.Values{"userid": {itoa(userID)}}}
}

// CourseGrade is a course's final grade for the user.
type CourseGrade struct {
	CourseID int64  `json:"courseid"`
	Grade    Scalar `json:"grade"`
	Rank     *int   `json:"rank"`
}

// CourseGrades decodes the overview report.
func CourseGrades(r Res) ([]CourseGrade, error) {
	var out struct {
		Grades []CourseGrade `json:"grades"`
	}
	err := Decode(r, &out)
	return out.Grades, err
}

// Calendar

// CalendarEventsReq reads the course, group and activity events of courses
// in a time window, without the user's own and site events.
func CalendarEventsReq(courseIDs []int64, from, to time.Time) Req {
	p := IDs("events[courseids]", courseIDs)
	p.Set("options[userevents]", "0")
	p.Set("options[siteevents]", "0")
	p.Set("options[timestart]", itoa(from.Unix()))
	p.Set("options[timeend]", itoa(to.Unix()))
	return Req{Function: FnCalendarEvents, Params: p}
}

// CalendarEvent is a Moodle calendar event; its creator is not read.
type CalendarEvent struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	CourseID     int64  `json:"courseid"`
	ModuleName   string `json:"modulename"`
	Instance     int64  `json:"instance"`
	EventType    string `json:"eventtype"`
	TimeStart    int64  `json:"timestart"`
	TimeDuration int64  `json:"timeduration"`
}

// CalendarEvents decodes the events.
func CalendarEvents(r Res) ([]CalendarEvent, error) {
	var out struct {
		Events []CalendarEvent `json:"events"`
	}
	err := Decode(r, &out)
	return out.Events, err
}

// MaxActionEvents is the most action events Moodle answers at once
// (limitnum 1 to 50, calendar/classes/local/api.php in 4.5 and 5.3).
const MaxActionEvents = 50

// ActionEventsReq reads the user's action events (deadlines to act on)
// whose timesort lies from..to (both inclusive), sorted by timesort then
// id, at most limit (1 to MaxActionEvents). ActionEventsAfterReq reads the
// next page.
func ActionEventsReq(from, to time.Time, limit int) Req {
	return Req{Function: FnActionEvents, Params: url.Values{
		"timesortfrom": {itoa(from.Unix())}, "timesortto": {itoa(to.Unix())}, "limitnum": {strconv.Itoa(limit)},
	}}
}

// ActionEventsAfterReq reads the page after the event afterID (the last
// of the page before): events of a later timesort, or of the same
// timesort with a higher id (Moodle's aftereventid).
func ActionEventsAfterReq(from, to time.Time, limit int, afterID int64) Req {
	r := ActionEventsReq(from, to, limit)
	r.Params.Set("aftereventid", itoa(afterID))
	return r
}

// ActionEvent is an event with something to do (hand in, attempt).
type ActionEvent struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Location   string `json:"location"`
	ModuleName string `json:"modulename"`
	Instance   int64  `json:"instance"`
	EventType  string `json:"eventtype"`
	TimeStart  int64  `json:"timestart"`
	// TimeSort is the time Moodle sorts and pages the action events by
	// (the due or close time an action is about); the window of
	// ActionEventsReq and aftereventid apply to it.
	TimeSort int64  `json:"timesort"`
	Overdue  Bool   `json:"overdue"`
	URL      string `json:"url"`
	Course   *struct {
		ID       int64  `json:"id"`
		FullName string `json:"fullname"`
	} `json:"course"`
	Action *struct {
		Name       string `json:"name"`
		URL        string `json:"url"`
		Actionable Bool   `json:"actionable"`
	} `json:"action"`
}

// reActivityView is the path of an activity's own page, whose id is its
// course module id (a site may live below a path of its own).
var reActivityView = regexp.MustCompile(`/mod/[a-z][a-z0-9_]*/view\.php$`)

// CMID is the course module id of the activity the event belongs to, read
// from its url (Moodle's event exporter links /mod/<module>/view.php?id=
// <cmid>, the same in 4.5 and 5.3, and has no field of its own for it);
// 0 when the url names no activity.
func (e ActionEvent) CMID() int64 {
	u, err := url.Parse(e.URL)
	if err != nil || !reActivityView.MatchString(u.Path) {
		return 0
	}
	id, err := strconv.ParseInt(u.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// ActionEvents decodes one page of action events.
func ActionEvents(r Res) ([]ActionEvent, error) {
	var out struct {
		Events []ActionEvent `json:"events"`
	}
	err := Decode(r, &out)
	return out.Events, err
}

// Activities by course

// ByCoursesReq is one of the *_by_courses calls.
func ByCoursesReq(function string, courseIDs []int64) Req {
	return Req{Function: function, Params: IDs("courseids", courseIDs)}
}

// Activity is the shared part of the *_by_courses answers: pages,
// resources, links, folders, quizzes, BigBlueButton rooms.
type Activity struct {
	ID           int64   `json:"id"`
	CourseModule int64   `json:"coursemodule"`
	Course       int64   `json:"course"`
	Name         string  `json:"name"`
	Intro        string  `json:"intro"`
	Content      string  `json:"content"`
	TimeModified int64   `json:"timemodified"`
	ExternalURL  string  `json:"externalurl"`
	TimeOpen     int64   `json:"timeopen"`
	TimeClose    int64   `json:"timeclose"`
	TimeLimit    int64   `json:"timelimit"`
	Attempts     int64   `json:"attempts"`
	Grade        float64 `json:"grade"`
	// DueDate is a quiz's due date on Moodle 5.x (0: none; 4.5 has
	// none): after it the quiz is overdue, though it may stay open
	// until TimeClose.
	DueDate int64 `json:"duedate"`
	// A choice's rules (absent for a user who may not answer it).
	AllowUpdate   *Bool `json:"allowupdate"`
	AllowMultiple Bool  `json:"allowmultiple"`
	LimitAnswers  Bool  `json:"limitanswers"`
}

// listOf names the list of each *_by_courses function's answer.
var listOf = map[string]string{
	FnPages: "pages", FnResources: "resources", FnURLs: "urls", FnFolders: "folders",
	FnQuizzes: "quizzes", FnBBB: "bigbluebuttonbns", FnChoices: "choices",
}

// Activities decodes a *_by_courses answer.
func Activities(r Res) ([]Activity, error) {
	var out map[string]json.RawMessage
	if err := Decode(r, &out); err != nil {
		return nil, err
	}
	var acts []Activity
	if raw, ok := out[listOf[r.Function]]; ok {
		if err := json.Unmarshal(raw, &acts); err != nil {
			return nil, unreadable(r.Function, err)
		}
	}
	return acts, nil
}

// QuizBestGradeReq reads the user's best grade of a quiz.
func QuizBestGradeReq(quizID int64) Req {
	return Req{Function: FnQuizBestGrade, Params: url.Values{"quizid": {itoa(quizID)}}}
}

// QuizBestGrade decodes the best grade; nil without one.
func QuizBestGrade(r Res) (*float64, error) {
	var out struct {
		HasGrade Bool     `json:"hasgrade"`
		Grade    *float64 `json:"grade"`
	}
	if err := Decode(r, &out); err != nil || !out.HasGrade {
		return nil, err
	}
	return out.Grade, nil
}

// Groups

// UserGroupsReq reads the user's own groups in a course.
func UserGroupsReq(courseID, userID int64) Req {
	return Req{Function: FnUserGroups, Params: url.Values{"courseid": {itoa(courseID)}, "userid": {itoa(userID)}}}
}

// Group is one of the user's groups.
type Group struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// UserGroups decodes the user's groups.
func UserGroups(r Res) ([]Group, error) {
	var out struct {
		Groups []Group `json:"groups"`
	}
	err := Decode(r, &out)
	return out.Groups, err
}

// BigBlueButton recordings

// RecordingsReq lists the recordings of a BigBlueButton room.
func RecordingsReq(bbbID int64) Req {
	return Req{Function: FnBBBRecordings, Params: url.Values{"bigbluebuttonbnid": {itoa(bbbID)}}}
}

// Recording is a lecture recording: its name, when it was made and where
// to play it.
type Recording struct {
	Name     string
	At       int64 // Unix seconds, 0 when unknown
	Playback string
}

var reHref = regexp.MustCompile(`(?i)href\s*=\s*["']([^"']+)["']`)

// Recordings decodes get_recordings: its table data is a JSON text of rows
// whose playback cell holds the links.
func Recordings(r Res) ([]Recording, error) {
	var out struct {
		TableData *struct {
			Data string `json:"data"`
		} `json:"tabledata"`
	}
	if err := Decode(r, &out); err != nil || out.TableData == nil || out.TableData.Data == "" {
		return nil, err
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out.TableData.Data), &rows); err != nil {
		return nil, unreadable(r.Function, err)
	}
	var recs []Recording
	for _, row := range rows {
		var playback, name string
		var at float64
		_ = json.Unmarshal(row["playback"], &playback)
		_ = json.Unmarshal(row["recording"], &name)
		if name == "" {
			_ = json.Unmarshal(row["name"], &name)
		}
		_ = json.Unmarshal(row["date"], &at)
		m := reHref.FindStringSubmatch(playback)
		if m == nil {
			continue
		}
		link := html.UnescapeString(m[1])
		if !httpURL(link) {
			continue
		}
		if at > 1e11 { // milliseconds
			at /= 1000
		}
		recs = append(recs, Recording{Name: strings.TrimSpace(HTMLText(name)), At: int64(at), Playback: link})
	}
	return recs, nil
}

// Forums

// Forum is one forum of mod_forum_get_forums_by_courses.
type Forum struct {
	ID             int64  `json:"id"`
	Course         int64  `json:"course"`
	Type           string `json:"type"`
	Name           string `json:"name"`
	Intro          string `json:"intro"`
	CMID           int64  `json:"cmid"`
	NumDiscussions int64  `json:"numdiscussions"`
}

// ForumsReq lists the forums of courses.
func ForumsReq(courseIDs []int64) Req {
	return Req{Function: FnForums, Params: IDs("courseids", courseIDs)}
}

// Forums decodes the forums.
func Forums(r Res) ([]Forum, error) {
	var out []Forum
	err := Decode(r, &out)
	for i := range out {
		out[i].plain()
	}
	return out, err
}

// Discussion is one discussion of mod_forum_get_forum_discussions: ID is
// its first post, Discussion the discussion's own id.
type Discussion struct {
	ID           int64  `json:"id"`
	Discussion   int64  `json:"discussion"`
	Name         string `json:"name"`
	Subject      string `json:"subject"`
	Message      string `json:"message"`
	UserFullName string `json:"userfullname"`
	// UserID is the user who started the discussion.
	UserID       int64 `json:"userid"`
	Created      int64 `json:"created"`
	TimeModified int64 `json:"timemodified"`
	NumReplies   int64 `json:"numreplies"`
	Pinned       bool  `json:"pinned"`
}

// DiscussionID is the discussion's id (older sites answer only id).
func (d Discussion) DiscussionID() int64 {
	if d.Discussion > 0 {
		return d.Discussion
	}
	return d.ID
}

// DiscussionsReq reads one page of a forum's discussions, newest first.
func DiscussionsReq(forumID int64, page, perPage int) Req {
	return Req{Function: FnDiscussions, Params: url.Values{
		"forumid": {itoa(forumID)}, "page": {strconv.Itoa(page)}, "perpage": {strconv.Itoa(perPage)},
	}}
}

// Discussions decodes a page of discussions.
func Discussions(r Res) ([]Discussion, error) {
	var out struct {
		Discussions []Discussion `json:"discussions"`
	}
	err := Decode(r, &out)
	for i := range out.Discussions {
		out.Discussions[i].plain()
	}
	return out.Discussions, err
}

// Post is one post of mod_forum_get_discussion_posts.
type Post struct {
	ID           int64  `json:"id"`
	Subject      string `json:"subject"`
	Message      string `json:"message"`
	ParentID     *int64 `json:"parentid"`
	HasParent    bool   `json:"hasparent"`
	TimeCreated  int64  `json:"timecreated"`
	TimeModified int64  `json:"timemodified"`
	Author       struct {
		// ID is the author's user id, nil when the forum hides it.
		ID       *int64 `json:"id"`
		FullName string `json:"fullname"`
	} `json:"author"`
	Attachments []struct {
		FileName string `json:"filename"`
		FileSize int64  `json:"filesize"`
		URL      string `json:"url"`
	} `json:"attachments"`
}

// DiscussionPosts are the posts of one discussion with the forum and the
// course it belongs to.
type DiscussionPosts struct {
	Posts    []Post `json:"posts"`
	ForumID  int64  `json:"forumid"`
	CourseID int64  `json:"courseid"`
}

// PostsReq reads the posts of a discussion, oldest first.
func PostsReq(discussionID int64) Req {
	return Req{Function: FnPosts, Params: url.Values{
		"discussionid": {itoa(discussionID)}, "sortby": {"created"}, "sortdirection": {"ASC"},
	}}
}

// Posts decodes the posts of a discussion.
func Posts(r Res) (DiscussionPosts, error) {
	var out DiscussionPosts
	err := Decode(r, &out)
	for i := range out.Posts {
		plainNames(&out.Posts[i].Subject)
	}
	return out, err
}

// Participants

// Participant is a course member with the fields the tool asks for.
type Participant struct {
	FullName string `json:"fullname"`
	Roles    []struct {
		ShortName string `json:"shortname"`
		Name      string `json:"name"`
	} `json:"roles"`
	// Email is read only when asked for (ParticipantEmailsReq, or
	// ParticipantsUpToReq with emails).
	Email string `json:"email"`
}

// MaxParticipants caps one participants read.
const MaxParticipants = 1000

// ParticipantsReq lists a course's members with full name and roles only,
// at most MaxParticipants.
func ParticipantsReq(courseID int64) Req { return ParticipantsUpToReq(courseID, MaxParticipants) }

// ParticipantsPageReq reads one page of a course's members (full name and
// roles only): limit members from the from-th on (Moodle's limitfrom and
// limitnumber options, 4.5 and 5.3).
func ParticipantsPageReq(courseID int64, from, limit int) Req {
	r := ParticipantsUpToReq(courseID, limit)
	r.Params.Set("options[2][name]", "limitfrom")
	r.Params.Set("options[2][value]", strconv.Itoa(from))
	return r
}

// ParticipantsUpToReq is ParticipantsReq with another limit: a caller
// that asks for one more than it shows (MaxParticipants+1) can tell a
// course with more members from one with exactly that many.
func ParticipantsUpToReq(courseID int64, limit int) Req {
	return Req{Function: FnParticipants, Params: url.Values{
		"courseid":          {itoa(courseID)},
		"options[0][name]":  {"userfields"},
		"options[0][value]": {"fullname,roles"},
		"options[1][name]":  {"limitnumber"},
		"options[1][value]": {strconv.Itoa(limit)},
	}}
}

// ParticipantEmailsReq lists the addresses of a course's members (and
// nothing else), at most MaxParticipants: the server removes exactly
// these from the course's free text.
func ParticipantEmailsReq(courseID int64) Req {
	r := ParticipantsReq(courseID)
	r.Params.Set("options[0][value]", "email")
	return r
}

// WithEmails asks a participants request for the members' addresses too.
func WithEmails(r Req) Req {
	r.Params.Set("options[0][value]", "fullname,roles,email")
	return r
}

// Participants decodes the members.
func Participants(r Res) ([]Participant, error) {
	var out []Participant
	err := Decode(r, &out)
	return out, err
}
