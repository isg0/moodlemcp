// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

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
	Course   string `json:"course,omitempty"`
	GroupID  int64  `json:"groupId,omitempty"`
	Group    string `json:"group,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// groupProp names a group by its name, for a lecturer who is in no group
// and so has no group id from moodle_my_groups.
var groupProp = strProp("only the group with this name (\"Tutorial B\"; exact, a whole word or a part), when the group id is not known", 1, 100)

// groupName checks the group arguments and returns the group name asked
// for, trimmed; "" when none is given.
func groupName(courseID, groupID int64, group string) (string, error) {
	want := strings.TrimSpace(group)
	switch {
	case (groupID != 0 || group != "") && courseID == 0:
		return "", inputError("groupId and group need courseId")
	case groupID != 0 && group != "":
		return "", inputError("give groupId or group (its name), not both")
	case group != "" && want == "":
		return "", inputError("group: the group's name")
	}
	return want, nil
}

// Fixed texts of a group name that does not resolve; they never list the
// groups.
var (
	errNoGroup      = inputError("no group of this activity has this name; moodle_my_groups lists a tutor's groups, or give groupId")
	errSeveralGroup = inputError("several groups of this activity match this name; give more of the name or groupId")
)

// pickGroup finds the group of an activity by name: an exact name first
// (case ignored), then a whole-word match, then a part of the name.
func pickGroup(groups []moodle.Group, name string) (int64, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	word := regexp.MustCompile(`(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(want) + `($|[^\p{L}\p{N}])`)
	for _, pass := range []func(string) bool{
		func(n string) bool { return n == want },
		word.MatchString,
		func(n string) bool { return strings.Contains(n, want) },
	} {
		var hits []int64
		for _, g := range groups {
			if pass(strings.ToLower(strings.TrimSpace(g.Name))) {
				hits = append(hits, g.ID)
			}
		}
		switch {
		case len(hits) == 1:
			return hits[0], nil
		case len(hits) > 1:
			return 0, errSeveralGroup
		}
	}
	return 0, errNoGroup
}

// activityGroups resolves a group name in each assignment's activity
// (groupings may differ between activities) to a group id, by
// assignment id. An activity whose groups cannot be read, or where the
// name matches no group or several, gets an error; when no activity
// resolves the name at all, the error of the first is the answer's.
func (c *call) activityGroups(list []moodle.Assignment, name string) (map[int64]int64, map[int64]error, error) {
	reqs := make([]moodle.Req, len(list))
	for i, a := range list {
		reqs[i] = moodle.ActivityGroupsReq(a.CMID)
	}
	res, err := c.batch(reqs)
	if err != nil {
		return nil, nil, err
	}
	ids, errs := map[int64]int64{}, map[int64]error{}
	var first error
	for i, a := range list {
		gs, err := moodle.ActivityGroups(res[i])
		var id int64
		if err == nil {
			id, err = pickGroup(gs, name)
		}
		if err != nil {
			errs[a.ID] = err
			first = cmp.Or(first, err)
			continue
		}
		ids[a.ID] = id
	}
	if len(ids) == 0 && first != nil {
		if _, ok := errors.AsType[inputError](first); ok {
			return nil, nil, first
		}
	}
	return ids, errs, nil
}

type queueAssign struct {
	ID           int64  `json:"id"`
	CMID         int64  `json:"cmid"`
	Name         string `json:"name"`
	Due          *stamp `json:"due,omitempty"`
	GradingDue   *stamp `json:"gradingDue,omitempty"`
	Participants int64  `json:"participants"`
	Submitted    int64  `json:"submitted"`
	Drafts       int64  `json:"drafts"`
	NotSubmitted int64  `json:"notSubmitted"`
	NeedsGrading int64  `json:"needsGrading"`
	Error        string `json:"error,omitempty"`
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
	zoned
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
			"Moodle lists only the assignments the user may grade; courses where the user is a student and Moodle lists none "+
			"are counted in skipped, and teaching is false when Moodle gives the user no grading data.",
		obj(termProps(termCurrent, map[string]any{
			"courseId": optionalCourseProp,
			"course":   courseNameProp,
			"groupId":  intProp("only this group's counts (with courseId; group ids from moodle_my_groups)", 1, 0),
			"group":    groupProp,
			"detail":   detailProp(),
		})),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnCourseProfiles, moodle.FnSubmissionStatus, moodle.FnListParticipants,
			moodle.FnActivityGroups},
		func(c *call, in gradingQIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			group, err := groupName(in.CourseID, in.GroupID, in.Group)
			if err != nil {
				return nil, err
			}
			now := k.now().UTC()
			cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, wantsFull(in.Detail))
			if err != nil {
				return nil, err
			}
			out := gradingQOut{Term: view, Courses: []queueCourse{}}
			if len(cs) == 0 {
				out.Note = "no courses in this term"
				return out, nil
			}
			var probs problems
			list, err := c.queueList(cs, wantsFull(in.Detail), &out, &probs)
			if err != nil || len(list) == 0 {
				out.failed(probs)
				return out, err
			}
			sortUrgent(list, now.Unix())
			if len(list) > maxStatusPerCall {
				out.Truncated, out.Omitted = true, len(list)-maxStatusPerCall
				list = list[:maxStatusPerCall]
			}
			if err := c.queueCounts(list, cs, in.GroupID, group, wantsFull(in.Detail), &out, &probs); err != nil {
				return nil, err
			}
			out.failed(probs)
			if !out.Teaching && out.Note == "" {
				out.Note = "Moodle gives this user no grading summary in these courses"
			}
			return out, nil
		})
	t.OutputSchema = outSchema[gradingQOut]()
	return t
}

