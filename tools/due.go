// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// dueItem is one thing with a deadline: an assignment (an exercise
// sheet), a quiz or another activity of Moodle's timeline.
type dueItem struct {
	Kind string `json:"kind"`
	// ID and Course (detail full): the concise answer names the item by
	// cmid and the course once in courseNames.
	ID       int64  `json:"id,omitempty"`
	CMID     int64  `json:"cmid,omitempty"`
	CourseID int64  `json:"courseId"`
	Course   string `json:"course,omitempty"`
	Name     string `json:"name"`
	Due      *stamp `json:"due,omitempty"`
	// Status: assignments not_submitted, draft, submitted, graded,
	// reopened, closed (the cut-off passed), teaching (the user grades
	// it), unknown (not readable; it needs action until known); quizzes not_attempted, in_progress, attempted; other
	// activities open.
	Status      string `json:"status"`
	NeedsAction bool   `json:"needsAction"`
	Overdue     bool   `json:"overdue,omitempty"`
	// AfterWindow: a quiz open now whose deadline is after the window, or
	// that has none; it is listed because it still needs an attempt.
	AfterWindow bool `json:"afterWindow,omitempty"`
	// MaxPoints is the item's maximum grade; Scale: an assignment graded
	// on a scale, without points.
	MaxPoints *float64 `json:"maxPoints,omitempty"`
	Scale     bool     `json:"scale,omitempty"`
	Grade     string   `json:"grade,omitempty"`
	// Teacher counts (status teaching).
	Participants *int64 `json:"participants,omitempty"`
	Submitted    *int64 `json:"submitted,omitempty"`
	NeedsGrading *int64 `json:"needsGrading,omitempty"`
	// Detail full.
	Opens      *stamp `json:"opens,omitempty"`
	Cutoff     *stamp `json:"cutoff,omitempty"`
	Extension  *stamp `json:"extension,omitempty"`
	HandInStep bool   `json:"handInStep,omitempty"`
	Attempts   *int   `json:"attempts,omitempty"`
	Allowed    *int64 `json:"attemptsAllowed,omitempty"`
	// Unlimited: a quiz without an attempts limit (Moodle's 0).
	Unlimited bool   `json:"unlimitedAttempts,omitempty"`
	Action    string `json:"action,omitempty"`
	URL       string `json:"url,omitempty"`
}

// dueCounts sum up a list of due items.
type dueCounts struct {
	Total        int `json:"total"`
	NeedsAction  int `json:"needsAction"`
	NotSubmitted int `json:"notSubmitted"`
	Drafts       int `json:"drafts"`
	Submitted    int `json:"submitted"`
	Overdue      int `json:"overdue"`
	Assignments  int `json:"assignments"`
	Quizzes      int `json:"quizzes"`
	Other        int `json:"other"`
	Teaching     int `json:"teaching"`
	// OpenLater counts the listed quizzes open now whose deadline is
	// after the window, or that have none (afterWindow): they are not
	// due in the window and counted here only, as moodle_overview does.
	OpenLater int `json:"openLater"`
}

func countDue(items []dueItem) dueCounts {
	var n dueCounts
	for _, it := range items {
		if it.AfterWindow {
			n.OpenLater++
			continue
		}
		n.Total++
		switch it.Kind {
		case "assignment":
			n.Assignments++
		case "quiz":
			n.Quizzes++
		default:
			n.Other++
		}
		if it.NeedsAction {
			n.NeedsAction++
		}
		if it.Overdue {
			n.Overdue++
		}
		switch it.Status {
		case "not_submitted", "reopened", "not_attempted":
			n.NotSubmitted++
		case "draft", "in_progress":
			n.Drafts++
		case "submitted", "graded", "attempted":
			n.Submitted++
		case "teaching":
			n.Teaching++
		}
	}
	return n
}

// dueWindow is the time window of a due list.
type dueWindow struct {
	From stamp `json:"from"`
	To   stamp `json:"to"`
}

func window(from, to time.Time) dueWindow { return dueWindow{From: stamp(from), To: stamp(to)} }

