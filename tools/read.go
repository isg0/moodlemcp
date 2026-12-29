// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// Tool names.
const (
	ToolMyCourses       = "moodle_my_courses"
	ToolCourseContents  = "moodle_course_contents"
	ToolAssignments     = "moodle_assignments"
	ToolCalendar        = "moodle_calendar_events"
	ToolForums          = "moodle_forum_discussions"
	ToolForumPosts      = "moodle_forum_posts"
	ToolParticipants    = "moodle_course_participants"
	ToolQuizzes         = "moodle_quizzes"
	ToolQuizReview      = "moodle_quiz_review"
	ToolChoices         = "moodle_choices"
	ToolEntries         = "moodle_entries"
	ToolChoose          = "moodle_choose"
	ToolResources       = "moodle_course_resources"
	ToolGroups          = "moodle_my_groups"
	ToolRecordings      = "moodle_recordings"
	ToolListFunctions   = "moodle_list_functions"
	ToolDescribe        = "moodle_describe_function"
	ToolCallReadOnly    = "moodle_call_readonly"
	ToolMarkDone        = "moodle_mark_activity_done"
	ToolSaveSubmission  = "moodle_save_submission"
	ToolSaveFiles       = "moodle_save_submission_files" // with a data folder
	ToolSubmit          = "moodle_submit_assignment"
	ToolForumPost       = "moodle_forum_post"
	maxTextPerItem      = 8_000
	textBudget          = 120_000
	maxStatusPerCall    = 60
	defaultPerPage      = 20
	maxPerPage          = 50
	maxPostsPerCall     = 200
	maxCourseFanout     = 60
	maxEventsPerCall    = 200
	defaultFutureDays   = 60
	maxWindowDays       = 400
	maxRecordingsPerRun = 40
)

func builtins(k *kit) []*Tool {
	ts := []*Tool{
		k.overviewTool(), k.dueTool(), k.gradeSummaryTool(), k.admissionTool(), k.whatsNewTool(),
		k.myCoursesTool(), k.contentsTool(), k.assignmentsTool(),
		k.calendarTool(), k.forumsTool(), k.postsTool(),
		k.participantsTool(), k.quizzesTool(), k.quizReviewTool(), k.choicesTool(), k.entriesTool(), k.resourcesTool(), k.groupsTool(), k.recordingsTool(), k.notificationsTool(),
		k.gradingQueueTool(), k.submissionsTool(), k.readFileTool(), k.searchTool(),
		k.listFunctionsTool(), k.describeTool(), k.callReadOnlyTool(),
		k.markDoneTool(), k.chooseTool(), k.saveSubmissionTool(), k.submitTool(), k.forumPostTool(),
	}
	// A tool whose answer names the zone, or whose preview shows times,
	// reads the zone: its Functions say so too. The tools of
	// filteredTools take the semester and teacher filters.
	for _, t := range ts {
		if filteredTools[t.Name] {
			filterProps(t.InputSchema["properties"].(map[string]any))
			t.Functions = append(slices.Clone(t.Functions), moodle.FnCoursesByField)
		}
		if slices.Contains(t.Functions, moodle.FnCoursesByField) {
			// The semester filter reads the parent categories too.
			t.Functions = append(slices.Clone(t.Functions), moodle.FnCategories)
		}
		if hasZone(t.OutputSchema) || t.Name == ToolSaveSubmission || t.Name == ToolSubmit {
			t.zoned = true
			t.Functions = append(slices.Clone(t.Functions), moodle.ZoneFunctions()...)
		}
	}
	return ts
}

// filteredTools take the semester and teacher filters (filterProps,
// semester.go) on top of their term: the questions "this semester" and
// "Prof. X's courses" are asked of them.
var filteredTools = map[string]bool{ToolOverview: true, ToolDue: true, ToolWhatsNew: true}

// readTool builds a read tool whose handler decodes In and runs fn on an
// opened call.
func readTool[In any](k *kit, name, title, desc string, schema map[string]any, fns []string,
	fn func(c *call, in In) (any, error),
) *Tool {
	t := &Tool{
		Name: name, Title: title, Description: desc, Group: GroupRead,
		InputSchema: schema, Annotations: readAnn, Functions: fns,
	}
	t.Handler = func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
		var in In
		if err := decodeArgs(r.Args, &in); err != nil {
			return nil, err
		}
		c, err := k.open(ctx, s, p, t.Functions...)
		if err != nil {
			return nil, err
		}
		c.partial = partialTools[name]
		c.req = r
		c.wantZone = t.zoned
		if t.zoned {
			c.hostZone()
		}
		v, err := fn(c, in)
		if pv, ok := v.(*Preview); ok && err == nil {
			// The call waits for the user's approval (a tool that asks).
			return &Result{Preview: pv, Requests: c.ws.Requests}, nil
		}
		v = c.withZone(v)
		if err != nil {
			return &Result{Requests: c.ws.Requests}, err
		}
		if name != ToolReadFile {
			// File contents are never changed (contacts.go).
			v = c.contactsAnswer(v)
		}
		if c.late != nil {
			// What was read before the deadline, with the timeout:
			// the registry answers it marked incomplete.
			return c.result(v), c.late
		}
		return c.result(v), nil
	}
	return t
}

// moodle_my_courses

type coursesIn struct {
	termIn
	IncludeHidden bool   `json:"includeHidden,omitempty"`
	Detail        string `json:"detail,omitempty"`
}

type myCourse struct {
	ID        int64  `json:"id"`
	ShortName string `json:"shortName"`
	FullName  string `json:"fullName"`
	// Role is the user's role in the course (see overviewCourse).
	Role        string   `json:"role"`
	Start       *stamp   `json:"start,omitempty"`
	End         *stamp   `json:"end,omitempty"`
	Progress    *float64 `json:"progress,omitempty"`
	GradesShown bool     `json:"gradesShown"`
	// Detail full.
	Summary    string `json:"summary,omitempty"`
	IDNumber   string `json:"idNumber,omitempty"`
	Category   int64  `json:"category,omitempty"`
	Completed  bool   `json:"completed,omitempty"`
	LastAccess *stamp `json:"lastAccess,omitempty"`
	// Teachers are the course's contacts (Moodle's course contacts: the
	// teachers by default), names only.
	Teachers []string `json:"teachers,omitempty"`
}

