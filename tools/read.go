// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"slices"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// Tool names.
const (
	ToolSiteInfo        = "moodle_site_info"
	ToolMyCourses       = "moodle_my_courses"
	ToolCourseContents  = "moodle_course_contents"
	ToolAssignments     = "moodle_assignments"
	ToolGradeItems      = "moodle_grade_items"
	ToolCourseGrades    = "moodle_course_grades"
	ToolCalendar        = "moodle_calendar_events"
	ToolUpcoming        = "moodle_upcoming_deadlines"
	ToolForums          = "moodle_forum_discussions"
	ToolForumPosts      = "moodle_forum_posts"
	ToolParticipants    = "moodle_course_participants"
	ToolQuizzes         = "moodle_quizzes"
	ToolResources       = "moodle_course_resources"
	ToolGroups          = "moodle_my_groups"
	ToolRecordings      = "moodle_recordings"
	ToolListFunctions   = "moodle_list_functions"
	ToolDescribe        = "moodle_describe_function"
	ToolCallReadOnly    = "moodle_call_readonly"
	ToolMarkDone        = "moodle_mark_activity_done"
	ToolSaveSubmission  = "moodle_save_submission"
	ToolSubmit          = "moodle_submit_assignment"
	ToolForumPost       = "moodle_forum_post"
	maxTextPerItem      = 8_000
	textBudget          = 120_000
	maxStatusPerCall    = 60
	defaultPerPage      = 20
	maxPerPage          = 50
	maxPostsPerCall     = 200
	liveNote            = "Live from Moodle, read-only; nothing is stored."
	maxCourseFanout     = 60
	maxEventsPerCall    = 200
	defaultFutureDays   = 60
	maxWindowDays       = 400
	maxRecordingsPerRun = 40
)

func builtins(k *kit) []*Tool {
	return []*Tool{
		k.siteInfoTool(), k.myCoursesTool(), k.contentsTool(), k.assignmentsTool(), k.gradeItemsTool(),
		k.courseGradesTool(), k.calendarTool(), k.upcomingTool(), k.forumsTool(), k.postsTool(),
		k.participantsTool(), k.quizzesTool(), k.resourcesTool(), k.groupsTool(), k.recordingsTool(),
		k.listFunctionsTool(), k.describeTool(), k.callReadOnlyTool(),
		k.markDoneTool(), k.saveSubmissionTool(), k.submitTool(), k.forumPostTool(),
	}
}

// readTool builds a read tool whose handler decodes In and runs fn on an
// opened call.
func readTool[In any](k *kit, name, title, desc string, schema map[string]any, fns []string,
	fn func(c *call, in In) (any, error),
) *Tool {
	return &Tool{
		Name: name, Title: title, Description: desc + " " + liveNote, Group: GroupRead,
		InputSchema: schema, Annotations: readAnn, Functions: fns,
		Handler: func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
			var in In
			if err := decodeArgs(r.Args, &in); err != nil {
				return nil, err
			}
			c, err := k.open(ctx, s, p)
			if err != nil {
				return nil, err
			}
			v, err := fn(c, in)
			if err != nil {
				return &Result{Requests: c.ws.Requests}, err
			}
			return c.result(v), nil
		},
	}
}

// moodle_site_info

func (k *kit) siteInfoTool() *Tool {
	return readTool(k, ToolSiteInfo, "Moodle site and user",
		"The Moodle site (name, release) and the signed-in user (name, user id), and how many web service functions the token may call.",
		obj(map[string]any{}), []string{moodle.SiteInfoFunction},
		func(c *call, _ struct{}) (any, error) {
			i := c.ws.Info
			return map[string]any{
				"site": i.SiteName, "siteUrl": i.SiteURL, "release": i.Release, "version": i.Version, "lang": i.Lang,
				"user":      map[string]any{"id": i.UserID, "username": i.Username, "fullName": i.FullName},
				"functions": len(i.Functions), "batching": c.ws.Batching(), "stored": false,
			}, nil
		})
}