// dayWindow is the window of whole calendar days of the user's zone
// around now: from the start of the day back days ago to the end of the
// day ahead days from today (DST-safe: days are calendar days).
func dayWindow(now time.Time, loc *time.Location, back, ahead int) (from, to time.Time) {
	t := now.In(loc)
	from = dayStart(t.Year(), t.Month(), t.Day()-back, loc)
	to = dayStart(t.Year(), t.Month(), t.Day()+ahead+1, loc).Add(-time.Second)
	return from, to
}

type dueQuery struct {
	courses   []moodle.Course
	from, to  time.Time
	now       time.Time
	full      bool
	extra     []moodle.Req // more requests for the first batch
	onlyOpen  bool
	keepTaken bool // keep items already done before now (else only open ones)
}

// dueResult is what due found.
type dueResult struct {
	items []dueItem
	// extra are the answers of dueQuery.extra.
	extra []moodle.Res
	// probs are the reads that failed.
	probs problems
	// omitted counts the assignments and quizzes the cap left out;
	// truncated is also set when the timeline may hold more events.
	omitted   int
	truncated bool
	// completeUntil is set when the timeline held more events than two
	// pages: the timeline is complete before it (exclusive).
	completeUntil *stamp
	// completeBeforeNow: completeUntil lies before now, so even what is
	// due next may be missing.
	completeBeforeNow bool
	// notes say what the site does not offer (nothing failed to read).
	notes []string
}

// timelineNote tells the model how to read past completeUntil;
// timelinePastNote is for a timeline cut before now.
const (
	timelineNote = "The timeline holds more events than one call reads: other activities are complete only before " +
		"completeUntil. Ask again with a shorter days window for the rest."
	timelinePastNote = "The timeline holds more events than one call reads, and those read end before now: other activities " +
		"are complete only before completeUntil. Ask again with fewer overdueDays (0: none) or with a courseId."
)

// noAttemptsNote: the site offers neither quiz attempts function, so the
// quizzes' states are unknown. A function the site does not offer is a
// note, unless the site's Moodle line has it in its mobile service; a
// read that was tried and failed makes an answer incomplete.
const noAttemptsNote = "This Moodle site does not offer the token a function to read quiz attempts; the quizzes' states are unknown."

// dueNote joins the notes of a due read.
func dueNote(r dueResult) string {
	notes := slices.Clone(r.notes)
	switch {
	case r.completeUntil != nil && r.completeBeforeNow:
		notes = append(notes, timelinePastNote)
	case r.completeUntil != nil:
		notes = append(notes, timelineNote)
	}
	return strings.Join(notes, " ")
}

// timelinePages is how many pages of moodle.MaxActionEvents the due read
// takes: the first rides in the first batch, the next in the second.
const timelinePages = 2

// dueRead is the state of one due read between its batches.
type dueRead struct {
	q       dueQuery
	byID    map[int64]string
	probs   problems
	assigns []moodle.Assignment
	// late are assignments due before the window whose cut-off has not
	// passed: kept only when an extension brings them into it.
	late       map[int64]bool
	quizzes    []moodle.Activity
	omitted    int
	attemptsFn string
	events     []moodle.ActionEvent
	eventsErr  error
	// more: the first timeline page was full; the next is read.
	more bool
}

