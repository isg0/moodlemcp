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

// The teacher tools read what Moodle lets a teacher or tutor see. They
// never widen access: the assignments come with Moodle's own capability
// filter (mod/assign:grade), the counts from the grading summary Moodle
// adds only for users who may view grades, and the participants list
// from mod_assign_list_participants, which Moodle refuses to anyone
// without mod/assign:viewgrades. Other people appear by full name only,
// live, never stored; no ids, e-mail addresses or profiles.

// teachTool is a read tool of the teacher group.
func teachTool[In any](k *kit, name, title, desc string, schema map[string]any, fns []string, fn func(c *call, in In) (any, error)) *Tool {
	t := readTool(k, name, title, desc, schema, fns, fn)
	t.Group = GroupTeach
	return t
}

// moodle_grading_queue

type gradingQIn struct {
	termIn
	CourseID int64  `json:"courseId,omitempty"`
	GroupID  int64  `json:"groupId,omitempty"`
	Group    string `json:"group,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// groupProp filters by a part of a group's name, for a lecturer who is in
// no group and so has no group id from moodle_my_groups.
var groupProp = strProp("only the group whose name holds this text (\"Tutorial B\"), when the group id is not known", 1, 100)

// groupFilter checks the group arguments and returns a matcher of group
// names; nil when no group name is given.
func groupFilter(courseID, groupID int64, group string) (func(string) bool, error) {
	want := strings.ToLower(strings.TrimSpace(group))
	switch {
	case (groupID != 0 || group != "") && courseID == 0:
		return nil, inputError("groupId and group need courseId")
	case groupID != 0 && group != "":
		return nil, inputError("give groupId or group (a part of its name), not both")
	case group != "" && want == "":
		return nil, inputError("group: a part of the group's name")
	case want == "":
		return nil, nil
	}
	return func(name string) bool { return strings.Contains(strings.ToLower(name), want) }, nil
}

type queueAssign struct {
	ID           int64      `json:"id"`
	CMID         int64      `json:"cmid"`
	Name         string     `json:"name"`
	Due          *time.Time `json:"due,omitempty"`
	GradingDue   *time.Time `json:"gradingDue,omitempty"`
	Participants int64      `json:"participants"`
	Submitted    int64      `json:"submitted"`
	Drafts       int64      `json:"drafts"`
	NotSubmitted int64      `json:"notSubmitted"`
	NeedsGrading int64      `json:"needsGrading"`
	Error        string     `json:"error,omitempty"`
}

type queueCourse struct {
	CourseID     int64         `json:"courseId"`
	Course       string        `json:"course"`
	NeedsGrading int64         `json:"needsGrading"`
	Assignments  []queueAssign `json:"assignments"`
}

type queueCounts struct {
	Courses      int   `json:"courses"`
	Assignments  int   `json:"assignments"`
	NeedsGrading int64 `json:"needsGrading"`
}

type gradingQOut struct {
	readErrors
	Term      termView      `json:"term"`
	Teaching  bool          `json:"teaching"`
	Counts    queueCounts   `json:"counts"`
	Courses   []queueCourse `json:"courses"`
	Truncated bool          `json:"truncated,omitempty"`
	Omitted   int           `json:"omitted,omitempty"`
	// Skipped counts the courses left out because the user is a student
	// there; SkippedCourses (detail full) names them with a note.
	Skipped        int             `json:"skipped,omitempty"`
	SkippedCourses []skippedCourse `json:"skippedCourses,omitempty"`
	Note           string          `json:"note,omitempty"`
	Stored         bool            `json:"stored"`
}

func (k *kit) gradingQueueTool() *Tool {
	t := teachTool(k, ToolGradingQ, "Grading queue",
		"For teachers and tutors: the assignments of this semester's courses (or one course) that the user may grade, with "+
			"participants, submitted, drafts, not submitted and needs-grading counts, most urgent first. Concise lists only what "+
			"needs grading; detail full lists every assignment (a participation overview of the course). Counts only, no names. "+
			"Courses where the user is a student are skipped (counted in skipped); elsewhere only where Moodle gives the user "+
			"the grading capability, else teaching is false.",
		obj(termProps(termCurrent, map[string]any{
			"courseId": optionalCourseProp,
			"groupId":  intProp("only this group's counts (with courseId; group ids from moodle_my_groups)", 1, 0),
			"group":    groupProp,
			"detail":   detailProp,
		})),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnCourseProfiles, moodle.FnSubmissionStatus, moodle.FnListParticipants},
		func(c *call, in gradingQIn) (any, error) {
			isFull, err := full(in.Detail)
			if err != nil {
				return nil, err
			}
			inGroup, err := groupFilter(in.CourseID, in.GroupID, in.Group)
			if err != nil {
				return nil, err
			}
			now := k.now().UTC()
			cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, isFull)
			if err != nil {
				return nil, err
			}
			out := gradingQOut{Term: view, Courses: []queueCourse{}}
			if len(cs) == 0 {
				out.Note = "no courses in this term"
				return out, nil
			}
			// The roles ride in the batch of the assignments.
			res, err := c.batch(append([]moodle.Req{moodle.GradableAssignmentsReq(courseIDs(cs))}, c.roleReqs(cs)...))
			if err != nil {
				return nil, err
			}
			byCourse, err := moodle.AssignmentsByCourse(res[0])
			if err != nil {
				return nil, err
			}
			roles := c.roles(cs, res[1:], nil)
			var list []moodle.Assignment
			for _, co := range cs {
				if roles[co.ID] == moodle.RoleStudent {
					// Not asked about: Moodle shows a student no grading data.
					out.Skipped++
					if isFull {
						out.SkippedCourses = append(out.SkippedCourses, skippedCourse{CourseID: co.ID, Course: co.ShortName, Note: studentNote})
					}
					continue
				}
				list = append(list, byCourse[co.ID]...)
			}
			slices.SortStableFunc(list, func(a, b moodle.Assignment) int { return cmp.Compare(a.Course, b.Course) })
			switch {
			case len(list) == 0 && out.Skipped == len(cs):
				out.Note = "the user is a student in every course asked about; the grading queue is for tutors and teachers"
				return out, nil
			case len(list) == 0:
				out.Note = "Moodle lists no assignment the user may grade in these courses (no teacher or tutor role, or no assignments)"
				return out, nil
			}
			// Most urgent first: past deadlines (latest first), then upcoming.
			n := now.Unix()
			slices.SortStableFunc(list, func(a, b moodle.Assignment) int {
				ap, bp := a.DueDate > 0 && a.DueDate <= n, b.DueDate > 0 && b.DueDate <= n
				switch {
				case ap && !bp:
					return -1
				case bp && !ap:
					return 1
				case ap:
					return cmp.Compare(b.DueDate, a.DueDate)
				}
				return cmp.Compare(dueOrLast(a.DueDate), dueOrLast(b.DueDate))
			})
			if len(list) > maxStatusPerCall {
				out.Truncated, out.Omitted = true, len(list)-maxStatusPerCall
				list = list[:maxStatusPerCall]
			}
			reqs := make([]moodle.Req, 0, len(list))
			for _, a := range list {
				if inGroup != nil {
					// By group name: count the participants Moodle lists
					// with their group (names are read, never handed out).
					reqs = append(reqs, moodle.ListParticipantsReq(a.ID, 0))
				} else {
					reqs = append(reqs, moodle.SubmissionStatusForGroupReq(a.ID, in.GroupID))
				}
			}
			answers, err := c.batch(reqs)
			if err != nil {
				return nil, err
			}
			names := courseNames(cs)
			idx := map[int64]int{}
			var probs problems
			for i, a := range list {
				qa := queueAssign{ID: a.ID, CMID: a.CMID, Name: a.Name, Due: unixAt(a.DueDate), GradingDue: unixAt(a.GradingDueDate)}
				var st moodle.StatusWithSummary
				if inGroup != nil {
					ps, err := moodle.AssignParticipants(answers[i])
					if err != nil {
						qa.Error = PublicError(teacherRefusal(err))
						probs.add("participants of "+a.Name, teacherRefusal(err))
					} else {
						out.Teaching = true
						groupCounts(&qa, ps, inGroup)
					}
				} else if err := moodle.Decode(answers[i], &st); err != nil {
					qa.Error = PublicError(err)
					probs.add("grading summary of "+a.Name, err)
				} else if g := st.GradingSummary; g != nil {
					out.Teaching = true
					qa.Participants, qa.Submitted, qa.Drafts, qa.NeedsGrading = g.ParticipantCount, g.SubmittedCount, g.DraftCount, g.NeedGradingCount
					qa.NotSubmitted = max(0, g.ParticipantCount-g.SubmittedCount-g.DraftCount)
				} else {
					continue // Moodle shows this user no grading summary here
				}
				if !isFull && qa.NeedsGrading == 0 && qa.Error == "" {
					out.Counts.Assignments++
					continue
				}
				j, ok := idx[a.Course]
				if !ok {
					j = len(out.Courses)
					idx[a.Course] = j
					out.Courses = append(out.Courses, queueCourse{CourseID: a.Course, Course: names[a.Course], Assignments: []queueAssign{}})
				}
				out.Courses[j].Assignments = append(out.Courses[j].Assignments, qa)
				out.Courses[j].NeedsGrading += qa.NeedsGrading
				out.Counts.NeedsGrading += qa.NeedsGrading
				out.Counts.Assignments++
			}
			out.Counts.Courses = len(out.Courses)
			out.failed(probs)
			if !out.Teaching && out.Note == "" {
				out.Note = "Moodle gives this user no grading summary in these courses"
			}
			return out, nil
		})
	t.OutputSchema = outSchema[gradingQOut]()
	return t
}

// groupCounts counts the participants of an assignment in the group.
func groupCounts(qa *queueAssign, ps []moodle.AssignParticipant, inGroup func(string) bool) {
	for _, p := range ps {
		if !inGroup(p.GroupName) {
			continue
		}
		qa.Participants++
		switch personStatus(p) {
		case "submitted":
			qa.Submitted++
		case "draft":
			qa.Drafts++
		default:
			qa.NotSubmitted++
		}
		if p.RequireGrading {
			qa.NeedsGrading++
		}
	}
}

func dueOrLast(sec int64) int64 {
	if sec <= 0 {
		return 1 << 62
	}
	return sec
}

// moodle_assignment_submissions

type submissionsIn struct {
	CourseID     int64  `json:"courseId"`
	AssignmentID int64  `json:"assignmentId,omitempty"`
	Assignment   string `json:"assignment,omitempty"`
	GroupID      int64  `json:"groupId,omitempty"`
	Group        string `json:"group,omitempty"`
	Only         string `json:"only,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

type submissionPerson struct {
	Name         string `json:"name"`
	Status       string `json:"status"`
	NeedsGrading bool   `json:"needsGrading,omitempty"`
	Extension    bool   `json:"extension,omitempty"`
	Group        string `json:"group,omitempty"`
}

type submissionCounts struct {
	Participants int `json:"participants"`
	Submitted    int `json:"submitted"`
	Drafts       int `json:"drafts"`
	NotSubmitted int `json:"notSubmitted"`
	NeedsGrading int `json:"needsGrading"`
	Extensions   int `json:"extensions"`
}

type submissionsOut struct {
	CourseID     int64              `json:"courseId"`
	AssignmentID int64              `json:"assignmentId"`
	Assignment   string             `json:"assignment"`
	Due          *time.Time         `json:"due,omitempty"`
	Only         string             `json:"only"`
	Counts       submissionCounts   `json:"counts"`
	People       []submissionPerson `json:"people"`
	Truncated    bool               `json:"truncated,omitempty"`
	// Note says why nobody is listed when the user is a student in the
	// course (Moodle is not asked).
	Note   string `json:"note,omitempty"`
	Stored bool   `json:"stored"`
}

var submissionFilters = []string{"not_submitted", "draft", "submitted", "needs_grading", "all"}

func (k *kit) submissionsTool() *Tool {
	t := teachTool(k, ToolSubmissions, "Who submitted",
		"For teachers and tutors: the participants of one assignment with their submission state (not_submitted, draft, "+
			"submitted, reopened), whether it needs grading and has an extension, filtered by only (\"who has not submitted "+
			"sheet 5\": only not_submitted). The assignment by id or by a part of its name. Full names only, read live and never "+
			"stored. In a course where the user is a student it answers with a note; Moodle refuses it without the teacher's "+
			"capability (mod/assign:viewgrades).",
		obj(map[string]any{
			"courseId":     courseIDProp,
			"assignmentId": intProp("Moodle assignment id", 1, 0),
			"assignment":   strProp("a part of the assignment's name (\"Sheet 5\") when the id is not known", 1, 200),
			"groupId":      intProp("only this group (a tutor's group, ids from moodle_my_groups)", 1, 0),
			"group":        groupProp,
			"only":         map[string]any{"type": "string", "enum": submissionFilters, "description": "which people to list (default all)"},
			"detail":       detailProp,
		}, "courseId"),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnCourseProfiles, moodle.FnListParticipants},
		func(c *call, in submissionsIn) (any, error) {
			isFull, err := full(in.Detail)
			if err != nil {
				return nil, err
			}
			only := cmp.Or(in.Only, "all")
			if !slices.Contains(submissionFilters, only) {
				return nil, inputError("only: not_submitted, draft, submitted, needs_grading or all")
			}
			if (in.AssignmentID == 0) == (strings.TrimSpace(in.Assignment) == "") {
				return nil, inputError("give assignmentId or assignment (a part of its name), not both")
			}
			if in.CourseID < 1 || in.AssignmentID < 0 || in.GroupID < 0 {
				return nil, inputError("ids must be positive numbers")
			}
			inGroup, err := groupFilter(in.CourseID, in.GroupID, in.Group)
			if err != nil {
				return nil, err
			}
			cs, err := c.courses(in.CourseID)
			if err != nil {
				return nil, err
			}
			// The role rides in the batch of the assignments.
			res, err := c.batch(append([]moodle.Req{moodle.AssignmentsReq([]int64{in.CourseID})}, c.roleReqs(cs)...))
			if err != nil {
				return nil, err
			}
			roles := c.roles(cs, res[1:], nil)
			byCourse, err := moodle.AssignmentsByCourse(res[0])
			if err != nil {
				return nil, err
			}
			a, err := pickAssignment(byCourse[in.CourseID], in.AssignmentID, in.Assignment)
			if err != nil {
				return nil, err
			}
			if roles[in.CourseID] == moodle.RoleStudent {
				return submissionsOut{CourseID: in.CourseID, AssignmentID: a.ID, Assignment: a.Name, Due: unixAt(a.DueDate), Only: only,
					People: []submissionPerson{}, Note: studentNote}, nil
			}
			res, err = c.batch([]moodle.Req{moodle.ListParticipantsReq(a.ID, in.GroupID)})
			if err != nil {
				return nil, err
			}
			ps, err := moodle.AssignParticipants(res[0])
			if err != nil {
				return nil, teacherRefusal(err)
			}
			out := submissionsOut{CourseID: in.CourseID, AssignmentID: a.ID, Assignment: a.Name, Due: unixAt(a.DueDate), Only: only,
				People: []submissionPerson{}}
			// Moodle answers at most MaxListedParticipants: there may be more.
			out.Truncated = len(ps) >= moodle.MaxListedParticipants
			limit := maxNamesConcise
			if isFull {
				limit = moodle.MaxListedParticipants
			}
			for _, p := range ps {
				if inGroup != nil && !inGroup(p.GroupName) {
					continue
				}
				sp := submissionPerson{Name: moodle.Clip(p.FullName, 200), Status: personStatus(p), NeedsGrading: bool(p.RequireGrading),
					Extension: bool(p.GrantedExtension)}
				out.Counts.Participants++
				switch sp.Status {
				case "submitted":
					out.Counts.Submitted++
				case "draft":
					out.Counts.Drafts++
				default:
					out.Counts.NotSubmitted++
				}
				if sp.NeedsGrading {
					out.Counts.NeedsGrading++
				}
				if sp.Extension {
					out.Counts.Extensions++
				}
				if !wanted(only, sp) {
					continue
				}
				if len(out.People) >= limit {
					out.Truncated = true
					continue
				}
				if isFull {
					sp.Group = moodle.Clip(p.GroupName, 200)
				}
				out.People = append(out.People, sp)
			}
			return out, nil
		})
	t.OutputSchema = outSchema[submissionsOut](map[string][]string{"status": {"not_submitted", "draft", "submitted", "reopened"}, "only": submissionFilters})
	return t
}