// queueList reads the assignments Moodle lets the user grade in the
// courses (Moodle's own capability filter decides, also for a role above
// the course or one of the site's own making) with the user's role. A
// course where the user's only role is student and Moodle lists nothing
// is counted as skipped. An empty list sets the answer's note.
func (c *call) queueList(cs []moodle.Course, isFull bool, out *gradingQOut, probs *problems) ([]moodle.Assignment, error) {
	// The roles ride in the batch of the assignments.
	res, err := c.batch(append([]moodle.Req{moodle.GradableAssignmentsReq(courseIDs(cs))}, c.roleReqs(cs)...))
	if err != nil {
		return nil, err
	}
	byCourse, err := moodle.AssignmentsByCourse(res[0])
	if err != nil {
		return nil, err
	}
	roles := c.roles(cs, res[1:], probs)
	var list []moodle.Assignment
	for _, co := range cs {
		if len(byCourse[co.ID]) == 0 && roles[co.ID] == moodle.RoleStudent {
			out.Skipped++
			if isFull {
				out.SkippedCourses = append(out.SkippedCourses, skippedCourse{CourseID: co.ID, Course: co.ShortName, Note: studentNote})
			}
			continue
		}
		list = append(list, byCourse[co.ID]...)
	}
	switch {
	case len(list) == 0 && out.Skipped == len(cs):
		out.Note = "the user is a student in every course asked about; the grading queue is for tutors and teachers"
	case len(list) == 0:
		out.Note = "Moodle lists no assignment the user may grade in these courses (no teacher or tutor role, or no assignments)"
	}
	return list, nil
}