// due collects the items of courses due in a window in two batches: the
// assignments, quizzes and the first page of timeline events (plus
// q.extra), then the user's status of each assignment, attempts of each
// quiz and the next timeline page. Assignments and quizzes are capped at
// maxStatusPerCall each, those due closest to now kept; an assignment
// due before the window whose cut-off has not passed is read too and
// kept when an extension brings it into the window. The dates are the
// user's own: Moodle applies the user's and group overrides to the
// assignments and quizzes it lists. The items come sorted by due time.
// An item whose status could not be read stays in the list with status
// unknown and needs action, so "only open" keeps it.
func (c *call) due(q dueQuery) (dueResult, error) {
	d := &dueRead{q: q, byID: courseNames(q.courses)}
	ids := courseIDs(q.courses)
	var first []moodle.Req
	if len(ids) > 0 {
		first = append(first, moodle.AssignmentsReq(ids), moodle.ByCoursesReq(moodle.FnQuizzes, ids),
			moodle.ActionEventsReq(q.from, q.to, moodle.MaxActionEvents))
	} else {
		first = append(first, moodle.Req{}, moodle.Req{}, moodle.Req{})
	}
	res, err := c.batchSome(append(first, q.extra...))
	if err != nil {
		return dueResult{}, err
	}
	if len(ids) > 0 {
		d.pick(res[0], res[1])
		d.events, d.eventsErr = moodle.ActionEvents(res[2])
		if d.eventsErr != nil {
			d.probs.add("timeline", d.eventsErr)
		}
		d.more = d.eventsErr == nil && len(d.events) >= moodle.MaxActionEvents
	}
	switch {
	case c.ws.Has(moodle.FnQuizAttempts):
		d.attemptsFn = moodle.FnQuizAttempts
	case c.ws.Has(moodle.FnQuizAttemptsOld):
		d.attemptsFn = moodle.FnQuizAttemptsOld
	}
	answers, err := c.batch(d.secondReqs())
	if err != nil {
		return dueResult{}, err
	}
	items := c.assignItems(d, answers)
	items = append(items, c.quizItems(d, answers[len(d.assigns):])...)
	r := dueResult{extra: res[3:], omitted: d.omitted}
	if d.more {
		page, err := moodle.ActionEvents(answers[len(answers)-1])
		if err != nil {
			d.probs.add("timeline", err)
		}
		d.events = append(d.events, page...)
		if err != nil || len(page) >= moodle.MaxActionEvents {
			last := d.events[len(d.events)-1]
			until := cmp.Or(last.TimeSort, last.TimeStart)
			r.completeUntil, r.completeBeforeNow = c.at(until), until < q.now.Unix()
		}
	}
	r.truncated = r.omitted > 0 || r.completeUntil != nil
	if d.eventsErr == nil {
		items = append(items, c.eventItems(d)...)
	}
	r.notes = c.attemptsNotes(d)
	r.items, r.probs = keepDue(items, q), d.probs
	return r, nil
}

// batchSome sends the requests that name a function and answers each in
// its place (an empty Res for the others).
func (c *call) batchSome(reqs []moodle.Req) ([]moodle.Res, error) {
	var send []moodle.Req
	var at []int
	for i, r := range reqs {
		if r.Function != "" {
			send = append(send, r)
			at = append(at, i)
		}
	}
	got, err := c.batch(send)
	if err != nil {
		return nil, err
	}
	res := make([]moodle.Res, len(reqs))
	for j, i := range at {
		res[i] = got[j]
	}
	return res, nil
}

// pick chooses the assignments and quizzes of the window from the first
// batch's answers, capped.
func (d *dueRead) pick(assignRes, quizRes moodle.Res) {
	q := d.q
	in := func(sec int64) bool { return sec > 0 && sec >= q.from.Unix() && sec <= q.to.Unix() }
	now := q.now.Unix()
	var late []moodle.Assignment
	if byCourse, err := moodle.AssignmentsByCourse(assignRes); err != nil {
		d.probs.add("assignments", err)
	} else {
		for _, co := range q.courses {
			for _, a := range byCourse[co.ID] {
				switch {
				case in(a.DueDate):
					d.assigns = append(d.assigns, a)
				case a.DueDate > 0 && a.DueDate < q.from.Unix() && (a.CutoffDate == 0 || a.CutoffDate > now):
					late = append(late, a)
				}
			}
		}
	}
	if qs, err := moodle.Activities(quizRes); err != nil {
		d.probs.add("quizzes", err)
	} else {
		for _, qz := range qs {
			if _, ok := d.byID[qz.Course]; ok && (quizInWindow(qz, in) || openNow(qz, q.now)) {
				d.quizzes = append(d.quizzes, qz)
			}
		}
	}
	// The caps keep what is due closest to now; late assignments fill
	// what the window leaves free.
	slices.SortStableFunc(d.assigns, func(a, b moodle.Assignment) int {
		return cmp.Compare(distance(a.DueDate, now), distance(b.DueDate, now))
	})
	slices.SortStableFunc(late, func(a, b moodle.Assignment) int { return cmp.Compare(b.DueDate, a.DueDate) })
	slices.SortStableFunc(d.quizzes, func(a, b moodle.Activity) int {
		return cmp.Compare(distance(quizDue(a), now), distance(quizDue(b), now))
	})
	d.omitted = max(0, len(d.assigns)-maxStatusPerCall) + max(0, len(d.quizzes)-maxStatusPerCall)
	d.assigns = d.assigns[:min(len(d.assigns), maxStatusPerCall)]
	d.quizzes = d.quizzes[:min(len(d.quizzes), maxStatusPerCall)]
	d.late = map[int64]bool{}
	for _, a := range late[:min(len(late), maxStatusPerCall-len(d.assigns))] {
		d.assigns = append(d.assigns, a)
		d.late[a.ID] = true
	}
}