type myCoursesOut struct {
	zoned
	answerMeta
	readErrors
	// Term is the term filter: its name, dates and the courses it left
	// out (see termView).
	Term    termView   `json:"term"`
	Courses []myCourse `json:"courses"`
	Count   int        `json:"count"`
	// RolesOmitted counts the courses whose role was not read (role
	// unknown): the role reads stop at maxCourseFanout courses, the
	// ones that started last; Note says so.
	RolesOmitted int `json:"rolesOmitted,omitempty"`
	// Semester and SemesterMatch: the semester filter and how the courses
	// matched it (see termView).
	Semester      string `json:"semester,omitempty"`
	SemesterMatch string `json:"semesterMatch,omitempty"`
	Note          string `json:"note,omitempty"`
	Stored        bool   `json:"stored"`
}

func (k *kit) myCoursesTool() *Tool {
	t := readTool(k, ToolMyCourses, "My Moodle courses",
		"The courses the user is enrolled in (that this connection may reach) in the term: Moodle id, short and full name, the user's role (student, tutor, teacher), dates, progress and whether the course shows grades; with detail full also summary, id number, category, completion, last access and teachers.",
		obj(filterProps(termProps(termCurrent, map[string]any{"includeHidden": boolProp("also courses the user hid from the dashboard"), "detail": detailProp()}))),
		[]string{moodle.FnUsersCourses, moodle.FnCourseProfiles, moodle.FnCoursesByField},
		func(c *call, in coursesIn) (any, error) {
			isFull := wantsFull(in.Detail)
			keep, view, err := in.filter(k.now().UTC(), termCurrent, c.knownZone)
			if err != nil {
				return nil, err
			}
			filter, err := courseFilterOf(in.Semester, in.Teacher)
			if err != nil {
				return nil, err
			}
			cs, err := c.courses(0)
			if err != nil {
				return nil, err
			}
			shown := slices.DeleteFunc(slices.Clone(cs), func(co moodle.Course) bool {
				if bool(co.Hidden) {
					if !in.IncludeHidden {
						return true
					}
					co.Hidden = false // asked for: judged by its dates alone
				}
				return !keep(co)
			})
			shown, infos, err := c.narrow(shown, filter, &view)
			if err != nil {
				return nil, err
			}
			for _, co := range cs {
				if !slices.ContainsFunc(shown, func(o moodle.Course) bool { return o.ID == co.ID }) {
					view.Excluded++
					if isFull {
						view.ExcludedNames = append(view.ExcludedNames, cmp.Or(co.ShortName, co.FullName))
					}
				}
			}
			if len(shown) == 0 && view.Name == termCurrent && view.Excluded > 0 && !filter.active() {
				view.Note = emptyTermNote
			}
			// The roles of the listed courses in one batch, at most
			// maxCourseFanout of them (the ones that started last).
			read, omitted := capCourses(shown)
			res, err := c.batch(c.roleReqs(read))
			if err != nil {
				return nil, err
			}
			var probs problems
			roles := c.roles(read, res, &probs)
			if isFull {
				infos = c.teachersOf(shown, infos, &probs)
			}
			out := myCoursesOut{Courses: []myCourse{}, RolesOmitted: omitted, Semester: view.Semester, SemesterMatch: view.SemesterMatch}
			out.Term = view
			out.Term.Semester, out.Term.SemesterMatch, out.Term.Note, out.Term.Teachers = "", "", "", nil
			out.failed(probs)
			if omitted > 0 {
				out.Note = "The roles of only the " + strconv.Itoa(maxCourseFanout) + " courses that started last were read; " +
					strconv.Itoa(omitted) + " earlier ones show role unknown (moodle_overview with a term or termFrom and termTo that matches them reads their roles)."
			}
			out.Note = joinNote(out.Note, view.Note)
			if len(shown) == 0 && filter.teacher != "" {
				out.Note = joinNote(out.Note, teacherNoneNote)
			}
			for _, co := range shown {
				role := cmp.Or(roles[co.ID], moodle.RoleUnknown)
				mc := myCourse{ID: co.ID, ShortName: co.ShortName, FullName: co.FullName, Role: role, Start: c.at(co.StartDate),
					End: c.at(co.EndDate), Progress: co.Progress, GradesShown: co.ShowGrades == nil || bool(*co.ShowGrades)}
				if isFull {
					mc.Summary = text(co.Summary, 1000)
					mc.IDNumber, mc.Category, mc.Completed, mc.LastAccess = co.IDNumber, co.Category, bool(co.Completed), c.at(co.LastAccess)
					if info, ok := infos[co.ID]; ok {
						mc.Teachers = clipNames(info.Teachers())
					}
				}
				out.Courses = append(out.Courses, mc)
			}
			out.Count = len(out.Courses)
			return out, nil
		})
	t.OutputSchema = outSchema[myCoursesOut](roleEnums)
	return t
}

// moodle_course_contents

