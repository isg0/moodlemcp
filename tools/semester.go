// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// The semester and teacher filters narrow the user's courses the way
// people ask: "my courses this winter semester", "Prof. Müller's
// courses". A semester is matched against what the course's own names
// say (full name, short name, id number, category name) and only for a
// course whose names name no semester against its start date, an
// approximation (the window of German universities). The teachers are
// Moodle's course contacts (core_course_get_courses_by_field), read live
// and never stored.

// semester is a winter semester (October to March, named by the year it
// starts in) or a summer semester (April to September).
type semester struct {
	winter bool
	year   int
}

// String is the semester's usual German label: "WiSe 2026/27" or
// "SoSe 2026".
func (s semester) String() string {
	if s.winter {
		return "WiSe " + strconv.Itoa(s.year) + "/" + twoDigits((s.year+1)%100)
	}
	return "SoSe " + strconv.Itoa(s.year)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// window is the semester's first and last day (UTC dates).
func (s semester) window() (from, to time.Time) {
	if s.winter {
		return time.Date(s.year, time.October, 1, 0, 0, 0, 0, time.UTC), time.Date(s.year+1, time.March, 31, 0, 0, 0, 0, time.UTC)
	}
	return time.Date(s.year, time.April, 1, 0, 0, 0, 0, time.UTC), time.Date(s.year, time.September, 30, 0, 0, 0, 0, time.UTC)
}

// semesterWords are the season words and whether they name the winter
// semester. Fall is the winter semester that starts in its year, Spring
// the summer semester of its year.
var semesterWords = map[string]bool{
	"wintersemester": true, "wise": true, "ws": true, "winter": true, "fall": true, "autumn": true,
	"sommersemester": false, "sose": false, "ss": false, "sommer": false, "summer": false, "spring": false,
}

// semesterPattern finds a season word and a year (2026, 26, 2026/27,
// 26/27, 2026-27) not inside another word or number.
var semesterPattern = regexp.MustCompile(`(?i)(?:^|[^\p{L}\d])` +
	`(wintersemester|sommersemester|wise|sose|winter|sommer|summer|spring|autumn|fall|ws|ss)` +
	`\s*(?:semester\s*)?(\d{4}|\d{2})(?:\s*[/-]\s*(\d{4}|\d{2}))?(?:$|[^\d])`)

// semesterAt reads one match of semesterPattern; ok is false for a year
// pair that is not two years in a row or a year out of range.
func semesterAt(m []string) (semester, bool) {
	winter := semesterWords[strings.ToLower(m[1])]
	year := fullYear(m[2])
	if year < 2000 || year > 2099 {
		return semester{}, false
	}
	if m[3] != "" {
		next := fullYear(m[3])
		if !winter || next != year+1 {
			return semester{}, false
		}
	}
	return semester{winter: winter, year: year}, true
}

func fullYear(s string) int {
	n, _ := strconv.Atoi(s)
	if len(s) == 2 {
		n += 2000
	}
	return n
}

// parseSemester reads a semester label: the whole label must be one.
func parseSemester(label string) (semester, bool) {
	label = strings.TrimSpace(label)
	m := semesterPattern.FindStringSubmatch(label)
	if m == nil || strings.TrimSpace(m[0]) != label {
		return semester{}, false
	}
	return semesterAt(m)
}

// semestersIn are the semesters a text names, in order, once each.
func semestersIn(text string) []semester {
	var out []semester
	for _, m := range semesterPattern.FindAllStringSubmatch(text, -1) {
		if s, ok := semesterAt(m); ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// errSemester refuses a label that names no semester.
var errSemester = inputError("semester: a label such as WiSe 2026/27, SoSe 2026, WS26, SS26, Wintersemester 2026 or Fall 2026")

// Semester match kinds of termView.SemesterMatch.
const (
	matchName  = "name"
	matchDates = "dates"
	matchBoth  = "name and dates"
)

// semesterDatesNote says what a match by dates means.
const semesterDatesNote = "Courses whose names and category name no semester were matched by their start date " +
	"(winter semester October 1 to March 31, summer semester April 1 to September 30): an approximation."

// teacherFold makes names comparable: lower case, dots and extra spaces
// gone; translit writes umlauts and ß out (ü: ue), else they lose their
// marks (ü: u).
func teacherFold(s string, translit bool) string {
	r := strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss", "é", "e", "è", "e", "á", "a", "à", "a", "ó", "o", "í", "i", "ç", "c", ".", " ")
	if translit {
		r = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "á", "a", "à", "a", "ó", "o", "í", "i", "ç", "c", ".", " ")
	}
	return strings.Join(strings.Fields(r.Replace(strings.ToLower(s))), " ")
}

// teacherMatches tells whether any name holds the query (without case,
// with or without umlauts written out).
func teacherMatches(names []string, query string) bool {
	q, qt := teacherFold(query, false), teacherFold(query, true)
	if q == "" {
		return false
	}
	for _, n := range names {
		if strings.Contains(teacherFold(n, false), q) || strings.Contains(teacherFold(n, true), qt) {
			return true
		}
	}
	return false
}

// courseTeachers names the teachers of one course in an answer.
type courseTeachers struct {
	CourseID int64    `json:"courseId"`
	Course   string   `json:"course"`
	Names    []string `json:"names"`
}

// maxInfoIDs caps the courses of one core_course_get_courses_by_field
// request (its answer carries each course's summary and files).
const maxInfoIDs = 30

// courseInfos reads the courses' categories, contacts and format, in
// requests of maxInfoIDs courses (one batch). A site without the function
// is an error of its own (moodle's FeatureOff).
func (c *call) courseInfos(ids []int64) (map[int64]moodle.CourseInfo, error) {
	if err := c.ws.Need(moodle.FnCoursesByField); err != nil {
		return nil, err
	}
	var reqs []moodle.Req
	var asked [][]int64
	for chunk := range slices.Chunk(ids, maxInfoIDs) {
		reqs = append(reqs, moodle.CoursesByIDsReq(chunk))
		asked = append(asked, chunk)
	}
	res, err := c.run(reqs)
	if err != nil {
		return nil, err
	}
	out := map[int64]moodle.CourseInfo{}
	for i, r := range res {
		m, err := moodle.CourseInfos(r, asked[i])
		if err != nil {
			return nil, err
		}
		for id, ci := range m {
			out[id] = ci
		}
	}
	return out, nil
}

// courseFilter is the semester and teacher part of a course filter.
type courseFilter struct {
	sem     *semester
	teacher string
}

// courseFilterOf reads the semester and teacher arguments.
func courseFilterOf(sem, teacher string) (courseFilter, error) {
	var f courseFilter
	if strings.TrimSpace(sem) != "" {
		s, ok := parseSemester(sem)
		if !ok {
			return f, errSemester
		}
		f.sem = &s
	}
	f.teacher = strings.TrimSpace(teacher)
	if teacher != "" && teacherFold(f.teacher, false) == "" {
		return f, inputError("teacher: a name or part of one")
	}
	return f, nil
}

// active tells whether the filter narrows anything.
func (f courseFilter) active() bool { return f.sem != nil || f.teacher != "" }

// courseText is what a course's own names say about its semester.
func courseText(co moodle.Course, category string) string {
	return strings.Join([]string{co.FullName, co.ShortName, co.IDNumber, category}, " | ")
}

// narrow keeps the courses the filter matches, in their order, with the
// course details it read (by id; none when it needed none). The view learns the semester, how it was
// matched and (with the teacher filter) the teachers of the kept courses;
// a course's categories and contacts are read only where needed.
func (c *call) narrow(cs []moodle.Course, f courseFilter, view *termView) (kept []moodle.Course, infos map[int64]moodle.CourseInfo, err error) {
	infos = map[int64]moodle.CourseInfo{}
	if !f.active() {
		return cs, infos, nil
	}
	named := map[int64][]semester{}
	var need []int64
	for _, co := range cs {
		named[co.ID] = semestersIn(courseText(co, ""))
		if f.teacher != "" || f.sem != nil && len(named[co.ID]) == 0 {
			need = append(need, co.ID)
		}
	}
	if len(need) > 0 {
		infos, err = c.courseInfos(need)
		switch {
		case err == nil:
		case f.teacher != "":
			return nil, nil, err
		default:
			// Without category names the dates decide; the note says so.
			view.Note = joinNote(view.Note, "The course categories could not be read ("+PublicError(err)+").")
			infos = map[int64]moodle.CourseInfo{}
		}
	}
	byName, byDates := false, false
	for _, co := range cs {
		info := infos[co.ID]
		ok := true
		if f.sem != nil {
			sems := named[co.ID]
			if len(sems) == 0 {
				sems = semestersIn(info.CategoryName)
			}
			switch {
			case len(sems) > 0:
				ok = slices.Contains(sems, *f.sem)
				byName = byName || ok
			default:
				ok = startsIn(co, *f.sem)
				byDates = byDates || ok
			}
		}
		if ok && f.teacher != "" {
			ok = teacherMatches(info.Teachers(), f.teacher)
		}
		if !ok {
			continue
		}
		kept = append(kept, co)
		if f.teacher != "" {
			view.Teachers = append(view.Teachers, courseTeachers{CourseID: co.ID, Course: cmp.Or(co.ShortName, co.FullName),
				Names: clipNames(info.Teachers())})
		}
	}
	view.infos = infos
	if f.sem != nil {
		view.Semester = f.sem.String()
		switch {
		case byName && byDates:
			view.SemesterMatch = matchBoth
		case byDates:
			view.SemesterMatch = matchDates
		case byName:
			view.SemesterMatch = matchName
		}
		if byDates {
			view.Note = joinNote(view.Note, semesterDatesNote)
		}
	}
	return kept, infos, nil
}

// startsIn tells whether a course starts within the semester's window
// (its first and last day in any zone, as termFrom and termTo).
func startsIn(co moodle.Course, s semester) bool {
	if co.StartDate <= 0 {
		return false
	}
	from, to := s.window()
	return co.StartDate >= dayFrom(from).Unix() && co.StartDate <= dayTo(to).Unix()
}

// clipNames keeps at most 10 names of at most 200 characters.
func clipNames(names []string) []string {
	out := make([]string, 0, min(len(names), 10))
	for _, n := range names[:min(len(names), 10)] {
		out = append(out, moodle.Clip(n, 200))
	}
	return out
}

// joinNote adds a sentence to a note.
func joinNote(note, more string) string {
	if note == "" {
		return more
	}
	return note + " " + more
}

// teachersOf completes infos (read by narrow, maybe none) with the
// details of every course of cs, for the teachers of an answer with
// detail full. A failed read is a problem of the answer; the courses
// then name no teachers.
func (c *call) teachersOf(cs []moodle.Course, infos map[int64]moodle.CourseInfo, probs *problems) map[int64]moodle.CourseInfo {
	var need []int64
	for _, co := range cs {
		if _, ok := infos[co.ID]; !ok {
			need = append(need, co.ID)
		}
	}
	if len(need) == 0 {
		return infos
	}
	more, err := c.courseInfos(need)
	if err != nil {
		probs.add("teachers", err)
		return infos
	}
	for id, ci := range more {
		infos[id] = ci
	}
	return infos
}
