// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// The task-shaped tools answer one question each in one tool call: they
// read the courses once, batch every further Moodle request through
// tool_mobile_call_external_functions, and answer concisely unless asked
// for detail "full". docs/use-cases.md maps the questions to the tools.

// Tool names of the task-shaped tools.
const (
	ToolOverview    = "moodle_overview"
	ToolDue         = "moodle_due"
	ToolGradeSum    = "moodle_grade_summary"
	ToolAdmission   = "moodle_admission_progress"
	ToolWhatsNew    = "moodle_whats_new"
	ToolGradingQ    = "moodle_grading_queue"
	ToolSubmissions = "moodle_assignment_submissions"
)

// Limits of the task-shaped tools.
const (
	defaultDueDays     = 7
	maxDueDays         = 60
	defaultOverdueDays = 14
	defaultNewHours    = 24
	maxNewHours        = 14 * 24
	maxNextItems       = 5
	maxNamesConcise    = 100
	maxNewDiscussions  = 10
	// termDays is how long after its start a course without an end date,
	// or with Moodle's default one (defaultEnd), still counts as current.
	// A course with an end date of its own is current until it ends (a
	// year-long course too).
	termDays = 210
	// courseYear is Moodle's default course duration
	// (moodlecourse/courseduration, default YEARSECS = 365 days): a new
	// course ends that long after its start unless the teacher sets an
	// end date.
	courseYear = 365 * 86400
)

// Detail levels.
const (
	detailConcise = "concise"
	detailFull    = "full"
)

// detailProp is the detail argument's schema (a new map per tool).
func detailProp() map[string]any {
	return map[string]any{"type": "string", "enum": []string{detailConcise, detailFull}}
}

// Term filters.
const (
	termCurrent = "current"
	termPast    = "past"
	termFuture  = "future"
	termAll     = "all"
)

// termIn are the term arguments a tool embeds. Semester and Teacher
// narrow the courses further (semester.go); a tool offers them in its
// schema only where filterProps added them.
type termIn struct {
	Term     string `json:"term,omitempty"`
	TermFrom string `json:"termFrom,omitempty"`
	TermTo   string `json:"termTo,omitempty"`
	Semester string `json:"semester,omitempty"`
	Teacher  string `json:"teacher,omitempty"`
}

// datePattern is a date YYYY-MM-DD; sincePattern is that date or a date
// and time with a zone, seconds optional (the minute stamps of the
// answers are valid since values). The input schema refuses anything
// else before a request reaches Moodle.
const (
	datePattern  = `^\d{4}-\d{2}-\d{2}$`
	sincePattern = `^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:\d{2}))?$`
)

// termProps adds the term arguments. The texts are short hints: the
// server instructions define the terms once; the pattern checks a date.
func termProps(def string, props map[string]any) map[string]any {
	props["term"] = map[string]any{"type": "string", "enum": []string{termCurrent, termPast, termFuture, termAll},
		"description": "which courses (default " + def + ")"}
	props["termFrom"] = map[string]any{"type": "string", "pattern": datePattern, "description": "YYYY-MM-DD in user's zone; starts from"}
	props["termTo"] = map[string]any{"type": "string", "pattern": datePattern, "description": "YYYY-MM-DD in user's zone; starts until"}
	return props
}

// filterProps adds the semester and teacher arguments.
func filterProps(props map[string]any) map[string]any {
	props["semester"] = strProp("WiSe 2026/27, SoSe 2026, WS26, Fall 2026...; a winter's year is the one it starts in; replaces term", 2, 40)
	props["teacher"] = strProp("teacher's name or part of it", 2, 100)
	return props
}

