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
	"unicode"
	"unicode/utf8"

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

// window is the semester in loc, half open: from its first instant (the
// start of October 1 or April 1) up to, not including, the first instant
// of the next semester. Adjacent semesters share no instant, so a course
// start lies in one of them only.
func (s semester) window(loc *time.Location) (from, end time.Time) {
	if s.winter {
		return dayStart(s.year, time.October, 1, loc), dayStart(s.year+1, time.April, 1, loc)
	}
	return dayStart(s.year, time.April, 1, loc), dayStart(s.year, time.October, 1, loc)
}

// semesterWords are the season words and whether they name the winter
// semester. Fall is the winter semester that starts in its year, Spring
// the summer semester of its year.
var semesterWords = map[string]bool{
	"wintersemester": true, "wise": true, "ws": true, "winter": true, "fall": true, "autumn": true,
	"sommersemester": false, "sose": false, "ss": false, "sommer": false, "summer": false, "spring": false,
}

// semesterPattern finds a season word and a year (2026, 26, 2026/27,
// 26/27, 2026-27) not followed by another digit. That the season word
// starts no inside of a word or number is checked apart (semesterMatches):
// Go's regexp has no look-behind, and a pattern that took the character
// before the word would eat the separator another semester needs
// ("WS25/SS26").
var semesterPattern = regexp.MustCompile(`(?i)` +
	`(wintersemester|sommersemester|wise|sose|winter|sommer|summer|spring|autumn|fall|ws|ss)` +
	`\s*(?:semester\s*)?(\d{4}|\d{2})(?:\s*[/-]\s*(\d{4}|\d{2}))?(?:$|[^\d])`)

// semesterMatches are the matches of semesterPattern in text whose
// season word starts a word (the text's start or after a character that
// is no letter or digit), as submatch strings.
func semesterMatches(text string) [][]string {
	var out [][]string
	for _, m := range semesterPattern.FindAllStringSubmatchIndex(text, -1) {
		if !startsWord(text, m[0]) {
			continue
		}
		sub := make([]string, len(m)/2)
		for k := range sub {
			if m[2*k] >= 0 {
				sub[k] = text[m[2*k]:m[2*k+1]]
			}
		}
		out = append(out, sub)
	}
	return out
}

// startsWord tells whether text[at:] starts a word: at the start or after
// a character that is no letter or digit.
func startsWord(text string, at int) bool {
	if at == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(text[:at])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// semesterAt reads one match of semesterPattern; ok is false for a year
// out of range. A year pair that is not two years in a row of a winter
// semester refuses the match when strict (a label the user gave); in a
// course's names the pair is dropped and the first year stands
// ("INF-WS25-01" is the winter semester 2025/26, "SS2026-10" the summer
// semester 2026).
func semesterAt(m []string, strict bool) (semester, bool) {
	winter := semesterWords[strings.ToLower(m[1])]
	year := fullYear(m[2])
	if year < 2000 || year > 2099 {
		return semester{}, false
	}
	if m[3] != "" && strict {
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
	return semesterAt(m, true)
}

// semestersIn are the semesters a text names, in order, once each.
func semestersIn(text string) []semester {
	var out []semester
	for _, m := range semesterMatches(text) {
		if s, ok := semesterAt(m, false); ok && !slices.Contains(out, s) {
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
	"(winter semester October 1 to March 31, summer semester April 1 to September 30, in the user's time zone): an approximation."

// teacherFold makes names comparable: lower case, dots and extra spaces
// gone; translit writes umlauts and ß out (ü: ue), else they lose their
// marks (ü: u).
func teacherFold(s string, translit bool) string {
	return strings.Join(teacherWords(s, translit), " ")
}

// teacherTitles are academic and courtesy titles (not those that are
// also given names, as Phil or Jun); a name is matched without them ("Prof. Müller" finds "Prof. Dr. Ada Müller" and "Ada
// Müller" alike).
var teacherTitles = map[string]bool{
	"prof": true, "professor": true, "professorin": true, "dr": true, "phd": true, "habil": true, "dipl": true, //nolint:misspell // German title: Professorin
	"ing": true, "rer": true, "nat": true, "med": true, "pd": true, "apl": true,
	"mr": true, "mrs": true, "ms": true, "msc": true, "bsc": true, "herr": true, "frau": true,
}

// teacherWords are a name's words, folded as teacherFold folds them,
// split at every character that is no letter or digit (dots, commas,
// hyphens), titles left out.
func teacherWords(s string, translit bool) []string {
	r := strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss", "é", "e", "è", "e", "á", "a", "à", "a", "ó", "o", "í", "i", "ç", "c")
	if translit {
		r = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "á", "a", "à", "a", "ó", "o", "í", "i", "ç", "c")
	}
	words := strings.FieldsFunc(r.Replace(strings.ToLower(s)), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) })
	return slices.DeleteFunc(words, func(w string) bool { return teacherTitles[w] })
}

// teacherMatches tells whether any name holds the query: every word of
// the query starts a word of the name, in any order ("Müller, Ada"
// finds "Ada Müller"; "Ott" does not find "Scott"), without case, titles
// and with or without umlauts written out.
func teacherMatches(names []string, query string) bool {
	q, qt := teacherWords(query, false), teacherWords(query, true)
	if len(q) == 0 {
		return false
	}
	for _, n := range names {
		if wordPrefixes(teacherWords(n, false), q) || wordPrefixes(teacherWords(n, true), qt) {
			return true
		}
	}
	return false
}

// wordPrefixes tells whether every query word starts one of the words.
func wordPrefixes(words, query []string) bool {
	for _, q := range query {
		if !slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, q) }) {
			return false
		}
	}
	return true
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
	if sem != "" {
		s, ok := parseSemester(sem)
		if !ok {
			return f, errSemester
		}
		f.sem = &s
	}
	f.teacher = strings.TrimSpace(teacher)
	if teacher != "" && teacherFold(f.teacher, false) == "" {
		return f, inputError("teacher: a name or part of one (titles alone match nobody)")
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
				ok = startsIn(co, *f.sem, c.location())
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

// startsIn tells whether a course starts within the semester's window in
// the user's zone loc. The window is half open, so a course start lies in
// one semester only (a window that covered its days in every zone, as
// termFrom and termTo do, would overlap the next semester by two days).
func startsIn(co moodle.Course, s semester, loc *time.Location) bool {
	if co.StartDate <= 0 {
		return false
	}
	from, end := s.window(loc)
	return co.StartDate >= from.Unix() && co.StartDate < end.Unix()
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