type contentsIn struct {
	CourseID    int64  `json:"courseId,omitempty"`
	Course      string `json:"course,omitempty"`
	ModuleID    int64  `json:"moduleId,omitempty"`
	IncludeText *bool  `json:"includeText,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type contentFile struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Detail full.
	Path     string `json:"path,omitempty"`
	Size     int64  `json:"size,omitempty"`
	MIME     string `json:"mime,omitempty"`
	Type     string `json:"type,omitempty"`
	Modified *stamp `json:"modified,omitempty"`
}

type contentDate struct {
	Label string `json:"label"`
	At    *stamp `json:"at,omitempty"`
}

type contentCompletion struct {
	State       int    `json:"state"`
	CompletedAt *stamp `json:"completedAt,omitempty"`
	Manual      bool   `json:"manual"`
}

type contentActivity struct {
	CMID        int64              `json:"cmid"`
	Name        string             `json:"name"`
	Type        string             `json:"type"`
	Instance    int64              `json:"instance,omitempty"`
	URL         string             `json:"url,omitempty"`
	Open        bool               `json:"open"`
	Files       []contentFile      `json:"files"`
	Dates       []contentDate      `json:"dates,omitempty"`
	Description string             `json:"description,omitempty"`
	Restriction string             `json:"restriction,omitempty"`
	Completion  *contentCompletion `json:"completion,omitempty"`
}

type contentSection struct {
	ID          int64             `json:"id"`
	Number      int               `json:"number"`
	Name        string            `json:"name"`
	Activities  []contentActivity `json:"activities"`
	Summary     string            `json:"summary,omitempty"`
	Restriction string            `json:"restriction,omitempty"`
	// Detail full (sectiondates.go): the section's first and last minute
	// from the weekly course format or from dates in its name
	// (DatesFrom), Current when now is within them, Highlighted when the
	// teacher highlighted the section (Moodle's marker).
	Starts      *stamp `json:"starts,omitempty"`
	Ends        *stamp `json:"ends,omitempty"`
	DatesFrom   string `json:"datesFrom,omitempty"`
	Current     bool   `json:"current,omitempty"`
	Highlighted bool   `json:"highlighted,omitempty"`
}

type contentsOut struct {
	zoned
	answerMeta
	CourseID      int64            `json:"courseId"`
	Sections      []contentSection `json:"sections"`
	LeftOut       []string         `json:"leftOut,omitempty"`
	TextTruncated bool             `json:"textTruncated,omitempty"`
	Stored        bool             `json:"stored"`
}

func (k *kit) contentsTool() *Tool {
	t := readTool(k, ToolCourseContents, "Course contents",
		"The sections and activities of a course: each activity's course module id (cmid), type, name, link, description as text, dates, completion state, restriction and files (name and link without token; with detail full also path, size, type and change date, and section dates with the current and the highlighted section). With moduleId only that activity.",
		obj(map[string]any{
			"courseId":    courseIDProp,
			"course":      courseNameProp,
			"moduleId":    intProp("course module id (cmid) of one activity", 1, 0),
			"includeText": boolProp("include section summaries and activity descriptions (default true)"),
			"detail":      detailProp(),
		}),
		[]string{moodle.FnUsersCourses, moodle.FnContents, moodle.FnCoursesByField},
		func(c *call, in contentsIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			if in.CourseID < 1 {
				return nil, errNoCourse
			}
			if in.ModuleID < 0 {
				return nil, inputError("moduleId must be a positive number")
			}
			if err := c.allowed(in.CourseID); err != nil {
				return nil, err
			}
			res, err := c.one(moodle.ContentsReq(in.CourseID, in.ModuleID))
			if err != nil {
				return nil, err
			}
			secs, err := moodle.DecodeSections(res)
			if err != nil {
				return nil, err
			}
			var info *moodle.CourseInfo
			var infoErr error
			if isFull {
				info, infoErr = c.courseInfo(in.CourseID)
			}
			withText := in.IncludeText == nil || *in.IncludeText
			budget := textBudget
			clip := func(h string) string {
				if !withText || budget <= 0 {
					return ""
				}
				t := text(h, min(maxTextPerItem, budget))
				budget -= len([]rune(t))
				return t
			}
			out := contentsOut{CourseID: in.CourseID, Sections: []contentSection{}, LeftOut: moodle.Problems(secs)}
			if infoErr != nil {
				out.LeftOut = append(out.LeftOut, "course format, start and highlighted section (section dates only from names): "+PublicError(infoErr))
			}
			for _, s := range secs {
				// With a cmid Moodle answers every section (4.5 and 5.3);
				// only the module's own section belongs to the answer.
				if !holds(s, in.ModuleID) {
					continue
				}
				sec := contentSection{ID: s.ID, Number: s.Section, Name: s.Name, Activities: []contentActivity{}}
				for _, m := range s.Modules {
					a := contentActivity{CMID: m.ID, Name: m.Name, Type: m.ModName, URL: moodle.RedactURL(m.URL), Open: m.Open(),
						Files: c.contentFiles(m.Contents, isFull), Description: clip(m.Description)}
					if isFull {
						a.Instance = m.Instance
					}
					for _, d := range m.Dates {
						a.Dates = append(a.Dates, contentDate{Label: d.Label, At: c.at(d.Timestamp)})
					}
					if m.AvailabilityInfo != "" {
						a.Restriction = text(m.AvailabilityInfo, 1000)
					}
					if cd := m.CompletionData; cd != nil {
						a.Completion = &contentCompletion{State: cd.State, CompletedAt: c.at(cd.TimeCompleted),
							Manual: cd.IsAutomatic != nil && !bool(*cd.IsAutomatic)}
					}
					sec.Activities = append(sec.Activities, a)
				}
				sec.Summary = clip(s.Summary)
				if s.AvailabilityInfo != "" {
					sec.Restriction = text(s.AvailabilityInfo, 1000)
				}
				if isFull {
					c.datedSection(&sec, s, info, k.now())
				}
				out.Sections = append(out.Sections, sec)
			}
			out.TextTruncated = withText && budget <= 0
			return out, nil
		})
	t.OutputSchema = outSchema[contentsOut]()
	return t
}

// contentFiles are a module's files; detail full adds path, size, type
// and change date.
func (c *call) contentFiles(files []moodle.File, isFull bool) []contentFile {
	out := []contentFile{}
	for _, f := range files {
		cf := contentFile{Name: f.FileName, URL: moodle.RedactURL(f.FileURL)}
		if isFull {
			cf.Path, cf.Size, cf.MIME, cf.Type, cf.Modified = f.FilePath, f.FileSize, f.MimeType, f.Type, c.at(f.TimeModified)
		}
		out = append(out, cf)
	}
	return out
}

// holds tells whether a section holds the module cmid (any section when
// cmid is 0).
func holds(s moodle.Section, cmid int64) bool {
	return cmid == 0 || slices.ContainsFunc(s.Modules, func(m moodle.Module) bool { return m.ID == cmid })
}

// moodle_assignments

type assignmentsIn struct {
	termIn
	CourseID   int64  `json:"courseId,omitempty"`
	Course     string `json:"course,omitempty"`
	WithStatus *bool  `json:"withStatus,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

type assignStatus struct {
	Submission string `json:"submission,omitempty"`
	Grading    string `json:"grading,omitempty"`
	Extension  *stamp `json:"extension,omitempty"`
	Grade      string `json:"grade,omitempty"`
	GradedAt   *stamp `json:"gradedAt,omitempty"`
	Error      string `json:"error,omitempty"`
	// Detail full.
	Modified *stamp `json:"modified,omitempty"`
	Locked   bool   `json:"locked,omitempty"`
}

type assignItem struct {
	ID       int64  `json:"id"`
	CMID     int64  `json:"cmid"`
	CourseID int64  `json:"courseId"`
	Course   string `json:"course,omitempty"`
	Name     string `json:"name"`
	Opens    *stamp `json:"opens,omitempty"`
	Due      *stamp `json:"due,omitempty"`
	Cutoff   *stamp `json:"cutoff,omitempty"`
	// MaxGrade is the maximum in points; none for an assignment graded
	// on a scale (Scale) or not graded.
	MaxGrade *float64      `json:"maxGrade,omitempty"`
	Scale    bool          `json:"scale,omitempty"`
	Intro    string        `json:"intro,omitempty"`
	Status   *assignStatus `json:"status,omitempty"`
	// Detail full.
	GradingDue *stamp `json:"gradingDue,omitempty"`
	HandInStep bool   `json:"handInStep,omitempty"`
}

type assignmentsOut struct {
	zoned
	answerMeta
	readErrors
	Term            termView     `json:"term"`
	Assignments     []assignItem `json:"assignments"`
	Count           int          `json:"count"`
	StatusTruncated bool         `json:"statusTruncated,omitempty"`
	StatusOmitted   int          `json:"statusOmitted,omitempty"`
	Stored          bool         `json:"stored"`
}

func (k *kit) assignmentsTool() *Tool {
	t := readTool(k, ToolAssignments, "Assignments and my submission status",
		"The assignments of this semester's courses or of one course: id, cmid, course, name, open, due and cut-off dates, maximum grade, the instructions as text and (withStatus, default true) the user's own submission status, grading status, grade and extension; with detail full also the grading due date and whether there is a hand-in step.",
		obj(termProps(termCurrent, map[string]any{"courseId": optionalCourseProp, "course": courseNameProp,
			"withStatus": boolProp("read the user's submission status of each assignment (default true, at most 60, the ones due closest to now)"),
			"detail":     detailProp()})),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnSubmissionStatus},
		func(c *call, in assignmentsIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			now := k.now().UTC()
			cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, isFull)
			if err != nil {
				return nil, err
			}
			out := assignmentsOut{Term: view, Assignments: []assignItem{}}
			if len(cs) == 0 {
				return out, nil
			}
			names := courseNames(cs)
			res, err := c.one(moodle.AssignmentsReq(courseIDs(cs)))
			if err != nil {
				return nil, err
			}
			byCourse, err := moodle.AssignmentsByCourse(res)
			if err != nil {
				return nil, err
			}
			// The courses were checked by termCourses: only their
			// assignments are kept.
			var list []moodle.Assignment
			for _, id := range courseIDs(cs) {
				list = append(list, byCourse[id]...)
			}
			// The status reads are capped: the assignments due closest to
			// now come first.
			n := now.Unix()
			slices.SortStableFunc(list, func(a, b moodle.Assignment) int {
				return cmp.Compare(distance(a.DueDate, n), distance(b.DueDate, n))
			})
			withStatus := (in.WithStatus == nil || *in.WithStatus) && c.ws.Has(moodle.FnSubmissionStatus)
			var reqs []moodle.Req
			if withStatus {
				for _, a := range list[:min(len(list), maxStatusPerCall)] {
					reqs = append(reqs, moodle.SubmissionStatusReq(a.ID))
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			budget := textBudget
			var probs problems
			for i, a := range list {
				intro := text(a.Intro, min(2000, max(budget, 0)))
				budget -= len([]rune(intro))
				item := assignItem{ID: a.ID, CMID: a.CMID, CourseID: a.Course, Course: names[a.Course], Name: a.Name, Opens: c.at(a.AllowFrom),
					Due: c.at(a.DueDate), Cutoff: c.at(a.CutoffDate), Intro: intro}
				item.MaxGrade, item.Scale = assignMax(a.Grade)
				if isFull {
					item.GradingDue, item.HandInStep = c.at(a.GradingDueDate), bool(a.SubmissionDrafts)
				}
				if i < len(answers) {
					var st moodle.SubmissionStatus
					if err := moodle.Decode(answers[i], &st); err != nil {
						item.Status = &assignStatus{Error: PublicError(err)}
						probs.add("status of "+a.Name, err)
					} else {
						item.Status = submissionStatus(&st, isFull, c.location())
					}
				}
				out.Assignments = append(out.Assignments, item)
			}
			out.Count = len(out.Assignments)
			out.failed(probs)
			if withStatus && len(list) > maxStatusPerCall {
				out.StatusTruncated, out.StatusOmitted = true, len(list)-maxStatusPerCall
			}
			return out, nil
		})
	t.OutputSchema = outSchema[assignmentsOut]()
	return t
}

// assignMax is an assignment's maximum from Moodle's grade: points when
// positive; a negative grade is a scale's id (scale true); 0 is no grade.
func assignMax(grade float64) (points *float64, scale bool) {
	switch {
	case grade > 0:
		return ptr(grade), false
	case grade < 0:
		return nil, true
	}
	return nil, false
}

// statusOf is the user's submission status as the write previews show
// it, its times in loc (named under timezone).
func statusOf(st *moodle.SubmissionStatus, loc *time.Location) map[string]any {
	out := map[string]any{"submission": "none", "timezone": zoneName(loc.String())}
	if sub := st.Own(); sub != nil {
		out["submission"] = sub.Status
		out["modified"] = minuteAt(sub.TimeModified, loc)
	}
	if la := st.LastAttempt; la != nil {
		out["grading"] = la.GradingStatus
		out["locked"] = bool(la.Locked)
		if la.ExtensionDueDate != nil {
			out["extension"] = minuteAt(*la.ExtensionDueDate, loc)
		}
	}
	if fb := st.Feedback; fb != nil {
		out["grade"] = moodle.HTMLText(fb.GradeForDisplay)
		out["gradedAt"] = minuteAt(fb.GradedDate, loc)
	}
	return out
}

// submissionStatus is the user's submission status of an assignment.
func submissionStatus(st *moodle.SubmissionStatus, isFull bool, loc *time.Location) *assignStatus {
	out := &assignStatus{Submission: "none"}
	if sub := st.Own(); sub != nil {
		out.Submission = sub.Status
		if isFull {
			out.Modified = minuteAt(sub.TimeModified, loc)
		}
	}
	if la := st.LastAttempt; la != nil {
		out.Grading = la.GradingStatus
		if isFull {
			out.Locked = bool(la.Locked)
		}
		if la.ExtensionDueDate != nil {
			out.Extension = minuteAt(*la.ExtensionDueDate, loc)
		}
	}
	if fb := st.Feedback; fb != nil {
		out.Grade = moodle.HTMLText(fb.GradeForDisplay)
		out.GradedAt = minuteAt(fb.GradedDate, loc)
	}
	return out
}

// moodle_calendar_events

type calendarIn struct {
	CourseID   int64  `json:"courseId,omitempty"`
	Course     string `json:"course,omitempty"`
	PastDays   int    `json:"pastDays,omitempty"`
	FutureDays *int   `json:"futureDays,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

type calendarEvent struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	CourseID int64  `json:"courseId,omitempty"`
	Course   string `json:"course,omitempty"`
	Module   string `json:"module,omitempty"`
	// CMID is the course module id of an activity's event (none for a
	// course or group event, or when Moodle does not give it).
	CMID            int64  `json:"cmid,omitempty"`
	Start           *stamp `json:"start,omitempty"`
	DurationSeconds int64  `json:"durationSeconds,omitempty"`
	// Detail full.
	ID          int64  `json:"id,omitempty"`
	Instance    int64  `json:"instance,omitempty"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
}

type calendarOut struct {
	zoned
	From      stamp           `json:"from"`
	To        stamp           `json:"to"`
	Events    []calendarEvent `json:"events"`
	Truncated bool            `json:"truncated,omitempty"`
	Omitted   int             `json:"omitted,omitempty"`
	// Errors and Incomplete: an activity lookup failed (its events lack
	// the cmid).
	Errors     []string `json:"errors,omitempty"`
	Incomplete bool     `json:"incomplete,omitempty"`
	Stored     bool     `json:"stored"`
}

func (k *kit) calendarTool() *Tool {
	t := readTool(k, ToolCalendar, "Calendar events",
		"Course, group and activity events (lectures, exams, deadlines) of one course or every course in a window around today: name, type, module, the activity's cmid, start and duration; with detail full also the description as text and the event ids. Never the user's private events.",
		obj(map[string]any{
			"courseId":   optionalCourseProp,
			"course":     courseNameProp,
			"pastDays":   intProp("whole days back before today (default 0)", 0, maxWindowDays),
			"futureDays": intProp("whole days ahead after today (default 60; 0: today only)", 0, maxWindowDays),
			"detail":     detailProp(),
		}),
		[]string{moodle.FnUsersCourses, moodle.FnCalendarEvents, moodle.FnModuleByInstance},
		func(c *call, in calendarIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			future := defaultFutureDays
			if in.FutureDays != nil {
				future = *in.FutureDays
			}
			if in.PastDays < 0 || future < 0 || in.PastDays > maxWindowDays || future > maxWindowDays {
				return nil, inputError("pastDays and futureDays must be between 0 and 400")
			}
			cs, err := c.courses(in.CourseID)
			if err != nil {
				return nil, err
			}
			// Whole days of the user's zone: today starts at the user's
			// midnight, so this morning's events are in the window.
			from, to := dayWindow(k.now(), c.location(), in.PastDays, future)
			out := calendarOut{From: stamp(from), To: stamp(to), Events: []calendarEvent{}}
			if len(cs) == 0 {
				return out, nil
			}
			names := courseNames(cs)
			res, err := c.one(moodle.CalendarEventsReq(courseIDs(cs), from, to))
			if err != nil {
				return nil, err
			}
			evs, err := moodle.CalendarEvents(res)
			if err != nil {
				return nil, err
			}
			slices.SortStableFunc(evs, func(a, b moodle.CalendarEvent) int { return cmp.Compare(a.TimeStart, b.TimeStart) })
			ids := make([]int64, 0, len(evs))
			for _, e := range evs {
				ids = append(ids, e.CourseID)
			}
			allowed, err := c.allowedSet(ids)
			if err != nil {
				return nil, err
			}
			var keep []moodle.CalendarEvent
			for i, e := range evs {
				if e.CourseID > 0 && !allowed[e.CourseID] || e.EventType == "user" || e.EventType == "site" {
					continue
				}
				if len(keep) >= maxEventsPerCall {
					out.Truncated, out.Omitted = true, len(evs)-i
					break
				}
				keep = append(keep, e)
			}
			var probs problems
			cmids := c.activityCMIDs(keep, &probs)
			site := c.ws.Base.String()
			for _, e := range keep {
				ev := calendarEvent{Name: e.Name, Type: e.EventType, CourseID: e.CourseID, Course: names[e.CourseID], Module: e.ModuleName,
					CMID: cmids[modKey{e.ModuleName, e.Instance}], Start: c.at(e.TimeStart), DurationSeconds: e.TimeDuration}
				if isFull {
					ev.ID, ev.Instance, ev.Description = e.ID, e.Instance, text(e.Description, 2000)
					if ev.CMID > 0 {
						ev.URL = site + "/mod/" + e.ModuleName + "/view.php?id=" + strconv.FormatInt(ev.CMID, 10)
					}
				}
				out.Events = append(out.Events, ev)
			}
			out.Errors, out.Incomplete = probs, probs.any()
			return out, nil
		})
	t.OutputSchema = outSchema[calendarOut]()
	return t
}

// activityCMIDs finds the course module of each activity the events
// belong to, one lookup per activity in one batch: Moodle's calendar
// answer names an activity only by its module and instance. An activity
// Moodle refuses or does not find, one of another course than its event
// and a site without the lookup give none; a failed read is a problem.
func (c *call) activityCMIDs(evs []moodle.CalendarEvent, probs *problems) map[modKey]int64 {
	if !c.ws.Has(moodle.FnModuleByInstance) {
		return nil
	}
	courseOf := map[modKey]int64{}
	var keys []modKey
	for _, e := range evs {
		k := modKey{e.ModuleName, e.Instance}
		if _, seen := courseOf[k]; seen || !reModName.MatchString(e.ModuleName) || e.Instance <= 0 {
			continue
		}
		courseOf[k] = e.CourseID
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil
	}
	reqs := make([]moodle.Req, len(keys))
	for i, k := range keys {
		reqs[i] = moodle.ModuleByInstanceReq(k.mod, k.instance)
	}
	res, err := c.batch(reqs)
	if err != nil {
		probs.add("activity ids", err)
		return nil
	}
	out := map[modKey]int64{}
	for i, k := range keys {
		cm, err := moodle.DecodeCourseModule(res[i])
		switch {
		case err != nil && !moodle.Refused(err):
			probs.add("activity id of "+k.mod+" "+strconv.FormatInt(k.instance, 10), err)
		case err == nil && cm.ID > 0 && cm.Course == courseOf[k]:
			out[k] = cm.ID
		}
	}
	return out
}

// reModName is a Moodle module name (assign, quiz, bigbluebuttonbn).
var reModName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// moodle_quizzes

type courseOptIn struct {
	CourseID int64  `json:"courseId,omitempty"`
	Course   string `json:"course,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type quizItem struct {
	ID       int64  `json:"id"`
	CMID     int64  `json:"cmid"`
	CourseID int64  `json:"courseId"`
	Course   string `json:"course,omitempty"`
	Name     string `json:"name"`
	Opens    *stamp `json:"opens,omitempty"`
	Closes   *stamp `json:"closes,omitempty"`
	// Due is the quiz's due date (Moodle 5.x; none in 4.5): late after
	// it, while the quiz may stay open until Closes.
	Due              *stamp `json:"due,omitempty"`
	TimeLimitSeconds int64  `json:"timeLimitSeconds,omitempty"`
	// AttemptsAllowed is the number of attempts; Moodle's 0 means
	// unlimited (UnlimitedAttempts).
	AttemptsAllowed   int64    `json:"attemptsAllowed,omitempty"`
	UnlimitedAttempts bool     `json:"unlimitedAttempts,omitempty"`
	MaxGrade          float64  `json:"maxGrade"`
	BestGrade         *float64 `json:"bestGrade,omitempty"`
	// Detail full.
	Intro string `json:"intro,omitempty"`
}

type quizzesOut struct {
	zoned
	answerMeta
	readErrors
	Quizzes            []quizItem `json:"quizzes"`
	BestGradeTruncated bool       `json:"bestGradeTruncated,omitempty"`
	BestGradeOmitted   int        `json:"bestGradeOmitted,omitempty"`
	Stored             bool       `json:"stored"`
}

func (k *kit) quizzesTool() *Tool {
	t := readTool(k, ToolQuizzes, "Quizzes and my best grades",
		"The quizzes of one course or every course: id, cmid, name, open, due (Moodle 5.x) and close times, time limit, attempts allowed, maximum grade and the user's best grade; with detail full also the description.",
		obj(map[string]any{"courseId": optionalCourseProp, "course": courseNameProp, "detail": detailProp()}),
		[]string{moodle.FnUsersCourses, moodle.FnQuizzes, moodle.FnQuizBestGrade},
		func(c *call, in courseOptIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			acts, names, err := c.byCourses(moodle.FnQuizzes, in.CourseID)
			if err != nil {
				return nil, err
			}
			var reqs []moodle.Req
			if c.ws.Has(moodle.FnQuizBestGrade) {
				for _, q := range acts[:min(len(acts), maxStatusPerCall)] {
					reqs = append(reqs, moodle.QuizBestGradeReq(q.ID))
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			out := quizzesOut{Quizzes: []quizItem{}}
			var probs problems
			for i, q := range acts {
				item := quizItem{ID: q.ID, CMID: q.CourseModule, CourseID: q.Course, Course: names[q.Course], Name: q.Name, Opens: c.at(q.TimeOpen),
					Closes: c.at(q.TimeClose), Due: c.at(q.DueDate), TimeLimitSeconds: q.TimeLimit, AttemptsAllowed: q.Attempts, UnlimitedAttempts: q.Attempts == 0, MaxGrade: q.Grade}
				if isFull {
					item.Intro = text(q.Intro, 1000)
				}
				if i < len(answers) {
					best, err := moodle.QuizBestGrade(answers[i])
					if err != nil {
						probs.add("best grade of "+q.Name, err)
					}
					item.BestGrade = best
				}
				out.Quizzes = append(out.Quizzes, item)
			}
			out.failed(probs)
			if len(reqs) > 0 && len(acts) > maxStatusPerCall {
				out.BestGradeTruncated, out.BestGradeOmitted = true, len(acts)-maxStatusPerCall
			}
			return out, nil
		})
	t.OutputSchema = outSchema[quizzesOut]()
	return t
}

// byCourses reads one *_by_courses function for a course or every course,
// keeping only allowed courses.
func (c *call) byCourses(function string, courseID int64) ([]moodle.Activity, map[int64]string, error) {
	cs, err := c.courses(courseID)
	if err != nil {
		return nil, nil, err
	}
	if len(cs) == 0 {
		return nil, nil, nil
	}
	res, err := c.one(moodle.ByCoursesReq(function, courseIDs(cs)))
	if err != nil {
		return nil, nil, err
	}
	acts, err := moodle.Activities(res)
	if err != nil {
		return nil, nil, err
	}
	allowed, err := c.allowedSet(activityCourses(acts))
	if err != nil {
		return nil, nil, err
	}
	return slices.DeleteFunc(acts, func(a moodle.Activity) bool { return !allowed[a.Course] }), courseNames(cs), nil
}

// activityCourses are the course ids of activities, in their order.
func activityCourses(acts []moodle.Activity) []int64 {
	out := make([]int64, 0, len(acts))
	for _, a := range acts {
		out = append(out, a.Course)
	}
	return out
}

// moodle_course_resources

type resourcesIn struct {
	termIn
	CourseID        int64    `json:"courseId,omitempty"`
	Course          string   `json:"course,omitempty"`
	Kinds           []string `json:"kinds,omitempty"`
	Detail          string   `json:"detail,omitempty"`
	IncludePasscode bool     `json:"includePasscode,omitempty"`
}

// passcodeProp is the includePasscode argument: the user asked for a
// meeting's link with its passcode.
var passcodeProp = boolProp("keep meeting passcodes (removed by default); only when the user asks for them")

// keepPasscodes is embedded in an answer that may keep meeting
// passcodes (passcodeKeeper).
type keepPasscodes struct{ keep bool }

func (k keepPasscodes) keepsPasscodes() bool { return k.keep }

// meetingURL is a link with its credentials removed, and its meeting
// passcode too unless keep.
func meetingURL(raw string, keep bool) string {
	if keep {
		return moodle.RedactURLKeepPasscodes(raw)
	}
	return moodle.RedactURL(raw)
}

type resourceItem struct {
	ID       int64  `json:"id"`
	CMID     int64  `json:"cmid"`
	CourseID int64  `json:"courseId"`
	Name     string `json:"name"`
	Intro    string `json:"intro,omitempty"`
	Content  string `json:"content,omitempty"`
	// ContentTruncated: the page's content was cut (or left out) to fit.
	ContentTruncated bool   `json:"contentTruncated,omitempty"`
	Target           string `json:"target,omitempty"`
	Modified         *stamp `json:"modified,omitempty"`
}

// resourcesOut has a list per kind asked for, or the error of its read.
type resourcesOut struct {
	zoned
	answerMeta
	keepPasscodes
	readErrors
	Term          termView        `json:"term"`
	Pages         *[]resourceItem `json:"pages,omitempty"`
	Resources     *[]resourceItem `json:"resources,omitempty"`
	URLs          *[]resourceItem `json:"urls,omitempty"`
	Folders       *[]resourceItem `json:"folders,omitempty"`
	PageError     string          `json:"pageError,omitempty"`
	ResourceError string          `json:"resourceError,omitempty"`
	URLError      string          `json:"urlError,omitempty"`
	FolderError   string          `json:"folderError,omitempty"`
	Stored        bool            `json:"stored"`
}

// slot returns where a kind's list and error go.
func (o *resourcesOut) slot(kind string) (**[]resourceItem, *string) {
	switch kind {
	case "page":
		return &o.Pages, &o.PageError
	case "resource":
		return &o.Resources, &o.ResourceError
	case "url":
		return &o.URLs, &o.URLError
	}
	return &o.Folders, &o.FolderError
}

// kindMissing is the error of a kind whose function the site does not
// offer to the token.
const kindMissing = "this Moodle site does not offer this kind to the token"

var resourceKinds = map[string]string{"page": moodle.FnPages, "resource": moodle.FnResources, "url": moodle.FnURLs, "folder": moodle.FnFolders}

func (k *kit) resourcesTool() *Tool {
	t := readTool(k, ToolResources, "Pages, files and links",
		"Page, file (resource), link (url) and folder activities of one course or the term's: name, cmid, description, page text, link target; full adds the last change. File links: moodle_course_contents.",
		obj(termProps(termCurrent, map[string]any{
			"courseId": optionalCourseProp,
			"course":   courseNameProp,
			"kinds": map[string]any{"type": "array", "description": "which kinds (default all)", "uniqueItems": true,
				"items": map[string]any{"type": "string", "enum": []string{"page", "resource", "url", "folder"}}},
			"detail":          detailProp(),
			"includePasscode": passcodeProp,
		})),
		[]string{moodle.FnUsersCourses, moodle.FnPages, moodle.FnResources, moodle.FnURLs, moodle.FnFolders},
		func(c *call, in resourcesIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			kinds := in.Kinds
			if len(kinds) == 0 {
				kinds = []string{"page", "resource", "url", "folder"}
			}
			cs, view, err := c.termCourses(in.CourseID, in.termIn, k.now().UTC(), termCurrent, isFull)
			if err != nil {
				return nil, err
			}
			var reqs []moodle.Req
			var names []string
			out := resourcesOut{keepPasscodes: keepPasscodes{in.IncludePasscode}, Term: view}
			for _, kind := range kinds {
				fn, ok := resourceKinds[kind]
				if !ok {
					return nil, inputError("kinds: page, resource, url or folder")
				}
				switch {
				case !c.ws.Has(fn):
					_, msg := out.slot(kind)
					*msg = kindMissing
				case len(cs) > 0:
					reqs = append(reqs, moodle.ByCoursesReq(fn, courseIDs(cs)))
					names = append(names, kind)
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			budget := textBudget
			var probs problems
			acts := make([][]moodle.Activity, len(names))
			errs := make([]error, len(names))
			var ids []int64
			for i := range names {
				acts[i], errs[i] = moodle.Activities(answers[i])
				ids = append(ids, activityCourses(acts[i])...)
			}
			allowed, err := c.allowedSet(ids)
			if err != nil {
				return nil, err
			}
			for i, kind := range names {
				dst, msg := out.slot(kind)
				if err := errs[i]; err != nil {
					*msg = PublicError(err)
					probs.add(kind+" list", err)
					continue
				}
				list := []resourceItem{}
				for _, a := range acts[i] {
					if !allowed[a.Course] {
						continue
					}
					item := resourceItem{ID: a.ID, CMID: a.CourseModule, CourseID: a.Course, Name: a.Name, Intro: text(a.Intro, 1000)}
					if isFull {
						item.Modified = c.at(a.TimeModified)
					}
					if kind == "page" {
						item.Content, item.ContentTruncated = clipText(a.Content, min(maxTextPerItem, max(budget, 0)))
						budget -= len([]rune(item.Content))
					}
					if kind == "url" {
						item.Target = meetingURL(a.ExternalURL, in.IncludePasscode)
					}
					list = append(list, item)
				}
				*dst = &list
			}
			out.failed(probs)
			return out, nil
		})
	t.OutputSchema = outSchema[resourcesOut]()
	return t
}

// moodle_my_groups

type groupItem struct {
	CourseID    int64  `json:"courseId"`
	Course      string `json:"course,omitempty"`
	ID          int64  `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Error       string `json:"error,omitempty"`
}

type groupsIn struct {
	termIn
	CourseID int64  `json:"courseId,omitempty"`
	Course   string `json:"course,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type groupsOut struct {
	readErrors
	Term      termView    `json:"term"`
	Groups    []groupItem `json:"groups"`
	Truncated bool        `json:"truncated,omitempty"`
	Omitted   int         `json:"omitted,omitempty"`
	Note      string      `json:"note,omitempty"`
	Stored    bool        `json:"stored"`
}

func (k *kit) groupsTool() *Tool {
	t := readTool(k, ToolGroups, "My groups",
		"The user's own groups (tutorial groups) in one course or the term's courses: name and description (cut short unless detail full). Never other people's groups or members.",
		obj(termProps(termCurrent, map[string]any{"courseId": optionalCourseProp, "course": courseNameProp, "detail": detailProp()})),
		[]string{moodle.FnUsersCourses, moodle.FnUserGroups},
		func(c *call, in groupsIn) (any, error) {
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
			if err := c.ws.Need(moodle.FnUserGroups); err != nil {
				return nil, err
			}
			omitted := view.Omitted
			descLen := 300
			if isFull {
				descLen = 2000
			}
			reqs := make([]moodle.Req, 0, len(cs))
			for _, co := range cs {
				reqs = append(reqs, moodle.UserGroupsReq(co.ID, c.ws.Info.UserID))
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			out := groupsOut{Term: view, Groups: []groupItem{}, Truncated: omitted > 0, Omitted: omitted, Note: view.Note}
			out.Term.Note = ""
			var probs problems
			for i, co := range cs {
				gs, err := moodle.UserGroups(answers[i])
				if err != nil {
					out.Groups = append(out.Groups, groupItem{CourseID: co.ID, Course: co.ShortName, Error: PublicError(err)})
					probs.add(co.ShortName+" groups", err)
					continue
				}
				for _, g := range gs {
					out.Groups = append(out.Groups, groupItem{CourseID: co.ID, Course: co.ShortName, ID: g.ID, Name: g.Name,
						Description: text(g.Description, descLen)})
				}
			}
			out.failed(probs)
			return out, nil
		})
	t.OutputSchema = outSchema[groupsOut]()
	return t
}

// moodle_recordings

type recordingItem struct {
	Name     string `json:"name"`
	At       *stamp `json:"at,omitempty"`
	Playback string `json:"playback,omitempty"`
}

type roomItem struct {
	CourseID   int64           `json:"courseId"`
	Course     string          `json:"course,omitempty"`
	Name       string          `json:"name"`
	Recordings []recordingItem `json:"recordings,omitempty"`
	Error      string          `json:"error,omitempty"`
	// Detail full.
	ID   int64 `json:"id,omitempty"`
	CMID int64 `json:"cmid,omitempty"`
}

type recordingsIn struct {
	courseOptIn
	IncludePasscode bool `json:"includePasscode,omitempty"`
}

type recordingsOut struct {
	zoned
	answerMeta
	keepPasscodes
	readErrors
	Rooms               []roomItem `json:"rooms"`
	RecordingsTruncated bool       `json:"recordingsTruncated,omitempty"`
	RecordingsOmitted   int        `json:"recordingsOmitted,omitempty"`
	// Note says that no course has a room, so an empty answer is not
	// taken for a failure.
	Note   string `json:"note,omitempty"`
	Stored bool   `json:"stored"`
}

func (k *kit) recordingsTool() *Tool {
	t := readTool(k, ToolRecordings, "Lecture recordings",
		"The BigBlueButton rooms of one course or every course and their recordings: name, date and playback link; with detail full also the rooms' ids.",
		obj(map[string]any{"courseId": optionalCourseProp, "course": courseNameProp, "detail": detailProp(), "includePasscode": passcodeProp}),
		[]string{moodle.FnUsersCourses, moodle.FnBBB, moodle.FnBBBRecordings},
		func(c *call, in recordingsIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			rooms, names, err := c.byCourses(moodle.FnBBB, in.CourseID)
			if err != nil {
				return nil, err
			}
			var reqs []moodle.Req
			if c.ws.Has(moodle.FnBBBRecordings) {
				for _, r := range rooms[:min(len(rooms), maxRecordingsPerRun)] {
					reqs = append(reqs, moodle.RecordingsReq(r.ID))
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			out := recordingsOut{Rooms: []roomItem{}, keepPasscodes: keepPasscodes{in.IncludePasscode}}
			var probs problems
			for i, r := range rooms {
				room := roomItem{CourseID: r.Course, Course: names[r.Course], Name: r.Name}
				if isFull {
					room.ID, room.CMID = r.ID, r.CourseModule
				}
				if i < len(answers) {
					recs, err := moodle.Recordings(answers[i])
					if err != nil {
						room.Error = PublicError(err)
						probs.add("recordings of "+r.Name, err)
					}
					room.Recordings = []recordingItem{}
					for _, rec := range recs {
						room.Recordings = append(room.Recordings, recordingItem{Name: rec.Name, At: c.at(rec.At), Playback: meetingURL(rec.Playback, in.IncludePasscode)})
					}
				}
				out.Rooms = append(out.Rooms, room)
			}
			out.failed(probs)
			if len(rooms) == 0 {
				out.Note = "no BigBlueButton rooms in the " + strconv.Itoa(len(names)) + map[bool]string{true: " course", false: " courses"}[len(names) == 1] + " looked at"
			}
			if len(reqs) > 0 && len(rooms) > maxRecordingsPerRun {
				out.RecordingsTruncated, out.RecordingsOmitted = true, len(rooms)-maxRecordingsPerRun
			}
			return out, nil
		})
	t.OutputSchema = outSchema[recordingsOut]()
	return t
}

// trimSubject cuts a subject to Moodle's 255 characters.
func trimSubject(s string) string { return moodle.Clip(strings.TrimSpace(s), 255) }