// termView is how the answer names the filter it used.
type termView struct {
	Name string `json:"name"`
	// From and To are the dates of termFrom and termTo: courses that
	// start on those days anywhere (dayFrom, dayTo) count.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// Truncated: more courses matched than one call reads
	// (maxCourseFanout); Omitted counts those left out, the ones that
	// started longest ago.
	Truncated bool `json:"truncated,omitempty"`
	Omitted   int  `json:"omitted,omitempty"`
	// Excluded counts the user's courses the term left out;
	// ExcludedNames (detail full) names them.
	Excluded      int      `json:"excluded,omitempty"`
	ExcludedNames []string `json:"excludedNames,omitempty"`
	// Semester is the semester filter's label ("WiSe 2026/27");
	// SemesterMatch says how the kept courses matched it: by a name
	// (course or category) naming it, by their start date, or both.
	Semester      string `json:"semester,omitempty"`
	SemesterMatch string `json:"semesterMatch,omitempty"`
	// Teachers are the kept courses' teachers (Moodle's course contacts)
	// when the teacher filter was given.
	Teachers []courseTeachers `json:"teachers,omitempty"`
	// infos are the course details the filters read (by id), for the
	// teachers of an answer with detail full.
	infos map[int64]moodle.CourseInfo
	// Note says how to reach the other courses: when the current term
	// has none, or when the course cap left some out (capNote); and how
	// the semester filter matched.
	Note string `json:"note,omitempty"`
}

const emptyTermNote = "No course of the user is current (started and not ended; without an end date of its own, started at most 210 days ago). " +
	"Year-long or older courses need term \"all\" or termFrom and termTo (YYYY-MM-DD)."

// teacherNoneNote: the teacher filter matched no course; it never
// quotes the name given.
const teacherNoneNote = "No course has a teacher (Moodle's course contacts) whose name matches the teacher filter."

// noTeacherNote is teacherNoneNote with the way to the courses the term
// or semester left out.
func noTeacherNote(term string) string {
	switch term {
	case termAll:
		return teacherNoneNote
	case "semester":
		return teacherNoneNote + " Only the semester's courses were searched; without semester, term \"all\" searches every course."
	}
	return teacherNoneNote + " Only the term's courses were searched; term \"all\" searches every course."
}

// filter returns the term filter of the arguments; def is the tool's
// default term. zone is the user's zone, asked for only when a course is
// matched (after the first request, which reads it); ok false: no zone
// is known.
func (t termIn) filter(now time.Time, def string, zone func() (loc *time.Location, ok bool)) (func(moodle.Course) bool, termView, error) {
	if t.Semester != "" {
		if t.Term != "" || t.TermFrom != "" || t.TermTo != "" {
			return nil, termView{}, inputError("give semester or term or termFrom and termTo, not several")
		}
		// The semester itself is matched by narrow.
		return func(moodle.Course) bool { return true }, termView{Name: "semester"}, nil
	}
	if t.TermFrom != "" || t.TermTo != "" {
		from, err1 := time.Parse(time.DateOnly, t.TermFrom)
		to, err2 := time.Parse(time.DateOnly, t.TermTo)
		if err1 != nil || err2 != nil || to.Before(from) {
			return nil, termView{}, inputError("termFrom and termTo: two dates YYYY-MM-DD, termTo not before termFrom")
		}
		view := termView{Name: "dates", From: from.Format(time.DateOnly), To: to.Format(time.DateOnly)}
		var lo, hi int64
		set := false
		return func(c moodle.Course) bool {
			if !set {
				lo, hi = termBounds(from, to, zone)
				set = true
			}
			return c.StartDate >= lo && c.StartDate <= hi
		}, view, nil
	}
	name := t.Term
	if name == "" {
		name = def
	}
	n := now.Unix()
	// running is the time rule of the current term. A course the user
	// hid from the dashboard is never current; it is past unless its dates
	// show it running (then only term all or dates reach it).
	running := func(c moodle.Course) bool {
		if c.StartDate > n || c.EndDate > 0 && c.EndDate < n {
			return false
		}
		if c.StartDate == 0 || n-c.StartDate <= termDays*86400 {
			return true
		}
		return c.EndDate > 0 && !defaultEnd(c)
	}
	switch name {
	case termCurrent:
		return func(c moodle.Course) bool { return !bool(c.Hidden) && running(c) }, termView{Name: name}, nil
	case termFuture:
		return func(c moodle.Course) bool { return c.StartDate > n }, termView{Name: name}, nil
	case termPast:
		return func(c moodle.Course) bool {
			if bool(c.Hidden) {
				return c.StartDate == 0 || !running(c) && c.StartDate <= n
			}
			return !running(c) && c.StartDate <= n
		}, termView{Name: name}, nil
	case termAll:
		return func(moodle.Course) bool { return true }, termView{Name: name}, nil
	}
	return nil, termView{}, inputError("term: current, past, future or all")
}