func personStatus(p moodle.AssignParticipant) string {
	switch p.SubmissionStatus {
	case "submitted", "draft", "reopened":
		return p.SubmissionStatus
	}
	if p.Submitted {
		return "submitted"
	}
	return "not_submitted"
}

func wanted(only string, p submissionPerson) bool {
	switch only {
	case "not_submitted":
		return p.Status == "not_submitted" || p.Status == "reopened"
	case "draft", "submitted":
		return p.Status == only
	case "needs_grading":
		return p.NeedsGrading
	}
	return true
}

// pickAssignment finds an assignment by id, or by name: an exact name
// first, then a whole-word match, then a part of the name. Several
// matches are an input error naming them.
func pickAssignment(list []moodle.Assignment, id int64, name string) (moodle.Assignment, error) {
	if id > 0 {
		for _, a := range list {
			if a.ID == id {
				return a, nil
			}
		}
		return moodle.Assignment{}, inputError("no assignment with this id in the course")
	}
	want := strings.ToLower(strings.TrimSpace(name))
	word := regexp.MustCompile(`(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(want) + `($|[^\p{L}\p{N}])`)
	for _, pass := range []func(string) bool{
		func(n string) bool { return n == want },
		word.MatchString,
		func(n string) bool { return strings.Contains(n, want) },
	} {
		var hits []moodle.Assignment
		for _, a := range list {
			if pass(strings.ToLower(a.Name)) {
				hits = append(hits, a)
			}
		}
		switch {
		case len(hits) == 1:
			return hits[0], nil
		case len(hits) > 1:
			var names []string
			for _, h := range hits[:min(len(hits), 10)] {
				names = append(names, h.Name+" (id "+strconv.FormatInt(h.ID, 10)+")")
			}
			return moodle.Assignment{}, inputError("several assignments match: " + strings.Join(names, ", ") + "; give assignmentId")
		}
	}
	return moodle.Assignment{}, inputError("no assignment of the course has this name; moodle_assignments lists them")
}