// secondReqs are the status of each assignment, the attempts of each
// quiz and, when the first timeline page was full, the next page.
func (d *dueRead) secondReqs() []moodle.Req {
	var reqs []moodle.Req
	for _, a := range d.assigns {
		reqs = append(reqs, moodle.SubmissionStatusReq(a.ID))
	}
	for _, qz := range d.quizzes {
		if d.attemptsFn != "" {
			reqs = append(reqs, moodle.QuizAttemptsReq(d.attemptsFn, qz.ID))
		} else {
			reqs = append(reqs, moodle.Req{})
		}
	}
	if d.more {
		last := d.events[len(d.events)-1]
		reqs = append(reqs, moodle.ActionEventsAfterReq(d.q.from, d.q.to, moodle.MaxActionEvents*(timelinePages-1), last.ID))
	}
	return slices.DeleteFunc(reqs, func(r moodle.Req) bool { return r.Function == "" })
}

// assignItems are the assignments with the user's status. A late one
// (due before the window) stays only when an extension brings it into
// the window.
func (c *call) assignItems(d *dueRead, answers []moodle.Res) []dueItem {
	site := c.ws.Base.String()
	var items []dueItem
	for i, a := range d.assigns {
		it := dueItem{Kind: "assignment", ID: a.ID, CMID: a.CMID, CourseID: a.Course, Course: d.byID[a.Course], Name: a.Name,
			Due: c.at(a.DueDate), Status: statusUnknown, NeedsAction: true}
		it.MaxPoints, it.Scale = assignMax(a.Grade)
		var st moodle.StatusWithSummary
		if err := moodle.Decode(answers[i], &st); err != nil {
			if d.late[a.ID] {
				continue // only an extension would have kept it
			}
			d.probs.add("status of "+a.Name, err)
		} else {
			if d.late[a.ID] && !extendedInto(st, d.q) {
				continue
			}
			assignState(&it, &st, a, d.q.now, c.location())
		}
		if d.q.full {
			it.Opens, it.Cutoff, it.HandInStep = c.at(a.AllowFrom), c.at(a.CutoffDate), bool(a.SubmissionDrafts)
			it.URL = site + "/mod/assign/view.php?id=" + strconv.FormatInt(a.CMID, 10)
		}
		items = append(items, it)
	}
	return items
}

// extendedInto tells whether the user's extension lies in the window.
func extendedInto(st moodle.StatusWithSummary, q dueQuery) bool {
	la := st.LastAttempt
	return la != nil && la.ExtensionDueDate != nil && *la.ExtensionDueDate >= q.from.Unix() && *la.ExtensionDueDate <= q.to.Unix()
}