// A term date (termFrom, termTo: YYYY-MM-DD) is matched against course
// start dates, which Moodle keeps at midnight of the course's zone: 1
// October in Berlin is 30 September 22:00 UTC. A term date is a day of
// the user's Moodle zone, inclusive: termTo 2026-09-30 ends at 23:59:59
// of that day there, so a course starting 1 October in the user's zone
// is not in it. Only when no zone is known does a term date cover its
// day in every time zone, from UTC+14 to UTC-12. (A since date of
// moodle_whats_new is the user's own day too.)
const (
	zoneAhead  = 14 * time.Hour
	zoneBehind = 12 * time.Hour
)

// termBounds are the first and the last second of a term from from to to
// (dates as UTC midnights): days of the user's zone, or of every zone
// when none is known.
func termBounds(from, to time.Time, zone func() (*time.Location, bool)) (lo, hi int64) {
	if zone != nil {
		if loc, ok := zone(); ok {
			end := dayStart(to.Year(), to.Month(), to.Day()+1, loc)
			return dayStart(from.Year(), from.Month(), from.Day(), loc).Unix(), end.Unix() - 1
		}
	}
	return dayFrom(from).Unix(), dayTo(to).Unix()
}

// dayFrom is the earliest instant of a date (UTC midnight) anywhere.
func dayFrom(d time.Time) time.Time { return d.Add(-zoneAhead) }

// dayTo is the last second of a date (UTC midnight) anywhere.
func dayTo(d time.Time) time.Time { return d.Add(24*time.Hour + zoneBehind - time.Second) }

// defaultEnd tells whether a course's end date is Moodle's default one,
// start + courseYear, within a day (summer time, a teacher who moved the
// start by a day).
func defaultEnd(c moodle.Course) bool {
	d := c.EndDate - c.StartDate - courseYear
	return d >= -86400 && d <= 86400
}

// termCourses are the courses of a call: the one given (checked, any
// term) or the user's courses in the term. The view counts (and with
// full names) the courses the term left out.
func (c *call) termCourses(courseID int64, t termIn, now time.Time, def string, full bool) ([]moodle.Course, termView, error) {
	keep, view, err := t.filter(now, def, c.knownZone)
	if err != nil {
		return nil, view, err
	}
	narrowing, err := courseFilterOf(t.Semester, t.Teacher)
	if err != nil {
		return nil, view, err
	}
	cs, err := c.courses(courseID)
	if err != nil {
		return nil, view, err
	}
	if courseID > 0 {
		return cs, termView{Name: "course"}, nil
	}
	out := make([]moodle.Course, 0, len(cs))
	for _, co := range cs {
		if keep(co) {
			out = append(out, co)
		}
	}
	out, _, err = c.narrow(out, narrowing, &view)
	if err != nil {
		return nil, view, err
	}
	for _, co := range cs {
		if slices.ContainsFunc(out, func(o moodle.Course) bool { return o.ID == co.ID }) {
			continue
		}
		view.Excluded++
		if full {
			view.ExcludedNames = append(view.ExcludedNames, cmp.Or(co.ShortName, co.FullName))
		}
	}
	switch {
	case len(out) == 0 && view.Name == termCurrent && view.Excluded > 0 && !narrowing.active():
		view.Note = emptyTermNote
	case len(out) == 0 && narrowing.teacher != "":
		view.Note = joinNote(view.Note, noTeacherNote(view.Name))
	}
	out, view.Omitted = capCourses(out)
	view.Truncated = view.Omitted > 0
	if view.Truncated {
		// The teachers name only the courses the answer kept.
		view.Teachers = slices.DeleteFunc(view.Teachers, func(ct courseTeachers) bool {
			return !slices.ContainsFunc(out, func(o moodle.Course) bool { return o.ID == ct.CourseID })
		})
		capText := capNote(view.Omitted)
		if view.Name == "semester" {
			capText = semesterCapNote(view.Omitted)
		}
		view.Note = joinNote(capText, view.Note)
	}
	return out, view, nil
}