// sortUrgent puts the most urgent assignments first: past deadlines
// (latest first), then upcoming ones; by course where equal.
func sortUrgent(list []moodle.Assignment, now int64) {
	slices.SortStableFunc(list, func(a, b moodle.Assignment) int { return cmp.Compare(a.Course, b.Course) })
	slices.SortStableFunc(list, func(a, b moodle.Assignment) int {
		ap, bp := a.DueDate > 0 && a.DueDate <= now, b.DueDate > 0 && b.DueDate <= now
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
}

// queueCounts reads the counts of each assignment: Moodle's grading
// summary (of a group by id), or, for a group by name, the participants
// Moodle lists for the group's id in each activity.
func (c *call) queueCounts(list []moodle.Assignment, cs []moodle.Course, groupID int64, group string, isFull bool,
	out *gradingQOut, probs *problems,
) error {
	var gids map[int64]int64
	var gerrs map[int64]error
	if group != "" {
		var err error
		if gids, gerrs, err = c.activityGroups(list, group); err != nil {
			return err
		}
	}
	reqs := make([]moodle.Req, 0, len(list))
	var asked []int
	for i, a := range list {
		switch {
		case group == "":
			reqs = append(reqs, moodle.SubmissionStatusForGroupReq(a.ID, groupID))
		case gerrs[a.ID] == nil:
			reqs = append(reqs, moodle.ListParticipantsReq(a.ID, gids[a.ID]))
		default:
			continue
		}
		asked = append(asked, i)
	}
	answers, err := c.batch(reqs)
	if err != nil {
		return err
	}
	at := make(map[int]moodle.Res, len(asked))
	for j, i := range asked {
		at[i] = answers[j]
	}
	names := courseNames(cs)
	idx := map[int64]int{}
	for i, a := range list {
		qa := queueAssign{ID: a.ID, CMID: a.CMID, Name: a.Name, Due: c.at(a.DueDate), GradingDue: c.at(a.GradingDueDate)}
		if !c.countAssign(&qa, at[i], group != "", gerrs[a.ID], out, probs) {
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
	return nil
}

// countAssign fills one assignment's counts from its answer; false when
// Moodle shows the user no grading summary there. A refusal or a group
// name that does not resolve is the item's error only; a read that failed
// also goes to probs.
func (c *call) countAssign(qa *queueAssign, r moodle.Res, byName bool, groupErr error, out *gradingQOut, probs *problems) bool {
	switch {
	case groupErr != nil:
		qa.Error = PublicError(groupErr)
		if _, ok := errors.AsType[inputError](groupErr); !ok {
			probs.add("groups of "+qa.Name, groupErr)
		}
	case byName:
		ps, err := moodle.AssignParticipants(r)
		if err != nil {
			refused := teacherRefusal(err)
			qa.Error = PublicError(refused)
			if _, ok := errors.AsType[inputError](refused); !ok {
				probs.add("participants of "+qa.Name, err)
			}
			return true
		}
		out.Teaching = true
		groupCounts(qa, ps)
		if len(ps) >= moodle.MaxListedParticipants {
			out.Truncated = true
		}
	default:
		var st moodle.StatusWithSummary
		if err := moodle.Decode(r, &st); err != nil {
			qa.Error = PublicError(err)
			probs.add("grading summary of "+qa.Name, err)
			return true
		}
		g := st.GradingSummary
		if g == nil {
			return false
		}
		out.Teaching = true
		qa.Participants, qa.Submitted, qa.Drafts, qa.NeedsGrading = g.ParticipantCount, g.SubmittedCount, g.DraftCount, g.NeedGradingCount
		qa.NotSubmitted = max(0, g.ParticipantCount-g.SubmittedCount-g.DraftCount)
	}
	return true
}

// groupCounts counts the participants of an assignment Moodle listed for
// the group.
func groupCounts(qa *queueAssign, ps []moodle.AssignParticipant) {
	for _, p := range ps {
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
	CourseID     int64  `json:"courseId,omitempty"`
	Course       string `json:"course,omitempty"`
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
	zoned
	readErrors
	CourseID     int64              `json:"courseId"`
	AssignmentID int64              `json:"assignmentId"`
	Assignment   string             `json:"assignment"`
	Due          *stamp             `json:"due,omitempty"`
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
			"course":       courseNameProp,
			"assignmentId": intProp("Moodle assignment id", 1, 0),
			"assignment":   strProp("a part of the assignment's name (\"Sheet 5\") when the id is not known", 1, 200),
			"groupId":      intProp("only this group (a tutor's group, ids from moodle_my_groups)", 1, 0),
			"group":        groupProp,
			"only":         map[string]any{"type": "string", "enum": submissionFilters, "description": "which people to list (default all)"},
			"detail":       detailProp(),
		}),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnCourseProfiles, moodle.FnListParticipants, moodle.FnActivityGroups},
		func(c *call, in submissionsIn) (any, error) {
			isFull := wantsFull(in.Detail)
			only := cmp.Or(in.Only, "all")
			if !slices.Contains(submissionFilters, only) {
				return nil, inputError("only: not_submitted, draft, submitted, needs_grading or all")
			}
			switch hasName := strings.TrimSpace(in.Assignment) != ""; {
			case in.AssignmentID == 0 && !hasName:
				return nil, inputError("give assignmentId or assignment (a part of its name)")
			case in.AssignmentID != 0 && hasName:
				return nil, inputError("give assignmentId or assignment, not both")
			}
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			if in.CourseID < 1 {
				return nil, errNoCourse
			}
			if in.AssignmentID < 0 || in.GroupID < 0 {
				return nil, inputError("ids must be positive numbers")
			}
			group, err := groupName(in.CourseID, in.GroupID, in.Group)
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
			var probs problems
			roles := c.roles(cs, res[1:], &probs)
			byCourse, err := moodle.AssignmentsByCourse(res[0])
			if err != nil {
				return nil, err
			}
			a, err := pickAssignment(byCourse[in.CourseID], in.AssignmentID, in.Assignment)
			if err != nil {
				return nil, err
			}
			out := submissionsOut{CourseID: in.CourseID, AssignmentID: a.ID, Assignment: a.Name, Due: c.at(a.DueDate), Only: only,
				People: []submissionPerson{}}
			out.failed(probs)
			if roles[in.CourseID] == moodle.RoleStudent {
				out.Note = studentNote
				return out, nil
			}
			groupID := in.GroupID
			if group != "" {
				ids, errs, err := c.activityGroups([]moodle.Assignment{a}, group)
				switch {
				case err != nil:
					return nil, err
				case errs[a.ID] != nil:
					return nil, errs[a.ID]
				}
				groupID = ids[a.ID]
			}
			res, err = c.batch([]moodle.Req{moodle.ListParticipantsReq(a.ID, groupID)})
			if err != nil {
				return nil, err
			}
			ps, err := moodle.AssignParticipants(res[0])
			if err != nil {
				return nil, teacherRefusal(err)
			}
			// Moodle answers at most MaxListedParticipants: there may be more.
			out.Truncated = len(ps) >= moodle.MaxListedParticipants
			limit := maxNamesConcise
			if isFull {
				limit = moodle.MaxListedParticipants
			}
			for _, p := range ps {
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
