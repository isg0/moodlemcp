// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import "strconv"

// Seeded times (Unix seconds): the tests pin their clock to Now.
const (
	Now       = 1797000000 // 2026-12-12
	day       = 86400
	DueSoon   = Now + 3*day
	DueLater  = Now + 20*day
	LastWeek  = Now - 7*day
	NextMonth = Now + 30*day
)

// seed fills the fake with a small synthetic term: two courses, an
// assignment with a draft, grades, events, forums, quizzes and more.
func (f *Fake) seed() {
	f.Courses = []map[string]any{
		{"id": CourseAlgo, "shortname": "ALGO", "fullname": "Algorithms and Data Structures", "idnumber": "ALGO-W26",
			"summary": "<p>Lecture <b>Monday</b> 10:00</p>", "startdate": Now - 60*day, "enddate": Now + 60*day, "category": 5,
			"progress": 40.5, "completed": false, "lastaccess": Now - day, "hidden": false, "showgrades": 1},
		{"id": CourseDB, "shortname": "DB", "fullname": "Databases", "idnumber": "DB-W26", "summary": "",
			"startdate": Now - 60*day, "enddate": Now + 60*day, "category": 5, "progress": nil, "completed": "0",
			"lastaccess": Now - 2*day, "hidden": false, "showgrades": true},
		{"id": 99, "shortname": "OLD", "fullname": "Hidden old course", "category": 1, "hidden": true, "visible": 0},
	}
	f.Contents = map[int64][]map[string]any{
		CourseAlgo: {
			{"id": 1, "name": "General", "section": 0, "summary": "<p>Welcome</p>", "visible": 1, "modules": []map[string]any{
				{"id": 501, "name": "Announcements", "instance": 31, "modname": "forum", "url": "/mod/forum/view.php?id=501"},
				{"id": 502, "name": "Slides week 1", "instance": 41, "modname": "resource", "description": "<p>Read before class</p>",
					"contents": []map[string]any{{"type": "file", "filename": "week1.pdf", "filepath": "/", "filesize": 1234,
						"fileurl":  "https://moodle.invalid/webservice/pluginfile.php/9/mod_resource/content/1/week1.pdf?forcedownload=1&token=" + Token,
						"mimetype": "application/pdf", "timemodified": LastWeek}},
					"completiondata": map[string]any{"state": 0, "timecompleted": 0, "isautomatic": false, "hascompletion": true}},
				// A field that does not fit (completiondata as a PHP empty array) must cost only that field.
				{"id": 503, "name": "Reading list", "instance": 42, "modname": "page", "completiondata": []any{},
					"dates": []map[string]any{{"label": "Opened:", "timestamp": LastWeek}}},
			}},
			{"id": 2, "name": "Week 2", "section": 1, "summary": "", "availabilityinfo": "Available from 1 January", "modules": []map[string]any{
				{"id": 504, "name": "Sheet 1", "instance": 61, "modname": "assign", "url": "/mod/assign/view.php?id=504",
					"contents": []map[string]any{{"type": "file", "filename": "sheet1.pdf", "filesize": 99,
						"fileurl": "https://moodle.invalid/tokenpluginfile.php/" + Token + "/9/mod_assign/intro/sheet1.pdf", "mimetype": "application/pdf"}}},
				{"id": 505, "name": "Quiz 1", "instance": 71, "modname": "quiz", "uservisible": false, "availabilityinfo": "<b>Not available</b> until 5 January"},
			}},
		},
		CourseDB: {{"id": 3, "name": "General", "section": 0, "modules": []map[string]any{}}},
	}
	f.Modules = map[int64]map[string]any{
		502: {"id": 502, "course": CourseAlgo, "module": 17, "name": "Slides week 1", "modname": "resource", "instance": 41, "completion": 1},
		503: {"id": 503, "course": CourseAlgo, "module": 18, "name": "Reading list", "modname": "page", "instance": 42, "completion": 2},
		504: {"id": 504, "course": CourseAlgo, "module": 1, "name": "Sheet 1", "modname": "assign", "instance": 61, "completion": 0},
		505: {"id": 505, "course": CourseAlgo, "module": 16, "name": "Quiz 1", "modname": "quiz", "instance": 71, "completion": 0},
		506: {"id": 506, "course": CourseAlgo, "module": 1, "name": "Sheet 2", "modname": "assign", "instance": 62, "completion": 0},
		601: {"id": 601, "course": CourseDB, "module": 1, "name": "DB sheet", "modname": "assign", "instance": 63, "completion": 1},
	}
	f.Assignments = map[int64][]map[string]any{
		CourseAlgo: {
			{"id": 61, "cmid": 504, "course": CourseAlgo, "name": "Sheet 1", "duedate": DueSoon, "allowsubmissionsfromdate": LastWeek,
				"cutoffdate": DueSoon + day, "gradingduedate": DueLater, "grade": 10, "intro": "<p>Solve <i>all</i> tasks.</p>",
				"submissiondrafts": 1, "requiresubmissionstatement": 1, "introattachments": []any{},
				"submissionstatement": "<p>This submission is my own work.</p>", "submissionstatementformat": 1},
			{"id": 62, "cmid": 506, "course": CourseAlgo, "name": "Sheet 2", "duedate": DueLater, "grade": 10, "intro": "", "submissiondrafts": 1},
		},
		CourseDB: {{"id": 63, "cmid": 601, "course": CourseDB, "name": "DB sheet", "duedate": DueLater, "grade": 20, "intro": ""}},
	}
	f.Status = map[int64]map[string]any{
		61: {"lastattempt": map[string]any{"submission": map[string]any{"status": "draft", "timemodified": LastWeek},
			"gradingstatus": "notgraded", "locked": false, "canedit": true, "cansubmit": true, "extensionduedate": nil}, "warnings": []any{}},
		62: {"lastattempt": map[string]any{"submission": map[string]any{"status": "submitted", "timemodified": LastWeek},
			"gradingstatus": "graded", "locked": false, "canedit": false},
			"feedback": map[string]any{"gradefordisplay": "8,00&nbsp;/&nbsp;10,00", "gradeddate": Now - day}, "warnings": []any{}},
	}
	rank, users := 3, 120
	f.GradeItems = map[int64][]map[string]any{
		CourseAlgo: {
			{"id": 1, "itemname": "Sheet 2", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 62, "cmid": 506,
				"graderaw": 8.0, "gradeformatted": "8,00", "grademin": 0, "grademax": 10, "rangeformatted": "0–10",
				"percentageformatted": "80,00 %", "lettergradeformatted": "B", "rank": rank, "numusers": users,
				"averageformatted": "6,50", "feedback": "<p>Good work</p>", "gradedategraded": Now - day, "weightraw": 0.5},
			{"id": 2, "itemname": "Secret", "itemtype": "manual", "gradeishidden": 1},
			{"id": 3, "itemname": "", "itemtype": "course", "gradeformatted": "8,00", "rank": rank, "numusers": users},
		},
	}
	f.NoGrades = map[int64]bool{CourseDB: true}
	f.CourseGrades = []map[string]any{
		{"courseid": CourseAlgo, "grade": "8,00", "rawgrade": "8.00000", "rank": rank},
		{"courseid": 99, "grade": "1,0", "rawgrade": 1},
	}
	f.Events = []map[string]any{
		{"id": 801, "name": "Exam Algorithms", "description": "<p>Room 1.101</p>", "courseid": CourseAlgo, "eventtype": "course",
			"timestart": NextMonth, "timeduration": 7200, "userid": 7},
		{"id": 802, "name": "Sheet 1 is due", "courseid": CourseAlgo, "modulename": "assign", "instance": 61, "eventtype": "due", "timestart": DueSoon},
		{"id": 803, "name": "DB lab", "courseid": CourseDB, "eventtype": "group", "timestart": Now + day},
	}
	f.ActionEvents = []map[string]any{
		{"id": 802, "name": "Sheet 1 is due", "modulename": "assign", "instance": 61, "eventtype": "due", "timestart": DueSoon,
			"overdue": false, "url": "https://moodle.invalid/mod/assign/view.php?id=504",
			"course": map[string]any{"id": CourseAlgo, "fullname": "Algorithms and Data Structures"},
			"action": map[string]any{"name": "Add submission", "url": "https://moodle.invalid/mod/assign/view.php?id=504&action=editsubmission&sesskey=abc123secret", "actionable": true}},
		{"id": 804, "name": "Old course thing", "timestart": DueLater, "course": map[string]any{"id": 99}},
	}
	f.ByCourses = map[string][]map[string]any{
		"mod_quiz_get_quizzes_by_courses": {
			{"id": 71, "coursemodule": 505, "course": CourseAlgo, "name": "Quiz 1", "timeopen": Now + 5*day, "timeclose": Now + 12*day,
				"timelimit": 1800, "attempts": 2, "grade": 10, "intro": ""},
			{"id": 72, "coursemodule": 507, "course": CourseAlgo, "name": "Practice quiz", "grade": 5},
		},
		"mod_page_get_pages_by_courses": {
			{"id": 42, "coursemodule": 503, "course": CourseAlgo, "name": "Reading list", "intro": "", "content": "<h2>Books</h2><p>Cormen et al.</p>",
				"revision": 3, "timemodified": LastWeek},
		},
		"mod_resource_get_resources_by_courses": {
			{"id": 41, "coursemodule": 502, "course": CourseAlgo, "name": "Slides week 1", "intro": "<p>Read before class</p>", "revision": 1},
		},
		"mod_url_get_urls_by_courses": {
			{"id": 51, "coursemodule": 508, "course": CourseDB, "name": "SQL tutorial", "externalurl": "https://example.org/sql?key=leaky&lang=en"},
		},
		"mod_folder_get_folders_by_courses": {},
		"mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses": {
			{"id": 91, "coursemodule": 509, "course": CourseAlgo, "name": "Lecture room"},
		},
	}
	f.BestGrades = map[int64]float64{71: 7.5}
	f.Groups = map[int64][]map[string]any{
		CourseAlgo: {{"id": 3, "name": "Tutorial B", "description": "<p>Tutor: Alex Example, Tue 14:00</p>", "idnumber": ""}},
	}
	f.Recordings = map[int64][]map[string]any{
		91: {{"playback": `<a href="https://bbb.example.org/playback/presentation/2.3/abc?meetingId=1&amp;x=2">Play</a>`,
			"recording": "Lecture 1", "date": float64(LastWeek) * 1000}},
	}
	f.Forums = []map[string]any{
		{"id": 31, "course": CourseAlgo, "type": "news", "name": "Announcements", "intro": "<p>News</p>", "cmid": 501, "numdiscussions": 2},
		{"id": 32, "course": CourseAlgo, "type": "general", "name": "Questions", "intro": "", "cmid": 510, "numdiscussions": 1},
		{"id": 33, "course": CourseDB, "type": "general", "name": "DB forum", "intro": "", "cmid": 602, "numdiscussions": 0},
	}
	f.Discussions = map[int64][]map[string]any{
		32: {{"id": 1001, "discussion": 101, "name": "Exam dates", "subject": "Exam dates", "message": "<p>When is the exam?</p>",
			"userfullname": "Pat Peer", "created": LastWeek, "timemodified": LastWeek, "numreplies": 1, "pinned": false}},
	}
	f.Posts = map[int64]map[string]any{
		101: {"forumid": 32, "courseid": CourseAlgo, "posts": []map[string]any{
			{"id": 1001, "subject": "Exam dates", "message": "<p>When is the exam?</p>", "parentid": nil, "hasparent": false,
				"timecreated": LastWeek, "author": map[string]any{"fullname": "Pat Peer", "id": 77},
				"attachments": []map[string]any{{"filename": "notes.txt", "filesize": 10,
					"url": "https://moodle.invalid/webservice/pluginfile.php/1/mod_forum/attachment/1001/notes.txt?token=" + Token}}},
			{"id": 1002, "subject": "Re: Exam dates", "message": "<p>On the " + strconv.Itoa(15) + "th.</p>", "parentid": 1001, "hasparent": true,
				"timecreated": LastWeek + day, "author": map[string]any{"fullname": "Dr. Tutor"}, "attachments": []any{}},
		}},
		202: {"forumid": 33, "courseid": CourseDB, "posts": []map[string]any{{"id": 2001, "subject": "DB", "message": "x"}}},
	}
	f.Participants = map[int64][]map[string]any{
		CourseAlgo: {
			{"id": 7, "fullname": "Dr. Tutor", "email": "tutor@example.org", "roles": []map[string]any{{"roleid": 3, "name": "Teacher", "shortname": "editingteacher"}}},
			{"id": UserID, "fullname": "Sam Student", "roles": []map[string]any{{"roleid": 5, "name": "Student", "shortname": "student"}}},
		},
	}
	f.Updates = map[int64][]map[string]any{
		CourseAlgo: {
			{"contextlevel": "module", "id": 502, "updates": []map[string]any{{"name": "contentfiles", "timeupdated": Now - 3600, "itemids": []int64{1}}}},
			{"contextlevel": "module", "id": 501, "updates": []map[string]any{{"name": "discussions", "timeupdated": Now - 7200, "itemids": []int64{111, 112}}}},
			{"contextlevel": "module", "id": 504, "updates": []map[string]any{{"name": "configuration", "timeupdated": Now - 600},
				{"name": "gradeitems", "timeupdated": Now - 600, "itemids": []int64{1}}}},
			{"contextlevel": "module", "id": 999, "updates": []map[string]any{{"name": "configuration", "timeupdated": Now - 60}}},
		},
	}
	f.Discussions[31] = []map[string]any{
		{"id": 1111, "discussion": 111, "name": "Room change", "subject": "Room change", "message": "<p>We move.</p>",
			"userfullname": "Dr. Tutor", "created": Now - 7200, "timemodified": Now - 7200, "numreplies": 0},
		{"id": 1112, "discussion": 112, "name": "Old news", "subject": "Old news", "userfullname": "Dr. Tutor",
			"created": LastWeek, "timemodified": LastWeek, "numreplies": 3},
	}
	f.QuizAttempts = map[int64][]map[string]any{71: {{"id": 5001, "attempt": 1, "state": "finished", "timestart": LastWeek, "timefinish": LastWeek + 600, "sumgrades": 7.5}}}
	f.Gradable = map[int64]bool{}
	f.AssignParticipants = map[int64][]map[string]any{}
	f.ActivityGroups = map[int64][]map[string]any{}
	// The user studies in every seeded course; SeedTeacher adds a course
	// the user tutors.
	// A user who keeps the default zone on a site set to UTC (Moodle
	// installs with the server's zone; forcetimezone 99 forces none).
	f.Zone = Zone{User: "99", Site: "UTC", Force: "99"}
	f.Roles = map[int64][]string{CourseAlgo: {"student"}, CourseDB: {"student"}, 99: {"student"}}
}