// groupsCapNote is capNote for moodle_my_groups, which takes no term.
func groupsCapNote(omitted int) string {
	return "Only the " + strconv.Itoa(maxCourseFanout) + " courses that started last were read; " + strconv.Itoa(omitted) +
		" that started earlier were left out (give a courseId or course)."
}

// capNote says which courses a capped answer kept and how to reach the
// others.
func capNote(omitted int) string {
	return "Only the " + strconv.Itoa(maxCourseFanout) + " courses that started last were read; " + strconv.Itoa(omitted) +
		" that started earlier were left out (give a courseId, or a term or termFrom and termTo that match fewer courses)."
}

// semesterCapNote is capNote for a semester, which takes no term and no
// termFrom and termTo.
func semesterCapNote(omitted int) string {
	return "Only the " + strconv.Itoa(maxCourseFanout) + " courses that started last were read; " + strconv.Itoa(omitted) +
		" that started earlier were left out (give a courseId, or a teacher as well as the semester)."
}

// capCourses keeps the maxCourseFanout courses that started last, in
// their order, and returns how many it left out.
func capCourses(cs []moodle.Course) ([]moodle.Course, int) {
	if len(cs) <= maxCourseFanout {
		return cs, 0
	}
	byStart := slices.Clone(cs)
	slices.SortStableFunc(byStart, func(a, b moodle.Course) int { return cmp.Compare(b.StartDate, a.StartDate) })
	keep := map[int64]bool{}
	for _, co := range byStart[:maxCourseFanout] {
		keep[co.ID] = true
	}
	out := make([]moodle.Course, 0, maxCourseFanout)
	for _, co := range cs {
		if keep[co.ID] && len(out) < maxCourseFanout {
			out = append(out, co)
		}
	}
	return out, len(cs) - len(out)
}

// batch runs requests the site offers in one batch and returns the
// answers by position; a request for a function the site does not offer
// gets that error without a round trip.
func (c *call) batch(reqs []moodle.Req) ([]moodle.Res, error) {
	out := make([]moodle.Res, len(reqs))
	var send []moodle.Req
	var at []int
	for i, r := range reqs {
		if err := c.ws.Need(r.Function); err != nil {
			out[i] = moodle.Res{Function: r.Function, Err: err}
			continue
		}
		send = append(send, r)
		at = append(at, i)
	}
	res, err := c.run(send)
	if err != nil {
		return nil, err
	}
	for j, i := range at {
		out[i] = res[j]
	}
	return out, nil
}

// courseNames maps course ids to short names.
func courseNames(cs []moodle.Course) map[int64]string {
	m := make(map[int64]string, len(cs))
	for _, co := range cs {
		name := co.ShortName
		if name == "" {
			name = co.FullName
		}
		m[co.ID] = name
	}
	return m
}