// moodle_my_courses

type coursesIn struct {
	IncludeHidden bool `json:"includeHidden,omitempty"`
}

func (k *kit) myCoursesTool() *Tool {
	return readTool(k, ToolMyCourses, "My Moodle courses",
		"The courses the user is enrolled in (that this connection may reach): Moodle id, short and full name, category id, dates, progress, last access and whether the course shows grades.",
		obj(map[string]any{"includeHidden": boolProp("also courses the user hid from the dashboard")}),
		[]string{moodle.FnUsersCourses},
		func(c *call, in coursesIn) (any, error) {
			cs, err := c.courses(0)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, co := range cs {
				if bool(co.Hidden) && !in.IncludeHidden {
					continue
				}
				out = append(out, map[string]any{
					"id": co.ID, "shortName": co.ShortName, "fullName": co.FullName, "idNumber": co.IDNumber,
					"category": co.Category, "start": unixAt(co.StartDate), "end": unixAt(co.EndDate),
					"progress": co.Progress, "completed": bool(co.Completed), "lastAccess": unixAt(co.LastAccess),
					"gradesShown": co.ShowGrades == nil || bool(*co.ShowGrades), "summary": text(co.Summary, 1000),
				})
			}
			return map[string]any{"courses": out, "count": len(out), "stored": false}, nil
		})
}

// moodle_course_contents

type contentsIn struct {
	CourseID    int64 `json:"courseId"`
	ModuleID    int64 `json:"moduleId,omitempty"`
	IncludeText *bool `json:"includeText,omitempty"`
}

