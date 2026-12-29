// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// declared are the answer fields of each function that Moodle declares
// in its *_returns() (or the exporter the function uses), as read in
// Moodle's source at the tags of docs/moodle-versions.md: 4.5 (v4.5.17)
// and 5.3 (v5.3.2), the same in both lines (declared53: only in 5.x). Moodle's
// clean_returnvalue sends only declared fields, so a field the code
// decodes must be one of these. Only the fields the code reads are
// listed: before decoding a new one, read it in the source of both
// lines and add it here.
var declared = map[string][]string{
	SiteInfoFunction: {"sitename", "siteurl", "username", "fullname", "lang", "userid", "release", "version",
		"functions", "functions.name", "functions.version"},
	FnUsersCourses: {"id", "shortname", "fullname", "idnumber", "summary", "startdate", "enddate", "category", "progress",
		"completed", "lastaccess", "hidden", "visible", "showgrades"},
	FnContents: {"id", "name", "section", "summary", "visible", "uservisible", "availabilityinfo", "component", "modules", "modules.id",
		"modules.name", "modules.instance", "modules.modname", "modules.url", "modules.description", "modules.visible",
		"modules.uservisible", "modules.availabilityinfo", "modules.dates", "modules.dates.label", "modules.dates.timestamp",
		"modules.completiondata", "modules.completiondata.state", "modules.completiondata.timecompleted",
		"modules.completiondata.isautomatic", "modules.contents", "modules.contents.type", "modules.contents.filename",
		"modules.contents.filepath", "modules.contents.filesize", "modules.contents.fileurl", "modules.contents.mimetype",
		"modules.contents.timemodified"},
	FnCourseModule: {"cm", "cm.id", "cm.course", "cm.module", "cm.name", "cm.modname", "cm.instance", "cm.completion"},
	FnAssignments: {"courses", "courses.id", "courses.assignments", "courses.assignments.id", "courses.assignments.cmid",
		"courses.assignments.course", "courses.assignments.name", "courses.assignments.duedate", "courses.assignments.grade",
		"courses.assignments.allowsubmissionsfromdate", "courses.assignments.cutoffdate", "courses.assignments.gradingduedate",
		"courses.assignments.intro", "courses.assignments.submissiondrafts", "courses.assignments.requiresubmissionstatement",
		"courses.assignments.submissionstatement", "courses.assignments.timemodified",
		// get_assignments_config_structure
		"courses.assignments.configs", "courses.assignments.configs.plugin", "courses.assignments.configs.subtype",
		"courses.assignments.configs.name", "courses.assignments.configs.value"},
	FnSubmissionStatus: {"lastattempt", "lastattempt.submission", "lastattempt.submission.status",
		// get_plugin_structure (files: external_files)
		"lastattempt.submission.plugins", "lastattempt.submission.plugins.type", "lastattempt.submission.plugins.fileareas",
		"lastattempt.submission.plugins.fileareas.files", "lastattempt.submission.plugins.fileareas.files.filename", "lastattempt.submission.plugins.fileareas.files.filepath",
		"lastattempt.submission.plugins.fileareas.files.filesize", "lastattempt.submission.plugins.fileareas.files.fileurl", "lastattempt.submission.plugins.editorfields",
		"lastattempt.submission.plugins.editorfields.name", "lastattempt.submission.plugins.editorfields.text", "lastattempt.submission.plugins.editorfields.format",
		"lastattempt.teamsubmission.plugins", "lastattempt.teamsubmission.plugins.type", "lastattempt.teamsubmission.plugins.fileareas",
		"lastattempt.teamsubmission.plugins.fileareas.files", "lastattempt.teamsubmission.plugins.fileareas.files.filename", "lastattempt.teamsubmission.plugins.fileareas.files.filepath",
		"lastattempt.teamsubmission.plugins.fileareas.files.filesize", "lastattempt.teamsubmission.plugins.fileareas.files.fileurl", "lastattempt.teamsubmission.plugins.editorfields",
		"lastattempt.teamsubmission.plugins.editorfields.name", "lastattempt.teamsubmission.plugins.editorfields.text", "lastattempt.teamsubmission.plugins.editorfields.format",
		"lastattempt.submission.timemodified", "lastattempt.submission.assignment", "lastattempt.submission.userid",
		"lastattempt.teamsubmission", "lastattempt.teamsubmission.status", "lastattempt.teamsubmission.timemodified",
		"lastattempt.teamsubmission.assignment", "lastattempt.gradingstatus", "lastattempt.locked", "lastattempt.canedit",
		"lastattempt.cansubmit", "lastattempt.submissionsenabled", "lastattempt.extensionduedate", "feedback", "feedback.gradefordisplay", "feedback.gradeddate",
		"feedback.grade", "feedback.grade.assignment", "feedback.grade.userid", "gradingsummary",
		"gradingsummary.participantcount", "gradingsummary.submissiondraftscount",
		"gradingsummary.submissionssubmittedcount", "gradingsummary.submissionsneedgradingcount"},
	FnGradeItems: {"usergrades", "usergrades.courseid", "usergrades.userid", "usergrades.gradeitems",
		"usergrades.gradeitems.id", "usergrades.gradeitems.itemname", "usergrades.gradeitems.itemtype",
		"usergrades.gradeitems.itemmodule", "usergrades.gradeitems.iteminstance", "usergrades.gradeitems.cmid",
		"usergrades.gradeitems.weightraw", "usergrades.gradeitems.graderaw", "usergrades.gradeitems.gradedategraded",
		"usergrades.gradeitems.gradeishidden", "usergrades.gradeitems.gradeformatted", "usergrades.gradeitems.grademin",
		"usergrades.gradeitems.grademax", "usergrades.gradeitems.rangeformatted", "usergrades.gradeitems.percentageformatted",
		"usergrades.gradeitems.lettergradeformatted", "usergrades.gradeitems.rank", "usergrades.gradeitems.numusers",
		"usergrades.gradeitems.averageformatted", "usergrades.gradeitems.feedback"},
	FnCourseGrades: {"grades", "grades.courseid", "grades.grade", "grades.rank"},
	// No location: get_calendar_events declares none (the action events do).
	FnCalendarEvents: {"events", "events.id", "events.name", "events.description", "events.courseid", "events.modulename",
		"events.instance", "events.eventtype", "events.timestart", "events.timeduration"},
	FnActionEvents: {"events", "events.id", "events.name", "events.location", "events.modulename", "events.instance",
		"events.eventtype", "events.timestart", "events.timesort", "events.overdue", "events.url", "events.course", "events.course.id",
		"events.course.fullname", "events.action", "events.action.name", "events.action.url", "events.action.actionable"},
	FnForums: {"id", "course", "type", "name", "intro", "cmid", "numdiscussions"},
	FnDiscussions: {"discussions", "discussions.id", "discussions.discussion", "discussions.name", "discussions.subject",
		"discussions.message", "discussions.userfullname", "discussions.userid", "discussions.created", "discussions.timemodified",
		"discussions.numreplies", "discussions.pinned"},
	// The post exporter's attachments are stored_file_exporter's: no mimetype.
	FnPosts: {"posts", "posts.id", "posts.subject", "posts.message", "posts.discussionid", "posts.parentid", "posts.hasparent",
		"posts.timecreated", "posts.timemodified", "posts.author", "posts.author.id", "posts.author.fullname", "posts.attachments",
		"posts.attachments.filename", "posts.attachments.filesize", "posts.attachments.url", "forumid", "courseid"},
	FnParticipants:  {"fullname", "roles", "roles.shortname", "roles.name", "email"},
	FnQuizBestGrade: {"hasgrade", "grade"},
	FnUserGroups:    {"groups", "groups.id", "groups.name", "groups.description", "groups.courseid"},
	// group_description, the same structure as the user's groups.
	FnActivityGroups: {"groups", "groups.id", "groups.name", "groups.description", "groups.courseid"},
	FnBBBRecordings:  {"status", "tabledata", "tabledata.data"},
	FnUpdatesSince: {"instances", "instances.contextlevel", "instances.id", "instances.updates", "instances.updates.name",
		"instances.updates.timeupdated", "instances.updates.itemids"},
	FnQuizAttempts: {"attempts", "attempts.quiz", "attempts.userid", "attempts.state", "attempts.timestart",
		"attempts.id", "attempts.attempt", "attempts.timefinish", "attempts.sumgrades"},
	// get_attempt_review_returns with attempt_structure and question_structure
	FnQuizReview: {"grade", "attempt", "attempt.id", "attempt.quiz", "attempt.attempt", "attempt.state", "attempt.timestart",
		"attempt.timefinish", "attempt.sumgrades", "additionaldata", "additionaldata.id", "additionaldata.content", "questions", "questions.slot",
		"questions.type", "questions.questionnumber", "questions.html", "questions.state", "questions.status", "questions.mark",
		"questions.maxmark", "questions.responsefileareas", "questions.responsefileareas.files", "questions.responsefileareas.files.filename"},
	FnChoices: {"choices", "choices.id", "choices.coursemodule", "choices.course", "choices.name", "choices.intro", "choices.timeopen",
		"choices.timeclose", "choices.allowupdate", "choices.allowmultiple", "choices.limitanswers"},
	FnChoiceOptions: {"options", "options.id", "options.text", "options.maxanswers", "options.countanswers", "options.checked", "options.disabled"},
	// The plugin mod_choicegroup, classes/external.php of its main branch.
	FnGroupChoiceOptions: {"options", "options.id", "options.groupid", "options.name", "options.maxanswers", "options.countanswers",
		"options.checked", "options.disabled"},
	FnGlossaryEntries: {"count", "entries", "entries.id", "entries.glossaryid", "entries.concept", "entries.definition", "entries.timecreated",
		"entries.timemodified", "entries.teacherentry", "entries.approved", "entries.attachments", "entries.attachments.filename"},
	FnSubwikis:          {"subwikis", "subwikis.id", "subwikis.wikiid", "subwikis.groupid", "subwikis.userid"},
	FnWikiPages:         {"pages", "pages.id", "pages.title", "pages.cachedcontent", "pages.timecreated", "pages.timemodified", "pages.firstpage"},
	FnSubmitChoice:      {"answers", "warnings"},
	FnSubmitGroupChoice: {"status", "warnings"},
	FnListParticipants:  {"fullname", "submitted", "requiregrading", "grantedextension", "submissionstatus", "groupname"},
	FnCourseProfiles:    {"id", "roles", "roles.shortname"},
	// The *_by_courses functions share the standard course module fields.
	FnPages:     {"pages", "pages.id", "pages.coursemodule", "pages.course", "pages.name", "pages.intro", "pages.content", "pages.timemodified"},
	FnResources: {"resources", "resources.id", "resources.coursemodule", "resources.course", "resources.name", "resources.intro", "resources.timemodified"},
	FnURLs:      {"urls", "urls.id", "urls.coursemodule", "urls.course", "urls.name", "urls.intro", "urls.externalurl", "urls.timemodified"},
	FnFolders:   {"folders", "folders.id", "folders.coursemodule", "folders.course", "folders.name", "folders.intro", "folders.timemodified"},
	FnQuizzes: {"quizzes", "quizzes.id", "quizzes.coursemodule", "quizzes.course", "quizzes.name", "quizzes.intro",
		"quizzes.timeopen", "quizzes.timeclose", "quizzes.timelimit", "quizzes.attempts", "quizzes.grade"},
	// user_description (user/externallib.php); the setting list of
	// tool_mobile\external::get_config_returns.
	FnUserByField:  {"id", "timezone"},
	FnMobileConfig: {"settings", "settings.name", "settings.value"},
	// The write functions' answers: status and warnings of the manual
	// completion (completion/classes/external.php), the warnings list of
	// saving and handing in (mod/assign/externallib.php), the post id,
	// post export and messages of a reply and the discussion id of a new
	// discussion (mod/forum/externallib.php).
	FnCompletionManually: {"status", "warnings"},
	FnSaveSubmission:     {"item", "itemid", "warningcode", "message"},
	FnSubmitForGrading:   {"item", "itemid", "warningcode", "message"},
	FnAddPost: {"postid", "warnings", "post", "post.id", "post.discussionid", "post.parentid", "post.subject",
		"post.author", "post.author.id", "messages", "messages.type", "messages.message"},
	FnAddDiscussion: {"discussionid", "warnings"},
	// No opening or closing time: get_bigbluebuttonbns_by_courses declares none.
	FnBBB: {"bigbluebuttonbns", "bigbluebuttonbns.id", "bigbluebuttonbns.coursemodule", "bigbluebuttonbns.course",
		"bigbluebuttonbns.name", "bigbluebuttonbns.intro"},
}