// quizItems are the quizzes with the user's attempts.
func (c *call) quizItems(d *dueRead, answers []moodle.Res) []dueItem {
	q := d.q
	in := func(sec int64) bool { return sec > 0 && sec >= q.from.Unix() && sec <= q.to.Unix() }
	site := c.ws.Base.String()
	var items []dueItem
	for i, qz := range d.quizzes {
		due := quizDue(qz)
		if qz.TimeClose == 0 && qz.DueDate == 0 && qz.TimeOpen <= q.now.Unix() {
			due = 0 // open, with no deadline
		}
		it := dueItem{Kind: "quiz", ID: qz.ID, CMID: qz.CourseModule, CourseID: qz.Course, Course: d.byID[qz.Course], Name: qz.Name,
			Due: c.at(due), Status: statusUnknown, NeedsAction: true}
		if due == 0 {
			it.Opens = c.at(qz.TimeOpen)
		}
		if qz.Grade > 0 {
			it.MaxPoints = ptr(qz.Grade)
		}
		if d.attemptsFn != "" {
			if atts, err := moodle.QuizAttempts(answers[i]); err != nil {
				d.probs.add("attempts of "+qz.Name, err)
			} else {
				quizState(&it, atts, qz, q.now)
			}
		}
		if !quizInWindow(qz, in) {
			if !it.NeedsAction {
				continue // open now, outside the window, nothing left to do
			}
			it.AfterWindow = true
		}
		if q.full {
			it.Opens = c.at(qz.TimeOpen)
			if qz.Attempts > 0 {
				it.Allowed = ptr(qz.Attempts)
			} else {
				it.Unlimited = true
			}
			it.URL = site + "/mod/quiz/view.php?id=" + strconv.FormatInt(qz.CourseModule, 10)
		}
		items = append(items, it)
	}
	return items
}

// attemptsNotes say when quiz attempts could not be read: a site whose
// line has an attempts function lost a read; an older one says so.
func (c *call) attemptsNotes(d *dueRead) []string {
	switch {
	case len(d.quizzes) == 0 || d.attemptsFn != "":
	case moodle.IsSupported(c.ws.Info.Release):
		// Every supported line has one in its mobile service (4.5:
		// mod_quiz_get_user_attempts; 5.x both): a site that lists
		// neither lost a read it should have.
		d.probs.note("quiz attempts: the site offers no function to read them")
	default:
		return []string{noAttemptsNote}
	}
	return nil
}

// eventItems are the timeline's other activities (assignments and
// quizzes come with their status from their own reads).
func (c *call) eventItems(d *dueRead) []dueItem {
	var items []dueItem
	for _, e := range d.events {
		if e.ModuleName == "assign" || e.ModuleName == "quiz" || e.Course == nil {
			continue
		}
		if _, ok := d.byID[e.Course.ID]; !ok {
			continue
		}
		it := dueItem{Kind: "other", ID: e.ID, CMID: e.CMID(), CourseID: e.Course.ID, Course: d.byID[e.Course.ID], Name: e.Name,
			Due: c.at(e.TimeStart), Status: "open", NeedsAction: e.Action == nil || bool(e.Action.Actionable),
			Overdue: bool(e.Overdue)}
		if d.q.full {
			it.URL = moodle.RedactURL(e.URL)
			if e.Action != nil {
				it.Action = e.Action.Name
			}
		}
		items = append(items, it)
	}
	return items
}

// keepDue drops what the query does not want and sorts by due time.
func keepDue(items []dueItem, q dueQuery) []dueItem {
	keep := items[:0]
	for _, it := range items {
		past := it.Due != nil && it.Due.Unix() < q.now.Unix()
		if q.onlyOpen && !it.NeedsAction || past && !it.NeedsAction && !q.keepTaken {
			continue
		}
		keep = append(keep, it)
	}
	slices.SortStableFunc(keep, func(a, b dueItem) int {
		return cmp.Or(cmp.Compare(dueSec(a), dueSec(b)), cmp.Compare(a.Course, b.Course), cmp.Compare(a.Name, b.Name))
	})
	return keep
}

// openNow tells whether a quiz with a date is open at now: opened (or
// without an open date) and not closed (or without a close date). A quiz
// without any date is not a deadline; moodle_quizzes lists it.
func openNow(qz moodle.Activity, now time.Time) bool {
	t := now.Unix()
	return (qz.TimeOpen > 0 || qz.TimeClose > 0) && qz.TimeOpen <= t && (qz.TimeClose == 0 || t < qz.TimeClose)
}

// quizDue is a quiz's deadline: its due date (Moodle 5.x), else its close
// time, else its open time.
func quizDue(qz moodle.Activity) int64 {
	if qz.DueDate > 0 {
		return qz.DueDate
	}
	if qz.TimeClose == 0 {
		return qz.TimeOpen
	}
	return qz.TimeClose
}