// teacherRefusal turns Moodle's refusal of a teacher function into a
// clear public text.
func teacherRefusal(err error) error {
	me, ok := errors.AsType[*moodle.Error](err)
	if ok && (strings.Contains(me.Code, "nopermission") || strings.Contains(me.Code, "capability") ||
		strings.Contains(me.Code, "accessexception") || strings.Contains(me.Code, "requireloginerror")) {
		return inputError("Moodle refused: the token's user may not see other participants' submissions here " +
			"(a teacher or tutor role in this course is needed)")
	}
	return err
}

// stamp is a time to the minute in the user's zone, with its offset
// ("2026-12-15T00:00+01:00"; UTC ends in Z): deadlines need no seconds,
// and every character of an answer costs. The zone is the time's own
// location (zone.go).
type stamp time.Time

// minuteAt is a Unix time as a stamp in loc, nil for none.
func minuteAt(sec int64, loc *time.Location) *stamp {
	if sec <= 0 {
		return nil
	}
	s := stamp(time.Unix(sec, 0).In(loc))
	return &s
}

// Unix is the stamp's Unix time.
func (s stamp) Unix() int64 { return time.Time(s).Unix() }

// MarshalJSON writes the stamp to the minute.
func (s stamp) MarshalJSON() ([]byte, error) {
	return []byte(`"` + time.Time(s).Format("2006-01-02T15:04Z07:00") + `"`), nil
}

// ptr returns a pointer to v.
func ptr[T any](v T) *T { return &v }

// round2 rounds to two decimals.
func round2(v float64) float64 {
	if v < 0 {
		return -round2(-v)
	}
	return float64(int64(v*100+0.5)) / 100
}

// maxProblems caps the errors list of one answer.
const maxProblems = 20

// problems collect what a tool could not read, as fixed texts that name
// the course or item. An answer with any problem is incomplete: a failed
// read must never look like "nothing there".
type problems []string

// add notes a failed read of what.
func (p *problems) add(what string, err error) { p.note(what + ": " + PublicError(err)) }

// note adds a problem text.
func (p *problems) note(text string) {
	switch {
	case len(*p) < maxProblems:
		*p = append(*p, text)
	case len(*p) == maxProblems:
		*p = append(*p, "more reads failed")
	}
}

// any tells whether a read failed.
func (p problems) any() bool { return len(p) > 0 }

// courseNameProp takes a course by its short name, as users name it
// ("ALGO"), so no call to moodle_overview is needed for the id.
var courseNameProp = strProp("course short name (ALGO) instead of courseId", 1, 100)

// errNoCourse is the refusal of a course argument that is missing where
// a tool needs one course.
var errNoCourse = inputError("give courseId or course (the course's short name)")

// courseByName resolves the course argument: a short name, matched
// without case against the short names of the user's own courses the
// host allows, becomes the course id (one extra request).
// Without a name the id stays as given.
func (c *call) courseByName(id int64, name string) (int64, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return id, nil
	case id != 0:
		return 0, inputError("give courseId or course (its short name), not both")
	}
	res, err := c.one(moodle.UsersCoursesReq(c.ws.Info.UserID))
	if err != nil {
		return 0, err
	}
	var all []moodle.Course
	if err := moodle.Decode(res, &all); err != nil {
		return 0, err
	}
	var hits []int64
	short := map[int64]string{}
	for _, co := range all {
		if strings.EqualFold(strings.TrimSpace(co.ShortName), name) {
			hits = append(hits, co.ID)
			short[co.ID] = co.ShortName
		}
	}
	ok, err := c.allowedCourses(hits)
	if err != nil {
		return 0, err
	}
	switch len(ok) {
	case 0:
		return 0, inputError("no course of the user has this short name; moodle_overview lists them")
	case 1:
		return ok[0], nil
	}
	slices.Sort(ok)
	var names []string
	for _, id := range ok[:min(len(ok), 10)] {
		names = append(names, moodle.Clip(short[id], 100)+" (id "+strconv.FormatInt(id, 10)+")")
	}
	return 0, inputError("several courses of the user have this short name: " + strings.Join(names, ", ") + "; give courseId")
}