// declared53 are fields only Moodle 5.x declares (read at v5.3.2; 4.5
// has none of them): code that decodes one must work without it.
var declared53 = map[string][]string{
	// 'duedate' => new external_value(PARAM_INT, 'The due date for the
	// quiz. (0 = no due date.)', VALUE_OPTIONAL), public/mod/quiz/classes/external.php.
	FnQuizzes: {"quizzes.duedate"},
}

func init() {
	declared[FnModuleByInstance] = declared[FnCourseModule]
	declared[FnQuizAttemptsOld] = declared[FnQuizAttempts]
}

// decodedFields walks the JSON fields a type decodes ("a.b" for nested
// ones; a struct type is followed, other types end a path).
func decodedFields(t reflect.Type, prefix string) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t == reflect.TypeFor[time.Time]() {
		return nil
	}
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && tag == "" {
			out = append(out, decodedFields(f.Type, prefix)...)
			continue
		}
		if !f.IsExported() || tag == "" || tag == "-" {
			continue
		}
		out = append(out, prefix+tag)
		out = append(out, decodedFields(f.Type, prefix+tag+".")...)
	}
	return out
}

// TestDecodedFieldsAreDeclared: every field the code decodes from an
// answer is one Moodle 4.5 and 5.3 declare for that function; a field
// Moodle does not declare is never sent, so a tool would promise
// something it can never show.
func TestDecodedFieldsAreDeclared(t *testing.T) {
	t.Parallel()
	cases := []struct {
		fn     string
		prefix string
		v      any
	}{
		{SiteInfoFunction, "", SiteInfo{}},
		{FnUsersCourses, "", Course{}},
		{FnContents, "", Section{}},
		{FnCourseModule, "cm.", CourseModule{}},
		{FnModuleByInstance, "cm.", CourseModule{}},
		{FnAssignments, "courses.assignments.", Assignment{}},
		{FnSubmissionStatus, "", StatusWithSummary{}},
		{FnGradeItems, "usergrades.gradeitems.", GradeItem{}},
		{FnCourseGrades, "grades.", CourseGrade{}},
		{FnCalendarEvents, "events.", CalendarEvent{}},
		{FnActionEvents, "events.", ActionEvent{}},
		{FnForums, "", Forum{}},
		{FnDiscussions, "discussions.", Discussion{}},
		{FnPosts, "", DiscussionPosts{}},
		{FnParticipants, "", Participant{}},
		{FnUserGroups, "groups.", Group{}},
		{FnActivityGroups, "groups.", Group{}},
		{FnUpdatesSince, "instances.", UpdatedInstance{}},
		{FnQuizAttempts, "attempts.", QuizAttempt{}},
		{FnQuizAttemptsOld, "attempts.", QuizAttempt{}},
		{FnQuizReview, "", QuizReview{}},
		{FnGlossaryEntries, "entries.", GlossaryEntry{}},
		{FnSubwikis, "subwikis.", Subwiki{}},
		{FnWikiPages, "pages.", WikiPage{}},
		{FnListParticipants, "", AssignParticipant{}},
		{FnCourseProfiles, "", profileRoles{}},
	}
	for _, c := range cases {
		for _, field := range decodedFields(reflect.TypeOf(c.v), c.prefix) {
			if !slices.Contains(declared[c.fn], field) {
				t.Errorf("%s: the code decodes %q, which Moodle does not declare", c.fn, field)
			}
		}
	}
	// Decoders with an answer struct of their own (AssignmentTimes).
	for fn, fields := range map[string][]string{FnAssignments: {"courses.assignments.cmid", "courses.assignments.timemodified"}} {
		for _, field := range fields {
			if !slices.Contains(declared[fn], field) {
				t.Errorf("%s: the code decodes %q, which Moodle does not declare", fn, field)
			}
		}
	}
	// ChoiceOption serves both kinds of choice.
	for _, field := range decodedFields(reflect.TypeFor[ChoiceOption](), "options.") {
		if !slices.Contains(declared[FnChoiceOptions], field) && !slices.Contains(declared[FnGroupChoiceOptions], field) {
			t.Errorf("ChoiceOption decodes %q, which neither function declares", field)
		}
	}
	// Activity serves every *_by_courses function: each of its fields
	// must be declared by at least one of them.
	for _, field := range decodedFields(reflect.TypeFor[Activity](), "") {
		found := false
		for fn, list := range listOf {
			found = found || slices.Contains(declared[fn], list+"."+field) || slices.Contains(declared53[fn], list+"."+field)
		}
		if !found {
			t.Errorf("Activity decodes %q, which no *_by_courses function declares", field)
		}
	}
}