// quizInWindow tells whether a quiz's due date (Moodle 5.x), close time
// or (with neither) open time is in the window.
func quizInWindow(qz moodle.Activity, in func(int64) bool) bool {
	return in(qz.DueDate) || in(qz.TimeClose) || qz.TimeClose == 0 && qz.DueDate == 0 && in(qz.TimeOpen)
}

// distance is how far a time is from now; no time is farthest.
func distance(sec, now int64) int64 {
	if sec <= 0 {
		return 1 << 62
	}
	if sec < now {
		return now - sec
	}
	return sec - now
}

// statusUnknown is the status of an item whose state could not be read.
const statusUnknown = "unknown"

// dueSec is an item's due time for sorting; items without one go last.
func dueSec(it dueItem) int64 {
	if it.Due == nil {
		return 1 << 62
	}
	return it.Due.Unix()
}

// assignState sets an assignment item's status from the user's
// submission status (or, for a teacher, the grading summary).
func assignState(it *dueItem, st *moodle.StatusWithSummary, a moodle.Assignment, now time.Time, loc *time.Location) {
	it.NeedsAction = false
	if g := st.GradingSummary; g != nil {
		it.Status = "teaching"
		it.Participants, it.Submitted, it.NeedsGrading = ptr(g.ParticipantCount), ptr(g.SubmittedCount), ptr(g.NeedGradingCount)
		return
	}
	status := "new"
	if sub := st.Own(); sub != nil && sub.Status != "" {
		status = sub.Status
	}
	deadline := a.DueDate
	if la := st.LastAttempt; la != nil && la.ExtensionDueDate != nil && *la.ExtensionDueDate > 0 {
		it.Extension = minuteAt(*la.ExtensionDueDate, loc)
		deadline = max(deadline, *la.ExtensionDueDate)
	}
	switch status {
	case "submitted":
		it.Status = "submitted"
		if la := st.LastAttempt; la != nil && la.GradingStatus == "graded" {
			it.Status = "graded"
		}
	case "draft", "reopened":
		it.Status, it.NeedsAction = status, true
	default:
		it.Status, it.NeedsAction = "not_submitted", true
	}
	if fb := st.Feedback; fb != nil && fb.GradeForDisplay != "" {
		it.Grade = moodle.HTMLText(fb.GradeForDisplay)
	}
	if it.NeedsAction && a.CutoffDate > 0 && now.Unix() > max(a.CutoffDate, deadline) {
		it.Status, it.NeedsAction = "closed", false
	}
	it.Overdue = it.NeedsAction && deadline > 0 && now.Unix() > deadline
}

// quizState sets a quiz item's status from the user's attempts. Since
// Moodle 5.0 an attempt can also be submitted (handed in, waiting for
// grading: made) or notstarted (created in advance: not an attempt yet).
// An abandoned attempt (never submitted in time) is made too. An attempt
// in state overdue is in its grace period: it still needs handing in,
// even after the quiz closed, until Moodle abandons it.
func quizState(it *dueItem, atts []moodle.QuizAttempt, qz moodle.Activity, now time.Time) {
	it.NeedsAction = false
	done, open, grace, made := 0, 0, 0, 0
	for _, a := range atts {
		switch a.State {
		case "finished", "submitted", "abandoned":
			done++
		case "inprogress":
			open++
		case "overdue":
			grace++
		}
		if a.State != "notstarted" {
			made++
		}
	}
	it.Attempts = ptr(made)
	switch {
	case open > 0 || grace > 0:
		it.Status, it.NeedsAction = "in_progress", true
	case done > 0 || qz.Attempts > 0 && int64(made) >= qz.Attempts:
		it.Status = "attempted"
	default:
		it.Status, it.NeedsAction = "not_attempted", true
	}
	switch {
	case grace > 0:
		it.Overdue = true
	case it.NeedsAction && qz.TimeClose > 0 && now.Unix() > qz.TimeClose:
		it.NeedsAction, it.Overdue = false, true
	case it.NeedsAction && qz.DueDate > 0 && now.Unix() > qz.DueDate:
		// Past its due date (Moodle 5.x) but still open: late, and
		// still possible.
		it.Overdue = true
	}
}

// moodle_due