func (k *kit) contentsTool() *Tool {
	return readTool(k, ToolCourseContents, "Course contents",
		"The sections and activities of a course: each activity's course module id (cmid), type, name, link, description as text, dates, completion state, restriction and files (name, size, type, link without token). With moduleId only that activity.",
		obj(map[string]any{
			"courseId":    courseIDProp,
			"moduleId":    intProp("course module id (cmid) of one activity", 1, 0),
			"includeText": boolProp("include section summaries and activity descriptions (default true)"),
		}, "courseId"),
		[]string{moodle.FnContents},
		func(c *call, in contentsIn) (any, error) {
			if in.CourseID < 1 || in.ModuleID < 0 {
				return nil, inputError("courseId must be a positive number")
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
			out := []map[string]any{}
			for _, s := range secs {
				mods := []map[string]any{}
				for _, m := range s.Modules {
					files := []map[string]any{}
					for _, f := range m.Contents {
						files = append(files, map[string]any{"name": f.FileName, "path": f.FilePath, "size": f.FileSize,
							"mime": f.MimeType, "type": f.Type, "url": moodle.RedactURL(f.FileURL), "modified": unixAt(f.TimeModified)})
					}
					dates := []map[string]any{}
					for _, d := range m.Dates {
						dates = append(dates, map[string]any{"label": d.Label, "at": unixAt(d.Timestamp)})
					}
					mod := map[string]any{"cmid": m.ID, "name": m.Name, "type": m.ModName, "instance": m.Instance,
						"url": moodle.RedactURL(m.URL), "open": m.Open(), "files": files, "dates": dates}
					if d := clip(m.Description); d != "" {
						mod["description"] = d
					}
					if m.AvailabilityInfo != "" {
						mod["restriction"] = text(m.AvailabilityInfo, 1000)
					}
					if cd := m.CompletionData; cd != nil {
						mod["completion"] = map[string]any{"state": cd.State, "completedAt": unixAt(cd.TimeCompleted),
							"manual": cd.IsAutomatic != nil && !bool(*cd.IsAutomatic)}
					}
					mods = append(mods, mod)
				}
				sec := map[string]any{"id": s.ID, "number": s.Section, "name": s.Name, "activities": mods}
				if t := clip(s.Summary); t != "" {
					sec["summary"] = t
				}
				if s.AvailabilityInfo != "" {
					sec["restriction"] = text(s.AvailabilityInfo, 1000)
				}
				out = append(out, sec)
			}
			v := map[string]any{"courseId": in.CourseID, "sections": out, "stored": false}
			if p := moodle.Problems(secs); p != nil {
				v["leftOut"] = p
			}
			if withText && budget <= 0 {
				v["textTruncated"] = true
			}
			return v, nil
		})
}

// moodle_assignments

type assignmentsIn struct {
	CourseID   int64 `json:"courseId,omitempty"`
	WithStatus *bool `json:"withStatus,omitempty"`
}

func (k *kit) assignmentsTool() *Tool {
	return readTool(k, ToolAssignments, "Assignments and my submission status",
		"The assignments of one course or of every course: id, cmid, course, name, open, due, cut-off and grading dates, maximum grade, the instructions as text and (withStatus, default true) the user's own submission status, grading status, grade and extension.",
		obj(map[string]any{"courseId": optionalCourseProp, "withStatus": boolProp("read the user's submission status of each assignment (default true, at most 60)")}),
		[]string{moodle.FnUsersCourses, moodle.FnAssignments, moodle.FnSubmissionStatus},
		func(c *call, in assignmentsIn) (any, error) {
			cs, err := c.courses(in.CourseID)
			if err != nil {
				return nil, err
			}
			if len(cs) == 0 {
				return map[string]any{"assignments": []any{}, "stored": false}, nil
			}
			res, err := c.one(moodle.AssignmentsReq(courseIDs(cs)))
			if err != nil {
				return nil, err
			}
			byCourse, err := moodle.AssignmentsByCourse(res)
			if err != nil {
				return nil, err
			}
			var list []moodle.Assignment
			for _, id := range courseIDs(cs) {
				if c.p.CourseAllowed(c.ctx, id) {
					list = append(list, byCourse[id]...)
				}
			}
			withStatus := (in.WithStatus == nil || *in.WithStatus) && c.ws.Has(moodle.FnSubmissionStatus)
			var reqs []moodle.Req
			if withStatus {
				for i, a := range list {
					if i >= maxStatusPerCall {
						break
					}
					reqs = append(reqs, moodle.SubmissionStatusReq(a.ID))
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			budget := textBudget
			out := []map[string]any{}
			for i, a := range list {
				intro := text(a.Intro, min(2000, max(budget, 0)))
				budget -= len([]rune(intro))
				item := map[string]any{"id": a.ID, "cmid": a.CMID, "courseId": a.Course, "name": a.Name,
					"opens": unixAt(a.AllowFrom), "due": unixAt(a.DueDate), "cutoff": unixAt(a.CutoffDate),
					"gradingDue": unixAt(a.GradingDueDate), "maxGrade": a.Grade, "intro": intro,
					"handInStep": bool(a.SubmissionDrafts)}
				if i < len(answers) {
					var st moodle.SubmissionStatus
					if err := moodle.Decode(answers[i], &st); err != nil {
						item["status"] = map[string]any{"error": PublicError(err)}
					} else {
						item["status"] = statusOf(&st)
					}
				}
				out = append(out, item)
			}
			v := map[string]any{"assignments": out, "count": len(out), "stored": false}
			if withStatus && len(list) > maxStatusPerCall {
				v["statusTruncated"] = true
			}
			return v, nil
		})
}

func statusOf(st *moodle.SubmissionStatus) map[string]any {
	out := map[string]any{"submission": "none"}
	if sub := st.Own(); sub != nil {
		out["submission"] = sub.Status
		out["modified"] = unixAt(sub.TimeModified)
	}
	if la := st.LastAttempt; la != nil {
		out["grading"] = la.GradingStatus
		out["locked"] = bool(la.Locked)
		if la.ExtensionDueDate != nil {
			out["extension"] = unixAt(*la.ExtensionDueDate)
		}
	}
	if fb := st.Feedback; fb != nil {
		out["grade"] = moodle.HTMLText(fb.GradeForDisplay)
		out["gradedAt"] = unixAt(fb.GradedDate)
	}
	return out
}

// moodle_grade_items

type gradeItemsIn struct {
	CourseID int64 `json:"courseId"`
}

func (k *kit) gradeItemsTool() *Tool {
	return readTool(k, ToolGradeItems, "My grade items",
		"The user's own grade items of a course: item, type, module, grade, range, percentage, letter, weight, feedback, graded date, and the course's average, the user's rank and the number of users where the course shows them.",
		obj(map[string]any{"courseId": courseIDProp}, "courseId"),
		[]string{moodle.FnGradeItems},
		func(c *call, in gradeItemsIn) (any, error) {
			if err := c.allowed(in.CourseID); err != nil {
				return nil, err
			}
			res, err := c.one(moodle.GradeItemsReq(in.CourseID, c.ws.Info.UserID))
			if err != nil {
				return nil, err
			}
			items, err := moodle.GradeItems(res)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, g := range items {
				if g.GradeIsHidden {
					continue
				}
				item := map[string]any{"id": g.ID, "name": g.ItemName, "type": g.ItemType, "module": g.ItemModule,
					"cmid": g.CMID, "grade": g.GradeFormatted, "raw": g.GradeRaw, "min": g.GradeMin, "max": g.GradeMax,
					"range": g.RangeFormatted, "percentage": g.Percentage, "letter": g.Letter, "weight": g.WeightRaw,
					"average": g.Average, "rank": g.Rank, "users": g.NumUsers, "feedback": text(g.Feedback, 2000)}
				if g.GradeDateGraded != nil {
					item["gradedAt"] = unixAt(*g.GradeDateGraded)
				}
				out = append(out, item)
			}
			return map[string]any{"courseId": in.CourseID, "items": out, "stored": false}, nil
		})
}

// moodle_course_grades

func (k *kit) courseGradesTool() *Tool {
	return readTool(k, ToolCourseGrades, "Course grades overview",
		"The user's final grade per course (the overview report) with the rank where shown.",
		obj(map[string]any{}), []string{moodle.FnCourseGrades},
		func(c *call, _ struct{}) (any, error) {
			res, err := c.one(moodle.CourseGradesReq(c.ws.Info.UserID))
			if err != nil {
				return nil, err
			}
			gs, err := moodle.CourseGrades(res)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, g := range gs {
				if !c.p.CourseAllowed(c.ctx, g.CourseID) {
					continue
				}
				out = append(out, map[string]any{"courseId": g.CourseID, "grade": string(g.Grade), "raw": string(g.RawGrade), "rank": g.Rank})
			}
			return map[string]any{"grades": out, "stored": false}, nil
		})
}

// moodle_calendar_events

type calendarIn struct {
	CourseID   int64 `json:"courseId,omitempty"`
	PastDays   int   `json:"pastDays,omitempty"`
	FutureDays int   `json:"futureDays,omitempty"`
}

func (k *kit) calendarTool() *Tool {
	return readTool(k, ToolCalendar, "Calendar events",
		"Course, group and activity events (lectures, exams, deadlines) of one course or every course in a window around today: name, type, module, start, duration, location, description as text. Never the user's private events.",
		obj(map[string]any{
			"courseId":   optionalCourseProp,
			"pastDays":   intProp("days back from today (default 0)", 0, maxWindowDays),
			"futureDays": intProp("days ahead (default 60)", 0, maxWindowDays),
		}),
		[]string{moodle.FnUsersCourses, moodle.FnCalendarEvents},
		func(c *call, in calendarIn) (any, error) {
			if in.PastDays < 0 || in.FutureDays < 0 || in.PastDays > maxWindowDays || in.FutureDays > maxWindowDays {
				return nil, inputError("pastDays and futureDays must be between 0 and 400")
			}
			future := in.FutureDays
			if future == 0 {
				future = defaultFutureDays
			}
			cs, err := c.courses(in.CourseID)
			if err != nil {
				return nil, err
			}
			now := k.now()
			from, to := now.AddDate(0, 0, -in.PastDays), now.AddDate(0, 0, future)
			out := []map[string]any{}
			v := map[string]any{"from": from.UTC(), "to": to.UTC(), "events": out, "stored": false}
			if len(cs) == 0 {
				return v, nil
			}
			res, err := c.one(moodle.CalendarEventsReq(courseIDs(cs), from, to))
			if err != nil {
				return nil, err
			}
			evs, err := moodle.CalendarEvents(res)
			if err != nil {
				return nil, err
			}
			slices.SortStableFunc(evs, func(a, b moodle.CalendarEvent) int { return int(a.TimeStart - b.TimeStart) })
			for _, e := range evs {
				if e.CourseID > 0 && !c.p.CourseAllowed(c.ctx, e.CourseID) || e.EventType == "user" || e.EventType == "site" {
					continue
				}
				if len(out) >= maxEventsPerCall {
					v["truncated"] = true
					break
				}
				out = append(out, map[string]any{"id": e.ID, "name": e.Name, "type": e.EventType, "courseId": e.CourseID,
					"module": e.ModuleName, "instance": e.Instance, "start": unixAt(e.TimeStart), "durationSeconds": e.TimeDuration,
					"location": e.Location, "description": text(e.Description, 2000)})
			}
			v["events"] = out
			return v, nil
		})
}

// moodle_upcoming_deadlines

type upcomingIn struct {
	Days  int `json:"days,omitempty"`
	Limit int `json:"limit,omitempty"`
}

func (k *kit) upcomingTool() *Tool {
	return readTool(k, ToolUpcoming, "Upcoming deadlines",
		"The user's action events from today on (what to hand in or attempt, Moodle's timeline): name, course, module, time, overdue, the action and its link.",
		obj(map[string]any{
			"days":  intProp("days ahead (default 30)", 1, maxWindowDays),
			"limit": intProp("most events (default 50)", 1, 50),
		}),
		[]string{moodle.FnActionEvents},
		func(c *call, in upcomingIn) (any, error) {
			days, limit := in.Days, in.Limit
			if days <= 0 {
				days = 30
			}
			if limit <= 0 {
				limit = 50
			}
			days, limit = min(days, maxWindowDays), min(limit, 50)
			now := k.now()
			res, err := c.one(moodle.ActionEventsReq(now.AddDate(0, 0, -1), now.AddDate(0, 0, days), limit))
			if err != nil {
				return nil, err
			}
			evs, err := moodle.ActionEvents(res)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, e := range evs {
				var courseID int64
				course := ""
				if e.Course != nil {
					courseID, course = e.Course.ID, e.Course.FullName
				}
				if courseID > 0 && !c.p.CourseAllowed(c.ctx, courseID) {
					continue
				}
				item := map[string]any{"id": e.ID, "name": e.Name, "courseId": courseID, "course": course,
					"module": e.ModuleName, "instance": e.Instance, "type": e.EventType, "at": unixAt(e.TimeStart),
					"overdue": bool(e.Overdue), "url": moodle.RedactURL(e.URL), "location": e.Location}
				if a := e.Action; a != nil {
					item["action"] = map[string]any{"name": a.Name, "url": moodle.RedactURL(a.URL), "actionable": bool(a.Actionable)}
				}
				out = append(out, item)
			}
			return map[string]any{"days": days, "events": out, "stored": false}, nil
		})
}

// moodle_quizzes

type courseOptIn struct {
	CourseID int64 `json:"courseId,omitempty"`
}

func (k *kit) quizzesTool() *Tool {
	return readTool(k, ToolQuizzes, "Quizzes and my best grades",
		"The quizzes of one course or every course: id, cmid, name, open and close times, time limit, attempts allowed, maximum grade and the user's best grade.",
		obj(map[string]any{"courseId": optionalCourseProp}),
		[]string{moodle.FnUsersCourses, moodle.FnQuizzes, moodle.FnQuizBestGrade},
		func(c *call, in courseOptIn) (any, error) {
			acts, err := c.byCourses(moodle.FnQuizzes, in.CourseID)
			if err != nil {
				return nil, err
			}
			var reqs []moodle.Req
			if c.ws.Has(moodle.FnQuizBestGrade) {
				for i, q := range acts {
					if i >= maxStatusPerCall {
						break
					}
					reqs = append(reqs, moodle.QuizBestGradeReq(q.ID))
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for i, q := range acts {
				item := map[string]any{"id": q.ID, "cmid": q.CourseModule, "courseId": q.Course, "name": q.Name,
					"opens": unixAt(q.TimeOpen), "closes": unixAt(q.TimeClose), "timeLimitSeconds": q.TimeLimit,
					"attemptsAllowed": q.Attempts, "maxGrade": q.Grade, "intro": text(q.Intro, 1000)}
				if i < len(answers) {
					best, err := moodle.QuizBestGrade(answers[i])
					if err == nil {
						item["bestGrade"] = best
					}
				}
				out = append(out, item)
			}
			return map[string]any{"quizzes": out, "stored": false}, nil
		})
}

// byCourses reads one *_by_courses function for a course or every course,
// keeping only allowed courses.
func (c *call) byCourses(function string, courseID int64) ([]moodle.Activity, error) {
	cs, err := c.courses(courseID)
	if err != nil {
		return nil, err
	}
	if len(cs) == 0 {
		return nil, nil
	}
	res, err := c.one(moodle.ByCoursesReq(function, courseIDs(cs)))
	if err != nil {
		return nil, err
	}
	acts, err := moodle.Activities(res)
	if err != nil {
		return nil, err
	}
	out := acts[:0]
	for _, a := range acts {
		if c.p.CourseAllowed(c.ctx, a.Course) {
			out = append(out, a)
		}
	}
	return out, nil
}

// moodle_course_resources

type resourcesIn struct {
	CourseID int64    `json:"courseId,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
}

var resourceKinds = map[string]string{"page": moodle.FnPages, "resource": moodle.FnResources, "url": moodle.FnURLs, "folder": moodle.FnFolders}

func (k *kit) resourcesTool() *Tool {
	return readTool(k, ToolResources, "Pages, files and links",
		"The page, file (resource), link (url) and folder activities of one course or every course: name, cmid, description, a page's content as text, a link's target, last change.",
		obj(map[string]any{
			"courseId": optionalCourseProp,
			"kinds": map[string]any{"type": "array", "description": "which kinds (default all)", "uniqueItems": true,
				"items": map[string]any{"type": "string", "enum": []string{"page", "resource", "url", "folder"}}},
		}),
		[]string{moodle.FnUsersCourses, moodle.FnPages, moodle.FnResources, moodle.FnURLs, moodle.FnFolders},
		func(c *call, in resourcesIn) (any, error) {
			kinds := in.Kinds
			if len(kinds) == 0 {
				kinds = []string{"page", "resource", "url", "folder"}
			}
			cs, err := c.courses(in.CourseID)
			if err != nil {
				return nil, err
			}
			var reqs []moodle.Req
			var names []string
			for _, kind := range kinds {
				fn, ok := resourceKinds[kind]
				if !ok {
					return nil, inputError("kinds: page, resource, url or folder")
				}
				if len(cs) > 0 && c.ws.Has(fn) {
					reqs = append(reqs, moodle.ByCoursesReq(fn, courseIDs(cs)))
					names = append(names, kind)
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			v := map[string]any{"stored": false}
			budget := textBudget
			for i, kind := range names {
				acts, err := moodle.Activities(answers[i])
				if err != nil {
					v[kind+"Error"] = PublicError(err)
					continue
				}
				list := []map[string]any{}
				for _, a := range acts {
					if !c.p.CourseAllowed(c.ctx, a.Course) {
						continue
					}
					item := map[string]any{"id": a.ID, "cmid": a.CourseModule, "courseId": a.Course, "name": a.Name,
						"intro": text(a.Intro, 1000), "modified": unixAt(a.TimeModified)}
					if kind == "page" && budget > 0 {
						t := text(a.Content, min(maxTextPerItem, budget))
						budget -= len([]rune(t))
						item["content"] = t
					}
					if kind == "url" {
						item["target"] = moodle.RedactURL(a.ExternalURL)
					}
					list = append(list, item)
				}
				v[kind+"s"] = list
			}
			return v, nil
		})
}

// moodle_my_groups

func (k *kit) groupsTool() *Tool {
	return readTool(k, ToolGroups, "My groups",
		"The user's own groups (tutorial groups) in one course or every course: name and description. Never other people's groups or members.",
		obj(map[string]any{"courseId": optionalCourseProp}),
		[]string{moodle.FnUsersCourses, moodle.FnUserGroups},
		func(c *call, in courseOptIn) (any, error) {
			cs, err := c.courses(in.CourseID)
			if err != nil {
				return nil, err
			}
			if err := c.ws.Need(moodle.FnUserGroups); err != nil {
				return nil, err
			}
			cs = cs[:min(len(cs), maxCourseFanout)]
			reqs := make([]moodle.Req, 0, len(cs))
			for _, co := range cs {
				reqs = append(reqs, moodle.UserGroupsReq(co.ID, c.ws.Info.UserID))
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for i, co := range cs {
				gs, err := moodle.UserGroups(answers[i])
				if err != nil {
					out = append(out, map[string]any{"courseId": co.ID, "error": PublicError(err)})
					continue
				}
				for _, g := range gs {
					out = append(out, map[string]any{"courseId": co.ID, "id": g.ID, "name": g.Name, "description": text(g.Description, 2000)})
				}
			}
			return map[string]any{"groups": out, "stored": false}, nil
		})
}

// moodle_recordings

func (k *kit) recordingsTool() *Tool {
	return readTool(k, ToolRecordings, "Lecture recordings",
		"The BigBlueButton rooms of one course or every course and their recordings: name, date and playback link.",
		obj(map[string]any{"courseId": optionalCourseProp}),
		[]string{moodle.FnUsersCourses, moodle.FnBBB, moodle.FnBBBRecordings},
		func(c *call, in courseOptIn) (any, error) {
			rooms, err := c.byCourses(moodle.FnBBB, in.CourseID)
			if err != nil {
				return nil, err
			}
			var reqs []moodle.Req
			if c.ws.Has(moodle.FnBBBRecordings) {
				for i, r := range rooms {
					if i >= maxRecordingsPerRun {
						break
					}
					reqs = append(reqs, moodle.RecordingsReq(r.ID))
				}
			}
			answers, err := c.run(reqs)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for i, r := range rooms {
				room := map[string]any{"id": r.ID, "cmid": r.CourseModule, "courseId": r.Course, "name": r.Name,
					"opens": unixAt(r.OpeningTime), "closes": unixAt(r.ClosingTime)}
				if i < len(answers) {
					recs, err := moodle.Recordings(answers[i])
					if err != nil {
						room["error"] = PublicError(err)
					}
					list := []map[string]any{}
					for _, rec := range recs {
						list = append(list, map[string]any{"name": rec.Name, "at": unixAt(rec.At), "playback": moodle.RedactURL(rec.Playback)})
					}
					room["recordings"] = list
				}
				out = append(out, room)
			}
			return map[string]any{"rooms": out, "stored": false}, nil
		})
}

// trimSubject cuts a subject to Moodle's 255 characters.
func trimSubject(s string) string { return moodle.Clip(strings.TrimSpace(s), 255) }