// CourseTeach is the course SeedTeacher adds, which the user teaches.
const CourseTeach = 14

// SeedTeacher adds a course the user teaches as a tutor (Moodle's
// non-editing teacher), so the user studies in ALGO and DB and tutors in
// PROG: three assignments with grading summaries, a gradable course for
// the capability filter and synthetic participants of the first
// assignment.
func (f *Fake) SeedTeacher() {
	f.Lock(func() {
		f.Courses = append(f.Courses, map[string]any{"id": CourseTeach, "shortname": "PROG", "fullname": "Programming 1 (tutorial)",
			"startdate": Now - 30*day, "enddate": Now + 90*day, "category": 5, "hidden": false})
		f.Gradable[CourseTeach] = true
		f.Roles[CourseTeach] = []string{"teacher"}
		f.Assignments[CourseTeach] = []map[string]any{
			{"id": 81, "cmid": 801, "course": CourseTeach, "name": "Exercise 5", "duedate": Now - 2*day, "gradingduedate": Now + 5*day, "grade": 20,
				"teamsubmission": 1},
			{"id": 82, "cmid": 802, "course": CourseTeach, "name": "Exercise 6", "duedate": Now + 4*day, "grade": 20},
			{"id": 83, "cmid": 803, "course": CourseTeach, "name": "Exercise 15", "duedate": Now + 40*day, "grade": 20},
		}
		summary := func(participants, drafts, submitted, need int) map[string]any {
			return map[string]any{"lastattempt": map[string]any{"gradingstatus": "notgraded"}, "warnings": []any{},
				"gradingsummary": map[string]any{"participantcount": participants, "submissiondraftscount": drafts,
					"submissionssubmittedcount": submitted, "submissionsneedgradingcount": need, "submissionsenabled": true,
					"warnofungroupedusers": false}}
		}
		f.Status[81] = summary(4, 1, 2, 1)
		f.Status[82] = summary(4, 0, 0, 0)
		f.Status[83] = summary(4, 0, 0, 0)
		f.ActivityGroups[801] = []map[string]any{{"id": 1, "name": "Tutorial A"}, {"id": 2, "name": "Tutorial B"}}
		f.AssignParticipants[81] = []map[string]any{
			{"id": 201, "fullname": "Alex Able", "email": "alex@example.org", "submitted": true, "requiregrading": true,
				"grantedextension": false, "submissionstatus": "submitted", "groupid": 1, "groupname": "Tutorial A"},
			{"id": 202, "fullname": "Bo Baker", "email": "bo@example.org", "submitted": true, "requiregrading": false,
				"grantedextension": false, "submissionstatus": "submitted", "groupid": 1, "groupname": "Tutorial A"},
			{"id": 203, "fullname": "Cy Carter", "submitted": false, "requiregrading": false, "grantedextension": true,
				"submissionstatus": "draft", "groupid": 2, "groupname": "Tutorial B"},
			{"id": 204, "fullname": "Di Dunn", "submitted": false, "requiregrading": false, "grantedextension": false,
				"submissionstatus": "new", "groupid": 2, "groupname": "Tutorial B"},
		}
	})
}
