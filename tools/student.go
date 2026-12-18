// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/admission"
	"github.com/isg0/moodlemcp/moodle"
)

// moodle_overview

type overviewIn struct {
	termIn
	Days   int    `json:"days,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type overviewCourse struct {
	ID        int64  `json:"id"`
	ShortName string `json:"shortName"`
	FullName  string `json:"fullName"`
	// Role is the user's role in the course: student, tutor (non-editing
	// teacher), teacher (editing teacher or manager) or unknown.
	Role        string   `json:"role"`
	Due         int      `json:"due"`
	NeedsAction int      `json:"needsAction"`
	Grade       string   `json:"grade,omitempty"`
	Progress    *float64 `json:"progress,omitempty"`
	Start       *stamp   `json:"start,omitempty"`
	End         *stamp   `json:"end,omitempty"`
	// Teachers (detail full) are the course's contacts, names only.
	Teachers []string `json:"teachers,omitempty"`
}

type overviewCounts struct {
	Courses     int `json:"courses"`
	Due         int `json:"due"`
	NeedsAction int `json:"needsAction"`
	Overdue     int `json:"overdue"`
	Teaching    int `json:"teaching"`
	// OpenLater counts the quizzes open now that close after the window
	// or never (afterWindow): listed, but not due in the window.
	OpenLater int `json:"openLater"`
}

type overviewOut struct {
	zoned
	Term      termView         `json:"term"`
	Window    dueWindow        `json:"window"`
	Counts    overviewCounts   `json:"counts"`
	Courses   []overviewCourse `json:"courses"`
	Next      []dueItem        `json:"next"`
	Truncated bool             `json:"truncated,omitempty"`
	// Omitted counts the assignments and quizzes the cap left out.
	Omitted int `json:"omitted,omitempty"`
	// CompleteUntil and Note: the timeline was cut (see timelineNote).
	CompleteUntil *stamp   `json:"completeUntil,omitempty"`
	Note          string   `json:"note,omitempty"`
	Errors        []string `json:"errors,omitempty"`
	Incomplete    bool     `json:"incomplete,omitempty"`
	Stored        bool     `json:"stored"`
}

func (k *kit) overviewTool() *Tool {
	t := readTool(k, ToolOverview, "My Moodle at a glance",
		"Start here. The user's courses of this semester (or another term) with the user's role in each (student, tutor, teacher), how many deadlines each has in the next days, "+
			"how many still need the user's action, the course grade, and the next deadlines across all courses. Answers \"how many "+
			"courses am I in this semester\" and \"what is coming up\" in one call; moodle_due lists every item. The window also reaches "+
			"14 days back for overdue items; open quizzes that still need an attempt are listed even when they close later (afterWindow).",
		obj(termProps(termCurrent, map[string]any{
			"days":   intProp("deadline window in days ahead (default 7)", 1, maxDueDays),
			"detail": detailProp(),
		})),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnQuizzes, moodle.FnActionEvents, moodle.FnSubmissionStatus,
			moodle.FnQuizAttempts, moodle.FnQuizAttemptsOld, moodle.FnCourseGrades, moodle.FnCourseProfiles},
		func(c *call, in overviewIn) (any, error) {
			isFull := wantsFull(in.Detail)
			if in.Days < 0 || in.Days > maxDueDays {
				return nil, inputError("days: 1 to 60")
			}
			now := k.now().UTC()
			cs, view, err := c.termCourses(0, in.termIn, now, termCurrent, isFull)
			if err != nil {
				return nil, err
			}
			from, to := dayWindow(now, c.location(), defaultOverdueDays, cmp.Or(in.Days, defaultDueDays))
			var extra []moodle.Req
			if len(cs) > 0 {
				// The roles ride in the first batch: no extra round trip.
				extra = append(extra, moodle.CourseGradesReq(c.ws.Info.UserID))
				extra = append(extra, c.roleReqs(cs)...)
			}
			r, err := c.due(dueQuery{courses: cs, from: from, to: to, now: now, full: isFull, extra: extra})
			if err != nil {
				return nil, err
			}
			items, more, probs := r.items, r.extra, r.probs
			grades := map[int64]string{}
			if len(more) > 0 {
				if gs, err := moodle.CourseGrades(more[0]); err != nil {
					probs.add("course grades", err)
				} else {
					for _, g := range gs {
						grades[g.CourseID] = moodle.HTMLText(string(g.Grade))
					}
				}
			}
			// Every course gets a role: one without an answer is unknown.
			var roleRes []moodle.Res
			if len(more) > 1 {
				roleRes = more[1:]
			}
			roles := c.roles(cs, roleRes, &probs)
			var teachers map[int64][]string
			if isFull {
				teachers = c.overviewTeachers(cs, view, &probs)
			}
			out := overviewOut{Term: view, Window: window(from, to), Courses: []overviewCourse{}, Next: []dueItem{},
				Truncated: r.truncated, Omitted: r.omitted, CompleteUntil: r.completeUntil, Errors: probs, Incomplete: probs.any(),
				Note: dueNote(r)}
			for _, co := range cs {
				oc := overviewCourse{ID: co.ID, ShortName: co.ShortName, FullName: co.FullName, Role: roles[co.ID], Grade: grades[co.ID]}
				if oc.Grade == "-" {
					oc.Grade = ""
				}
				if isFull {
					oc.Progress, oc.Start, oc.End = co.Progress, c.at(co.StartDate), c.at(co.EndDate)
					oc.Teachers = teachers[co.ID]
				}
				oc.count(items)
				out.Courses = append(out.Courses, oc)
			}
			n := countDue(items)
			out.Counts = overviewCounts{Courses: len(cs), Due: n.Total, NeedsAction: n.NeedsAction, Overdue: n.Overdue, Teaching: n.Teaching,
				OpenLater: n.OpenLater}
			out.Note = joinNote(out.Note, c.openLaterNote(items, now))
			for _, it := range items {
				if !isFull && len(out.Next) >= maxNextItems {
					break
				}
				out.Next = append(out.Next, it)
			}
			if !isFull {
				conciseItems(out.Next) // the courses list names them
			}
			return out, nil
		})
	t.OutputSchema = outSchema[overviewOut](dueEnums, roleEnums)
	return t
}

// count adds the course's items to its counts; an item past the window
// (afterWindow) is listed, not due in it.
func (oc *overviewCourse) count(items []dueItem) {
	for _, it := range items {
		if it.CourseID != oc.ID {
			continue
		}
		if it.Status == "teaching" && oc.Role == moodle.RoleUnknown {
			// No role name: Moodle's grading summary shows the user
			// grades here; tutor is the smaller claim.
			oc.Role = moodle.RoleTutor
		}
		if it.AfterWindow {
			continue
		}
		oc.Due++
		if it.NeedsAction {
			oc.NeedsAction++
		}
	}
}

// openLaterNote says that the quizzes open now that close after the
// window (afterWindow) are not counted as due, and which days window of
// moodle_due reaches the last of them that has a deadline.
func (c *call) openLaterNote(items []dueItem, now time.Time) string {
	n, last := 0, time.Time{}
	for _, it := range items {
		if !it.AfterWindow {
			continue
		}
		n++
		if it.Due != nil && time.Time(*it.Due).After(last) {
			last = time.Time(*it.Due)
		}
	}
	if n == 0 {
		return ""
	}
	note := strconv.Itoa(n) + map[bool]string{true: " quiz is", false: " quizzes are"}[n == 1] +
		" open now but due after the window or never (afterWindow): counted in openLater, not in due."
	if last.IsZero() {
		return note
	}
	loc := c.location()
	t, l := now.In(loc), last.In(loc)
	days := int(dayStart(l.Year(), l.Month(), l.Day(), loc).Sub(dayStart(t.Year(), t.Month(), t.Day(), loc)).Hours()/24 + 0.5)
	if days < 1 || days > maxDueDays {
		return note
	}
	return note + " moodle_due with days " + strconv.Itoa(days) + " lists everything due until then."
}

// overviewTeachers names the teachers of the courses: from the course
// details the filters read, the others in one more read.
func (c *call) overviewTeachers(cs []moodle.Course, view termView, probs *problems) map[int64][]string {
	infos := maps.Clone(view.infos)
	if infos == nil {
		infos = map[int64]moodle.CourseInfo{}
	}
	out := map[int64][]string{}
	for id, info := range c.teachersOf(cs, infos, probs) {
		out[id] = clipNames(info.Teachers())
	}
	return out
}

// gradeBatch reads the grade items of every course in one batch, with
// more requests in front (the answers of more come first). The grades of
// a course that does not show them are Risky: Moodle likely refuses them,
// which would end a batch early.
func (c *call) gradeBatch(cs []moodle.Course, more ...moodle.Req) ([]moodle.Res, [][]moodle.GradeItem, []error, error) {
	reqs := append([]moodle.Req{}, more...)
	for _, co := range cs {
		r := moodle.GradeItemsReq(co.ID, c.ws.Info.UserID)
		r.Risky = co.ShowGrades != nil && !bool(*co.ShowGrades)
		reqs = append(reqs, r)
	}
	res, err := c.batch(reqs)
	if err != nil {
		return nil, nil, nil, err
	}
	items := make([][]moodle.GradeItem, len(cs))
	errs := make([]error, len(cs))
	for i := range cs {
		items[i], errs[i] = moodle.GradeItems(res[len(more)+i])
	}
	return res[:len(more)], items, errs, nil
}

// moodle_grade_summary

type gradeSumIn struct {
	termIn
	CourseID int64  `json:"courseId,omitempty"`
	Course   string `json:"course,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// total takes the course total item: a total that is no number (a Yes
// or No display, a letter) goes to TotalText.
func (gc *gradeCourse) total(g moodle.GradeItem) {
	gc.Total, gc.Rank, gc.Users = moodle.HTMLText(g.GradeFormatted), g.Rank, g.NumUsers
	if gc.Total != "-" && !strings.ContainsAny(gc.Total, "0123456789") {
		gc.TotalText, gc.Total = gc.Total, ""
	}
}

// leftOutItem is a graded item whose points are not added, and why.
type leftOutItem struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Reasons of leftOutItem.
const (
	leftNoMax = "no maximum shown by the course"
	leftScale = "scale"
	leftExam  = "exam range"
	leftRange = "no points range"
)

// gradeLine is one grade item (detail full): everything Moodle's user
// grade report shows of it.
type gradeLine struct {
	Name       string   `json:"name"`
	Type       string   `json:"type,omitempty"`
	Module     string   `json:"module,omitempty"`
	CMID       int64    `json:"cmid,omitempty"`
	Grade      string   `json:"grade,omitempty"`
	Points     *float64 `json:"points,omitempty"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
	Range      string   `json:"range,omitempty"`
	Percentage string   `json:"percentage,omitempty"`
	Letter     string   `json:"letter,omitempty"`
	Weight     *float64 `json:"weight,omitempty"`
	Average    string   `json:"average,omitempty"`
	Rank       *int     `json:"rank,omitempty"`
	Users      *int     `json:"users,omitempty"`
	Feedback   string   `json:"feedback,omitempty"`
	// FeedbackTruncated: the feedback was cut to fit.
	FeedbackTruncated bool   `json:"feedbackTruncated,omitempty"`
	GradedAt          *stamp `json:"gradedAt,omitempty"`
	// Role is what the item counts for by its name: bonus or exam.
	Role string `json:"role,omitempty"`
}

type gradeCourse struct {
	CourseID  int64    `json:"courseId"`
	Course    string   `json:"course"`
	Graded    int      `json:"graded"`
	Items     int      `json:"items"`
	Points    float64  `json:"points"`
	MaxGraded float64  `json:"maxGraded"`
	Percent   *float64 `json:"percent,omitempty"`
	MaxAll    float64  `json:"maxAll"`
	Total     string   `json:"total,omitempty"`
	// TotalText is a course total that is no number (a Yes or No
	// display, a letter): shown as Moodle formats it, never as points.
	TotalText string `json:"totalText,omitempty"`
	Rank      *int   `json:"rank,omitempty"`
	Users     *int   `json:"users,omitempty"`
	// Hidden counts the grade items whose grade is hidden from the user.
	Hidden int `json:"hidden,omitempty"`
	// LeftOut names graded items whose points do not add up, each with
	// its reason (no maximum shown, a scale, an exam range not starting
	// at 0, no range): they are not added, so the percentage stays true.
	// Percent counts every other grade from its minimum: (raw-min)/(max-min).
	LeftOut []leftOutItem `json:"leftOut,omitempty"`
	Lines   []gradeLine   `json:"lines,omitempty"`
	Error   string        `json:"error,omitempty"`
}

type gradeSumOut struct {
	zoned
	answerMeta
	Term       termView      `json:"term"`
	Courses    []gradeCourse `json:"courses"`
	Errors     []string      `json:"errors,omitempty"`
	Incomplete bool          `json:"incomplete,omitempty"`
	Stored     bool          `json:"stored"`
}

func (k *kit) gradeSummaryTool() *Tool {
	t := readTool(k, ToolGradeSum, "My grades per course",
		"Per course of this semester (or one course): how many activities are graded, the points so far against the maximum of "+
			"the graded ones (and of all), the percentage, the course total and rank where the course shows them. With detail full "+
			"every grade item: type, module, grade, range, percentage, letter, weight, average, rank, number of users, feedback "+
			"(\"what feedback did I get\"), graded date and role (bonus or exam, by its name). "+
			"Hidden grades are counted as hidden; a grade without a known maximum (an assignment's or quiz's comes from the activity), on a scale, "+
			"or an exam grade on a range not starting at 0, is in leftOut with its reason, not added. A total that is no number is totalText.",
		obj(termProps(termCurrent, map[string]any{"courseId": optionalCourseProp, "course": courseNameProp, "detail": detailProp()})),
		[]string{moodle.FnUsersCourses, moodle.FnGradeItems, moodle.FnAssignments, moodle.FnQuizzes},
		func(c *call, in gradeSumIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			cs, view, err := c.termCourses(in.CourseID, in.termIn, k.now().UTC(), termCurrent, isFull)
			if err != nil {
				return nil, err
			}
			_, items, errs, err := c.gradeBatch(cs)
			if err != nil {
				return nil, err
			}
			if err := c.fillMaxima(cs, items, errs); err != nil {
				return nil, err
			}
			out := gradeSumOut{Term: view, Courses: []gradeCourse{}}
			var probs problems
			for i, co := range cs {
				gc := gradeCourse{CourseID: co.ID, Course: co.ShortName}
				var above, span float64 // the grades and maxima counted from each minimum
				if errs[i] != nil {
					gc.Error = PublicError(errs[i])
					probs.add(co.ShortName+" grades", errs[i])
					out.Courses = append(out.Courses, gc)
					continue
				}
				for _, g := range items[i] {
					if g.GradeIsHidden {
						if g.ItemType != "course" && g.ItemType != "category" {
							gc.Hidden++
						}
						continue
					}
					if g.ItemType == "course" {
						gc.total(g)
						continue
					}
					if isFull {
						gc.Lines = append(gc.Lines, lineOf(g, c.location()))
					}
					if g.ItemType == "category" {
						continue
					}
					gc.Items++
					if g.GradeMax != nil {
						gc.MaxAll += *g.GradeMax
					}
					if g.GradeRaw == nil {
						continue
					}
					gc.Graded++
					if why := leftOutReason(g); why != "" {
						gc.LeftOut = append(gc.LeftOut, leftOutItem{Name: g.ItemName, Reason: why})
						continue
					}
					lo := ptrVal(g.GradeMin)
					gc.Points += *g.GradeRaw
					gc.MaxGraded += *g.GradeMax
					above += *g.GradeRaw - lo
					span += *g.GradeMax - lo
				}
				gc.Points, gc.MaxGraded, gc.MaxAll = round2(gc.Points), round2(gc.MaxGraded), round2(gc.MaxAll)
				if span > 0 {
					gc.Percent = ptr(round2(above / span * 100))
				}
				if gc.Total == "-" {
					gc.Total = ""
				}
				out.Courses = append(out.Courses, gc)
			}
			out.Errors, out.Incomplete = probs, probs.any()
			return out, nil
		})
	t.OutputSchema = outSchema[gradeSumOut](map[string][]string{"role": {admission.RoleBonus, admission.RoleExam}})
	return t
}

// leftOutReason tells why a graded item's points do not add up with
// others, or "" when they do: it needs a maximum above its minimum, no
// scale (Pass, Fail), and no exam range that does not start at 0 (a
// German 1.0 to 5.0, where less is better).
func leftOutReason(g moodle.GradeItem) string {
	lo := ptrVal(g.GradeMin)
	switch {
	case isScale(g):
		return leftScale
	case g.GradeMax == nil:
		return leftNoMax
	case *g.GradeMax <= 0 || *g.GradeMax <= lo:
		return leftRange
	case lo != 0 && admission.GradeItemRole(g.ItemName) == admission.RoleExam:
		return leftExam
	}
	return ""
}

// fillMaxima gives assignments and quizzes the maximum of the activity
// itself where the grade items carry none: Moodle sends grademin and
// grademax only when the course's user report shows the range column.
// The activities are read only when an item lacks its maximum; a failed
// read leaves the items as they are (left out without a maximum).
func (c *call) fillMaxima(cs []moodle.Course, items [][]moodle.GradeItem, errs []error) error {
	var ids []int64
	for i, co := range cs {
		if errs[i] != nil {
			continue
		}
		for _, g := range items[i] {
			if g.GradeMax == nil && (g.ItemModule == "assign" || g.ItemModule == "quiz") {
				ids = append(ids, co.ID)
				break
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	res, err := c.batch([]moodle.Req{moodle.AssignmentsReq(ids), moodle.ByCoursesReq(moodle.FnQuizzes, ids)})
	if err != nil {
		return err
	}
	maxOf := map[string]map[int64]float64{"assign": {}, "quiz": {}}
	if byCourse, err := moodle.AssignmentsByCourse(res[0]); err == nil {
		for _, as := range byCourse {
			for _, a := range as {
				if a.Grade > 0 { // a negative grade is a scale's id
					maxOf["assign"][a.ID] = a.Grade
				}
			}
		}
	}
	if qs, err := moodle.Activities(res[1]); err == nil {
		for _, q := range qs {
			if q.Grade > 0 {
				maxOf["quiz"][q.ID] = q.Grade
			}
		}
	}
	for i := range items {
		for j := range items[i] {
			g := &items[i][j]
			if m, ok := maxOf[g.ItemModule][g.ItemInstance]; ok && g.GradeMax == nil {
				g.GradeMax = ptr(m)
				if g.GradeMin == nil {
					g.GradeMin = ptr(0.0)
				}
			}
		}
	}
	return nil
}

// ptrVal is *p, or 0 for nil.
func ptrVal(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// lineOf is a grade item as a line of the full grade summary.
func lineOf(g moodle.GradeItem, loc *time.Location) gradeLine {
	l := gradeLine{Name: g.ItemName, Type: g.ItemType, Module: g.ItemModule, CMID: g.CMID, Grade: moodle.HTMLText(g.GradeFormatted),
		Points: g.GradeRaw, Min: g.GradeMin, Max: g.GradeMax, Range: g.RangeFormatted, Percentage: g.Percentage, Letter: g.Letter,
		Weight: g.WeightRaw, Average: g.Average, Rank: g.Rank, Users: g.NumUsers, Role: admission.GradeItemRole(g.ItemName)}
	if isScale(g) {
		l.Points = nil // a position on the scale, not points
	}
	l.Feedback, l.FeedbackTruncated = clipText(g.Feedback, 2000)
	if g.GradeDateGraded != nil {
		l.GradedAt = minuteAt(*g.GradeDateGraded, loc)
	}
	return l
}

// moodle_admission_progress

type admissionIn struct {
	termIn
	CourseID       int64           `json:"courseId,omitempty"`
	Course         string          `json:"course,omitempty"`
	Rule           *admission.Rule `json:"rule,omitempty"`
	Sheets         []string        `json:"sheets,omitempty"`
	IncludeQuizzes bool            `json:"includeQuizzes,omitempty"`
	Detail         string          `json:"detail,omitempty"`
}

type sheetLine struct {
	Title    string   `json:"title,omitempty"`
	Due      *stamp   `json:"due,omitempty"`
	Achieved *float64 `json:"achieved"`
	Max      *float64 `json:"max"`
	Result   string   `json:"result"`
	Expected bool     `json:"expected,omitempty"`
	// Closed: not handed in before the cut-off (result fail under a
	// per-sheet minimum or allowed fails, else not_handed_in).
	Closed bool `json:"closed,omitempty"`
	// Scale: graded on a scale, no points (result unknown).
	Scale bool `json:"scale,omitempty"`
	// Partial: some of the sheet's tasks are graded; Tasks (detail full)
	// are its tasks when each is an assignment of its own.
	Partial bool             `json:"partial,omitempty"`
	Tasks   []admission.Task `json:"tasks,omitempty"`
}

type admissionCourse struct {
	CourseID   int64                     `json:"courseId"`
	Course     string                    `json:"course"`
	RuleSource string                    `json:"ruleSource"`
	Rule       *admission.Rule           `json:"rule,omitempty"`
	State      admission.State           `json:"state"`
	Summary    string                    `json:"summary"`
	Combined   admission.Totals          `json:"combined"`
	PerSheet   *admission.PerSheetStatus `json:"perSheet,omitempty"`
	Groups     []admission.GroupStatus   `json:"groups,omitempty"`
	Sheets     []sheetLine               `json:"sheets"`
	Excluded   []string                  `json:"excluded,omitempty"`
	// ExcludedCount counts the sheets left out by their title (Excluded
	// names them with detail full).
	ExcludedCount int    `json:"excludedCount,omitempty"`
	Estimated     bool   `json:"estimated,omitempty"`
	Incomplete    bool   `json:"incomplete,omitempty"`
	Note          string `json:"note,omitempty"`
	Error         string `json:"error,omitempty"`
	// SheetQuizzes is the rule's quiz condition (its state is unknown:
	// the quiz results are not read).
	SheetQuizzes *admission.QuizStatus `json:"sheetQuizzes,omitempty"`
	// unreadable: the host's rule has a field this version does not read.
	unreadable bool
}

type admissionOut struct {
	zoned
	answerMeta
	Term       termView          `json:"term"`
	Courses    []admissionCourse `json:"courses"`
	Errors     []string          `json:"errors,omitempty"`
	Incomplete bool              `json:"incomplete,omitempty"`
	Stored     bool              `json:"stored"`
}

// unreadableRuleNote: the host's rule cannot be read whole, so the state
// is unknown (counting under the rest of the rule could claim a state the
// whole rule does not give).
const unreadableRuleNote = "the app's saved rule has a field this version does not read; the state is unknown until moodlemcp is updated"

// quizNote: the quiz condition of a rule is not read from Moodle.
const quizNote = "the sheets' quizzes are not read; check them in Moodle"

const noRuleNote = "No admission rule is known for this course. Ask the user for it (for example 50 percent of all sheet points, " +
	"or 50 percent on every sheet with one allowed fail) and call again with rule; never assume one."

var minSchema = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"value", "unit"},
	"properties": map[string]any{
		"value": map[string]any{"type": "number", "exclusiveMinimum": 0},
		"unit":  map[string]any{"type": "string", "enum": []string{"percent", "points"}},
	}}

// ruleSchema turns a spoken rule into JSON: "50 percent of all points"
// is combined, "half of each sheet, one may fail" is perSheet with
// allowedFails, "12 sheets" is expectedSheets.
var ruleSchema = map[string]any{"type": "object", "additionalProperties": false,
	"description": "the admission rule as the user stated it; at least one minimum",
	"properties": map[string]any{
		"combined":       withDesc(minSchema, "minimum over all sheets together"),
		"perSheet":       withDesc(minSchema, "minimum on each sheet"),
		"allowedFails":   intProp("sheets that may miss the per-sheet minimum (without one: score 0)", 0, admission.MaxSheets),
		"expectedSheets": intProp("sheets the term will have; unpublished ones count as open", 1, admission.MaxSheets),
		"groups": map[string]any{"type": "array", "maxItems": 6, "description": "minimums per exercise type, by title keyword or section type",
			"items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"name", "min"},
				"properties": map[string]any{
					"name":         map[string]any{"type": "string", "minLength": 1, "maxLength": 60},
					"match":        map[string]any{"type": "array", "maxItems": 8, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 40}},
					"exerciseType": map[string]any{"type": "string", "enum": []string{admission.TypeTheory, admission.TypePractical, admission.TypeLab}},
					"min":          minSchema,
				}}},
	}}

func withDesc(s map[string]any, desc string) map[string]any {
	out := make(map[string]any, len(s)+1)
	for k, v := range s {
		out[k] = v
	}
	out["description"] = desc
	return out
}

func (k *kit) admissionTool() *Tool {
	t := readTool(k, ToolAdmission, "Exam admission progress",
		"Where the user stands toward the exam admission (Zulassung) of a course from the points of the exercise sheets "+
			"(assignments): points so far, lost, still open, required and still needed, per-sheet passes and fails, and a state "+
			"(reached, reachable, missed, unknown). The rule comes from the rule argument (what the user said) or from the host "+
			"app's saved rule; moodlemcp never invents one, so without a rule it returns the points with state no_rule. "+
			"Sheets that only track the admission (Zulassung, Übungsschein, Vorrechnen) and the exam (Klausur) are left out; bonus "+
			"sheets add points only; a sheet not handed in before its cut-off is lost (closed).",
		obj(termProps(termCurrent, map[string]any{
			"courseId":       intProp("Moodle course id; required with rule", 1, 0),
			"course":         courseNameProp,
			"rule":           ruleSchema,
			"sheets":         map[string]any{"type": "array", "maxItems": 8, "items": strProp("title keyword", 1, 40), "description": "count only sheets whose title holds one of these words (for example Blatt, Sheet)"},
			"includeQuizzes": boolProp("count graded quizzes as sheets too (default only assignments)"),
			"detail":         detailProp(),
		})),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnGradeItems, moodle.FnSubmissionStatus, moodle.FnContents},
		func(c *call, in admissionIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			var inRule *admission.Rule
			if in.Rule != nil {
				if in.CourseID == 0 {
					return nil, inputError("a rule belongs to one course: give courseId or course with rule")
				}
				r, err := in.Rule.Normalize()
				if err != nil {
					return nil, inputError("rule: " + err.Error())
				}
				inRule = &r
			}
			return c.admission(in, inRule, k.now().UTC())
		})
	t.OutputSchema = outSchema[admissionOut](admissionEnums)
	return t
}

// admission reads the grades, assignments and closed sheets of the
// courses and computes each one's admission.
func (c *call) admission(in admissionIn, inRule *admission.Rule, now time.Time) (any, error) {
	isFull := wantsFull(in.Detail)
	cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, isFull)
	if err != nil {
		return nil, err
	}
	var probs problems
	// The rules first: a group by exercise type needs the course's sections.
	host := hostRules(c.p, c.s)
	acs := make([]admissionCourse, len(cs))
	rules := make([]*admission.Rule, len(cs))
	var typed []int
	for i, co := range cs {
		acs[i] = admissionCourse{CourseID: co.ID, Course: co.ShortName, RuleSource: "none"}
		rules[i] = inRule
		if inRule != nil {
			acs[i].RuleSource = "input"
		} else if host != nil {
			rules[i] = c.hostRule(host, co, &acs[i], &probs)
		}
		if rules[i] != nil && slices.ContainsFunc(rules[i].Groups, admission.Group.ByType) {
			typed = append(typed, i)
		}
	}
	var more []moodle.Req
	if len(cs) > 0 {
		more = append(more, moodle.AssignmentsReq(courseIDs(cs)))
	}
	for _, i := range typed {
		more = append(more, moodle.ContentsLightReq(cs[i].ID))
	}
	head, items, errs, err := c.gradeBatch(cs, more...)
	if err != nil {
		return nil, err
	}
	types := make([]map[modKey]string, len(cs))
	for j, i := range typed {
		types[i] = sectionTypes(head[1+j])
		if types[i] == nil {
			probs.note(cs[i].ShortName + ": the sections could not be read, so the groups by exercise type take no sheets")
		}
	}
	assigns := map[int64]moodle.Assignment{}
	if len(head) > 0 {
		if byCourse, err := moodle.AssignmentsByCourse(head[0]); err != nil {
			// Without them due dates and maximums of sheets without a
			// grade item are missing.
			probs.add("assignments", err)
		} else {
			for _, list := range byCourse {
				for _, a := range list {
					assigns[a.ID] = a
				}
			}
		}
	}
	closed := c.closedSheets(cs, items, errs, assigns, now, &probs)
	out := admissionOut{Term: view, Courses: []admissionCourse{}}
	for i, co := range cs {
		ac, rule := acs[i], rules[i]
		if errs[i] != nil {
			ac.Error = PublicError(errs[i])
			probs.add(co.ShortName+" grades", errs[i])
			ac.State, ac.Sheets, ac.Combined.State = admission.Unknown, []sheetLine{}, admission.Unknown
			out.Courses = append(out.Courses, ac)
			continue
		}
		sheets, dues := sheetsOf(co.ID, items[i], assigns, closed, types[i], in.Sheets, in.IncludeQuizzes, c.location())
		st := admission.Compute(rule, sheets)
		if ac.unreadable {
			// The host's rule has a field this version does not read.
			st.State, st.Combined.State = admission.Unknown, admission.Unknown
		}
		fillAdmission(&ac, rule, st, dues, isFull)
		out.Courses = append(out.Courses, ac)
	}
	out.Errors, out.Incomplete = probs, probs.any()
	return out, nil
}

// hostRule reads the app's saved rule of a course; a read that failed or
// a rule that is invalid is named in the course and in probs.
func (c *call) hostRule(host AdmissionRules, co moodle.Course, ac *admissionCourse, probs *problems) *admission.Rule {
	r, err := host.AdmissionRule(c.ctx, co.ID)
	switch {
	case errors.Is(err, admission.ErrUnknownField):
		ac.RuleSource, ac.unreadable = "host", true
		ac.Note = unreadableRuleNote
		probs.note(co.ShortName + ": " + unreadableRuleNote)
	case err != nil:
		ac.Note = "the app could not read its saved admission rule"
		probs.note(co.ShortName + ": the app could not read its saved admission rule")
	case r != nil:
		if nr, err := r.Normalize(); err == nil {
			ac.RuleSource = "host"
			return &nr
		}
		ac.Note = "the app's saved rule is invalid"
		probs.note(co.ShortName + ": the app's saved admission rule is invalid")
	}
	return nil
}

// fillAdmission puts a course's computed status into its answer.
func fillAdmission(ac *admissionCourse, rule *admission.Rule, st admission.Status, dues map[int64]*stamp, isFull bool) {
	ac.Rule, ac.State, ac.Combined, ac.PerSheet = rule, st.State, st.Combined, st.PerSheet
	ac.Estimated, ac.Incomplete = st.Estimated, st.Incomplete
	if len(st.Groups) > 0 {
		ac.Groups = st.Groups
	}
	if len(st.Excluded) > 0 {
		ac.Excluded, ac.ExcludedCount = st.Excluded, len(st.Excluded)
	}
	ac.Summary = admissionSummary(st, rule != nil)
	if st.SheetQuizzes != nil {
		ac.SheetQuizzes = st.SheetQuizzes
		ac.Note = strings.TrimSpace(ac.Note + " " + quizNote)
	}
	if rule == nil && ac.Note == "" {
		ac.Note = noRuleNote
	}
	if n := len(st.Excluded); n > 0 {
		ac.Note = strings.TrimSpace(ac.Note + " " + excludedNote(n))
	}
	if !isFull {
		// Concise: the summary says the rest; the rule is the caller's own.
		ac.Rule, ac.PerSheet, ac.Excluded = nil, nil, nil
	}
	ac.Sheets = []sheetLine{}
	for _, s := range st.Sheets {
		if !isFull && (s.Expected || s.Result == admission.ResultPass || s.Result == admission.ResultBonus) {
			continue
		}
		line := sheetLine{Title: s.Title, Due: dues[s.ID], Achieved: s.Achieved, Max: s.Max,
			Result: s.Result, Expected: s.Expected, Closed: s.Closed, Scale: s.Scale, Partial: s.Partial}
		if isFull {
			line.Tasks = s.Tasks
		}
		ac.Sheets = append(ac.Sheets, line)
	}
}

// sheetsOf turns a course's grade items into sheets: assignment items (and
// quiz items when asked), joined with the assignments for due dates and
// for a maximum where the grade item has none, in due order.
func sheetsOf(courseID int64, items []moodle.GradeItem, assigns map[int64]moodle.Assignment, closed map[int64]bool,
	types map[modKey]string, words []string, quizzes bool, loc *time.Location,
) ([]admission.Sheet, map[int64]*stamp) {
	var rows []sheetRow
	dues := map[int64]*stamp{}
	seen := map[int64]bool{}
	match := func(title string) bool {
		if len(words) == 0 {
			return true
		}
		t := strings.ToLower(title)
		for _, w := range words {
			if w = strings.ToLower(strings.TrimSpace(w)); w != "" && strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	for _, g := range items {
		counted := g.ItemModule == "assign" || quizzes && g.ItemModule == "quiz"
		if g.ItemType != "mod" || !counted || !match(g.ItemName) {
			continue
		}
		s := admission.Sheet{ID: g.ID, Title: g.ItemName, Hidden: bool(g.GradeIsHidden), Scale: isScale(g),
			CourseID: courseID, Type: types[modKey{g.ItemModule, g.ItemInstance}]}
		// Points count from the item's minimum: a sheet graded at its
		// minimum (or below) earned nothing.
		lo := ptrVal(g.GradeMin)
		if g.GradeMax != nil {
			s.Max = ptr(*g.GradeMax - lo)
		}
		if !s.Hidden && g.GradeRaw != nil {
			s.Achieved = ptr(max(0, *g.GradeRaw-lo))
		}
		var due int64
		if g.ItemModule == "assign" {
			if a, ok := assigns[g.ItemInstance]; ok && a.Course == courseID {
				seen[a.ID] = true
				due = a.DueDate
				s.Closed = closed[a.ID]
				if s.Max == nil && a.Grade > 0 {
					s.Max = ptr(a.Grade)
				}
			}
		}
		if s.Max != nil && *s.Max <= 0 {
			s.Max = nil
		}
		rows = append(rows, sheetRow{s, due})
		dues[s.ID] = minuteAt(due, loc)
	}
	// Assignments with points that have no grade item the user may see.
	for _, a := range assigns {
		if a.Course != courseID || seen[a.ID] || a.Grade <= 0 || !match(a.Name) {
			continue
		}
		s := admission.Sheet{ID: -a.ID, Title: a.Name, Max: ptr(a.Grade), Closed: closed[a.ID],
			CourseID: courseID, Type: types[modKey{"assign", a.ID}]}
		rows = append(rows, sheetRow{s, a.DueDate})
		dues[s.ID] = minuteAt(a.DueDate, loc)
	}
	rows = groupTasks(rows, dues)
	slices.SortStableFunc(rows, func(a, b sheetRow) int {
		ad, bd := a.due, b.due
		if ad == 0 {
			ad = 1 << 62
		}
		if bd == 0 {
			bd = 1 << 62
		}
		return cmp.Or(cmp.Compare(ad, bd), cmp.Compare(a.s.Title, b.s.Title))
	})
	out := make([]admission.Sheet, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.s)
	}
	return out, dues
}

// modKey names an activity by its module and instance, as a grade item
// does.
type modKey struct {
	mod      string
	instance int64
}

// sectionTypes maps each activity of a course's sections to the exercise
// type its section names; nil when the sections could not be read.
func sectionTypes(r moodle.Res) map[modKey]string {
	secs, err := moodle.DecodeSections(r)
	if err != nil {
		return nil
	}
	out := map[modKey]string{}
	for _, sec := range secs {
		t := admission.ExerciseTypeOf(sec.Name)
		if t == "" {
			continue
		}
		for _, m := range sec.Modules {
			out[modKey{m.ModName, m.Instance}] = t
		}
	}
	return out
}

// sheetRow is a sheet with its due date, for the order.
type sheetRow struct {
	s   admission.Sheet
	due int64
}

// groupTasks makes the assignments that are tasks of one sheet ("Blatt
// 3, Aufgabe 1", "Aufgabe 3.2"; two or more of the same sheet) one sheet
// with the tasks' points: graded when every task is, partly graded while
// some are (the others' maximum stays open), its maximum the sum when
// every task's is known, hidden or on a scale when a task is. A task not
// handed in before its cut-off counts with no points. The sheet keeps the
// first task's id and the earliest due date.
func groupTasks(rows []sheetRow, dues map[int64]*stamp) []sheetRow {
	byNum := map[int][]int{}
	var order []int
	for i, r := range rows {
		if n, _, ok := admission.SheetTask(r.s.Title); ok {
			if byNum[n] == nil {
				order = append(order, n)
			}
			byNum[n] = append(byNum[n], i)
		}
	}
	drop := map[int]bool{}
	var made []sheetRow
	for _, n := range order {
		idx := byNum[n]
		if len(idx) < 2 {
			continue
		}
		first := rows[idx[0]]
		sh := admission.Sheet{ID: first.s.ID, Title: "Sheet " + strconv.Itoa(n), CourseID: first.s.CourseID, Type: first.s.Type}
		due, dueID := first.due, first.s.ID
		var top, got, pending float64
		maxKnown, graded, open, closed := true, 0, 0, 0
		for _, i := range idx {
			drop[i] = true
			t := rows[i].s
			_, label, _ := admission.SheetTask(t.Title)
			task := admission.Task{Label: label, Title: t.Title, Max: t.Max, Achieved: t.Achieved}
			if t.Closed && t.Achieved == nil && !t.Hidden {
				task.Achieved = ptr(0.0)
				closed++
			}
			sh.Tasks = append(sh.Tasks, task)
			sh.Hidden = sh.Hidden || t.Hidden
			sh.Scale = sh.Scale || t.Scale
			if t.Max == nil {
				maxKnown = false
			} else {
				top += *t.Max
			}
			if task.Achieved != nil && !t.Hidden {
				got += *task.Achieved
				graded++
			} else if !t.Hidden {
				open++
				if t.Max != nil {
					pending += *t.Max
				}
			}
			if d := rows[i].due; d > 0 && (due == 0 || d < due) {
				due, dueID = d, t.ID
			}
		}
		if maxKnown {
			sh.Max = ptr(top)
		}
		switch {
		case closed == len(idx):
			sh.Closed = true
		case graded > 0 && open == 0:
			sh.Achieved = ptr(got)
		case graded > 0:
			sh.Achieved, sh.Partial, sh.Pending = ptr(got), true, pending
		}
		dues[sh.ID] = dues[dueID]
		made = append(made, sheetRow{sh, due})
	}
	if len(made) == 0 {
		return rows
	}
	out := make([]sheetRow, 0, len(rows)-len(drop)+len(made))
	for i, r := range rows {
		if !drop[i] {
			out = append(out, r)
		}
	}
	return append(out, made...)
}

// closedSheets finds the assignments that can no longer be handed in and
// were not: no grade (none read, none hidden), the cut-off passed, Moodle
// lets the user neither submit nor edit (its own check, with extensions
// and overrides), and neither the user's nor the group's submission is
// submitted. An assignment without submissions (offline) is never
// closed. Their status is read in one batch, at most maxStatusPerCall; a
// status that cannot be read leaves the sheet open and goes to probs, as
// does a check that could not run or was cut short.
func (c *call) closedSheets(cs []moodle.Course, items [][]moodle.GradeItem, errs []error,
	assigns map[int64]moodle.Assignment, now time.Time, probs *problems,
) map[int64]bool {
	closed := map[int64]bool{}
	cands := closedCandidates(cs, items, errs, assigns, now)
	switch {
	case len(cands) == 0:
		return closed
	case !c.ws.Has(moodle.FnSubmissionStatus):
		probs.note("sheets past their cut-off were not checked for a submission (the site does not offer it); they count as open")
		return closed
	case len(cands) > maxStatusPerCall:
		probs.note(fmt.Sprintf("only the %d sheets with the latest cut-off were checked for a submission; %d older ones count as open",
			maxStatusPerCall, len(cands)-maxStatusPerCall))
		cands = cands[:maxStatusPerCall]
	}
	reqs := make([]moodle.Req, len(cands))
	for i, a := range cands {
		reqs[i] = moodle.SubmissionStatusReq(a.ID)
	}
	res, err := c.batch(reqs)
	if err != nil {
		probs.add("submission status", err)
		return closed
	}
	for i, a := range cands {
		var st moodle.StatusWithSummary
		if err := moodle.Decode(res[i], &st); err != nil {
			probs.add("status of "+a.Name, err)
			continue
		}
		if la := st.LastAttempt; la != nil && la.SubmissionsEnabled != nil && !bool(*la.SubmissionsEnabled) {
			continue // handed in on paper or not at all: nothing to miss online
		}
		if notHandedIn(st, now) {
			closed[a.ID] = true
		}
	}
	return closed
}

// closedCandidates are the ungraded assignments of the courses read whose
// cut-off has passed, latest cut-off first.
func closedCandidates(cs []moodle.Course, items [][]moodle.GradeItem, errs []error,
	assigns map[int64]moodle.Assignment, now time.Time,
) []moodle.Assignment {
	inTerm, graded := map[int64]bool{}, map[int64]bool{}
	for i, co := range cs {
		if errs[i] != nil {
			continue // no grades read: nothing is known of this course
		}
		inTerm[co.ID] = true
		for _, g := range items[i] {
			if g.ItemModule == "assign" && (g.GradeRaw != nil || g.GradeIsHidden) {
				graded[g.ItemInstance] = true
			}
		}
	}
	var cands []moodle.Assignment
	for _, a := range assigns {
		if inTerm[a.Course] && !graded[a.ID] && a.CutoffDate > 0 && now.Unix() > a.CutoffDate {
			cands = append(cands, a)
		}
	}
	slices.SortFunc(cands, func(a, b moodle.Assignment) int {
		return cmp.Or(cmp.Compare(b.CutoffDate, a.CutoffDate), cmp.Compare(a.ID, b.ID))
	})
	return cands
}

// notHandedIn tells from a submission status that the sheet is lost: no
// extension still running, Moodle lets the user neither submit nor edit,
// and neither the user's nor the group's submission is submitted.
func notHandedIn(st moodle.StatusWithSummary, now time.Time) bool {
	la := st.LastAttempt
	if la == nil {
		return true
	}
	if la.ExtensionDueDate != nil && *la.ExtensionDueDate >= now.Unix() || bool(la.CanSubmit) || bool(la.CanEdit) {
		return false
	}
	for _, sub := range []*moodle.Submission{la.Submission, la.TeamSubmission} {
		if sub != nil && sub.Status == "submitted" {
			return false
		}
	}
	return true
}

// excludedNote says that n sheets were left out by their title.
func excludedNote(n int) string {
	what := "1 sheet was"
	if n != 1 {
		what = strconv.Itoa(n) + " sheets were"
	}
	return what + " left out by their title (an admission tracker or the exam); detail full names them."
}

// admissionSummary is one sentence for the user.
func admissionSummary(st admission.Status, withRule bool) string {
	t := st.Combined
	graded, open, hidden, closed := 0, 0, 0, 0
	for _, s := range st.Sheets {
		switch {
		case s.Bonus:
		case s.Hidden:
			hidden++
		case s.Graded:
			graded++
		case s.Closed:
			closed++
		default:
			open++
		}
	}
	s := fmt.Sprintf("%s of %s points so far on %d graded sheets; %s points still open on %d sheets", num(t.Achieved), num(t.Total), graded, num(t.Open), open)
	if closed == 1 {
		s += "; 1 sheet closed without a submission (its points are lost)"
	} else if closed > 1 {
		s += fmt.Sprintf("; %d sheets closed without a submission (their points are lost)", closed)
	}
	if hidden > 0 {
		s += fmt.Sprintf("; %d sheets with a hidden grade", hidden)
	}
	switch {
	case !withRule && closed > 0:
		return s + "; no admission rule known. If this course collects sheets outside Moodle, ignore the lost points."
	case !withRule:
		return s + "; no admission rule known."
	case t.Required != nil:
		s += fmt.Sprintf("; admission needs %s points, %s still needed", num(*t.Required), num(*t.Needed))
	}
	if ps := st.PerSheet; ps != nil {
		s += fmt.Sprintf("; per sheet %d passed, %d failed of %d allowed", ps.Passed, ps.Failed, ps.AllowedFails)
	}
	return s + "; state " + string(st.State) + "."
}

func num(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}