type dueIn struct {
	termIn
	CourseID    int64  `json:"courseId,omitempty"`
	Course      string `json:"course,omitempty"`
	Days        int    `json:"days,omitempty"`
	OverdueDays *int   `json:"overdueDays,omitempty"`
	Only        string `json:"only,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type dueOut struct {
	zoned
	Term   termView  `json:"term"`
	Window dueWindow `json:"window"`
	Counts dueCounts `json:"counts"`
	Items  []dueItem `json:"items"`
	// CourseNames (concise) map the courseId of the items to the course.
	CourseNames map[string]string `json:"courseNames,omitempty"`
	Truncated   bool              `json:"truncated,omitempty"`
	Omitted     int               `json:"omitted,omitempty"`
	// CompleteUntil and Note: the timeline was cut (see timelineNote).
	CompleteUntil *stamp   `json:"completeUntil,omitempty"`
	Note          string   `json:"note,omitempty"`
	Errors        []string `json:"errors,omitempty"`
	Incomplete    bool     `json:"incomplete,omitempty"`
	Stored        bool     `json:"stored"`
}

func (k *kit) dueTool() *Tool {
	t := readTool(k, ToolDue, "What is due",
		"Everything with a deadline in a window (default the next 7 days, plus overdue work of the last 14 days that is still open): "+
			"assignments (exercise sheets) with the user's submission state (not_submitted, draft, submitted, graded, reopened, closed), "+
			"quizzes (also those open now that close later and still need an attempt) with the user's attempts, and other timeline activities, with points and counts. Answers \"what do I have to "+
			"hand in this week\" and \"which sheets are still drafts\" in one call. For a course the user teaches, an assignment shows "+
			"status teaching with the submitted and needs-grading counts (the deadlines the user set).",
		obj(termProps(termCurrent, map[string]any{
			"courseId":    optionalCourseProp,
			"course":      courseNameProp,
			"days":        intProp("days ahead (default 7)", 1, maxDueDays),
			"overdueDays": intProp("days back for overdue work that still needs action (default 14; 0: none)", 0, maxDueDays),
			"only":        map[string]any{"type": "string", "enum": []string{"open", "all"}, "description": "open: only what still needs the user's action; all (default)"},
			"detail":      detailProp(),
		})),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnQuizzes, moodle.FnActionEvents, moodle.FnSubmissionStatus,
			moodle.FnQuizAttempts, moodle.FnQuizAttemptsOld},
		func(c *call, in dueIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			if in.Days < 0 || in.Days > maxDueDays || in.OverdueDays != nil && (*in.OverdueDays < 0 || *in.OverdueDays > maxDueDays) {
				return nil, inputError("days and overdueDays: 0 to 60")
			}
			if in.Only != "" && in.Only != "open" && in.Only != "all" {
				return nil, inputError("only: open or all")
			}
			days, back := cmp.Or(in.Days, defaultDueDays), defaultOverdueDays
			if in.OverdueDays != nil {
				back = *in.OverdueDays
			}
			now := k.now().UTC()
			cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, isFull)
			if err != nil {
				return nil, err
			}
			from, to := dayWindow(now, c.location(), back, days)
			r, err := c.due(dueQuery{courses: cs, from: from, to: to, now: now, full: isFull, onlyOpen: in.Only == "open"})
			if err != nil {
				return nil, err
			}
			out := dueOut{Term: view, Window: window(from, to), Counts: countDue(r.items), Items: nonNilList(r.items),
				Truncated: r.truncated, Omitted: r.omitted, CompleteUntil: r.completeUntil, Errors: r.probs, Incomplete: r.probs.any(),
				Note: dueNote(r)}
			if !isFull {
				out.CourseNames = conciseItems(out.Items)
			}
			return out, nil
		})
	t.OutputSchema = outSchema[dueOut](dueEnums)
	return t
}

// conciseItems drops the ids and course names a follow-up call does not
// need and returns the course names by courseId.
func conciseItems(items []dueItem) map[string]string {
	names := map[string]string{}
	for i := range items {
		names[strconv.FormatInt(items[i].CourseID, 10)] = items[i].Course
		items[i].ID, items[i].Course = 0, ""
	}
	if len(names) == 0 {
		return nil
	}
	return names
}

func nonNilList[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}