// TestCheckedFieldsAreDeclared: the ids the answer checks compare
// (identity.go) are declared fields too.
func TestCheckedFieldsAreDeclared(t *testing.T) {
	t.Parallel()
	checked := map[string][]string{
		FnSubmissionStatus: {"lastattempt.submission.assignment", "lastattempt.teamsubmission.assignment",
			"feedback.grade.assignment", "lastattempt.submission.userid", "feedback.grade.userid"},
		FnGradeItems:       {"usergrades.courseid", "usergrades.userid"},
		FnCourseModule:     {"cm.id"},
		FnModuleByInstance: {"cm.instance", "cm.modname"},
		FnContents:         {"modules.id"},
		FnAssignments:      {"courses.id", "courses.assignments.course"},
		FnForums:           {"course"},
		FnQuizAttempts:     {"attempts.quiz", "attempts.userid"},
		FnPosts:            {"posts.discussionid"},
		FnUserGroups:       {"groups.courseid"},
		FnGlossaryEntries:  {"entries.glossaryid"},
		FnSubwikis:         {"subwikis.wikiid"},
		FnCourseProfiles:   {"id"},
		FnUserByField:      {"id"},
		FnBBBRecordings:    {"tabledata.data"},
		FnQuizBestGrade:    {"hasgrade", "grade"},
	}
	for fn, list := range listOf {
		checked[fn] = append(checked[fn], list+".course")
	}
	for fn, fields := range checked {
		for _, f := range fields {
			if !slices.Contains(declared[fn], f) {
				t.Errorf("%s: the answer check reads %q, which Moodle does not declare", fn, f)
			}
		}
	}
}
