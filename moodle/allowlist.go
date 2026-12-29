// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Functions the curated tools call (all part of moodle_mobile_app; each is
// called only when the site info lists it for the token).
const (
	FnUsersCourses       = "core_enrol_get_users_courses" //nolint:misspell // British on purpose: Moodle function name
	FnContents           = "core_course_get_contents"
	FnCourseModule       = "core_course_get_course_module"
	FnModuleByInstance   = "core_course_get_course_module_by_instance"
	FnAssignments        = "mod_assign_get_assignments"
	FnSubmissionStatus   = "mod_assign_get_submission_status"
	FnGradeItems         = "gradereport_user_get_grade_items"
	FnCourseGrades       = "gradereport_overview_get_course_grades"
	FnCalendarEvents     = "core_calendar_get_calendar_events"
	FnActionEvents       = "core_calendar_get_action_events_by_timesort"
	FnForums             = "mod_forum_get_forums_by_courses"
	FnDiscussions        = "mod_forum_get_forum_discussions"
	FnPosts              = "mod_forum_get_discussion_posts"
	FnParticipants       = "core_enrol_get_enrolled_users" //nolint:misspell // British on purpose: Moodle function name
	FnQuizzes            = "mod_quiz_get_quizzes_by_courses"
	FnQuizBestGrade      = "mod_quiz_get_user_best_grade"
	FnPages              = "mod_page_get_pages_by_courses"
	FnResources          = "mod_resource_get_resources_by_courses"
	FnURLs               = "mod_url_get_urls_by_courses"
	FnFolders            = "mod_folder_get_folders_by_courses"
	FnUserGroups         = "core_group_get_course_user_groups"
	FnBBB                = "mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses"
	FnBBBRecordings      = "mod_bigbluebuttonbn_get_recordings"
	FnCompletionStatuses = "core_completion_get_activities_completion_status"
)

// Functions of the semester and teacher filters, section dates and
// notifications; both part of moodle_mobile_app. The notifications are
// a curated read only: the generic call never reaches messages.
const (
	FnCoursesByField = "core_course_get_courses_by_field"
	FnNotifications  = "message_popup_get_popup_notifications"
)

// readOnlyFunctions is the explicit allowlist of the generic read-only
// call: functions of the mobile service that only read the user's own view
// of Moodle. A function must be listed here, match readOnlyPattern and hit
// no entry of the denylist (ErrNotReadOnly otherwise). It is never changed
// at run time; ReadOnlyNames and IsReadOnly read it.
var readOnlyFunctions = map[string]bool{
	"core_webservice_get_site_info": true,
	// Courses, categories, contents and changes.
	"core_course_get_contents":                                    true,
	"core_course_get_courses_by_field":                            true,
	"core_course_get_categories":                                  true,
	"core_course_get_updates_since":                               true,
	"core_course_get_course_module":                               true,
	"core_course_get_course_module_by_instance":                   true,
	"core_course_get_enrolled_courses_by_timeline_classification": true,
	"core_course_get_recent_courses":                              true,
	"core_enrol_get_users_courses":                                true, //nolint:misspell // British on purpose: Moodle function name
	"core_completion_get_activities_completion_status":            true,
	"core_completion_get_course_completion_status":                true,
	"core_block_get_course_blocks":                                true,
	"core_group_get_course_user_groups":                           true,
	"core_group_get_activity_groupmode":                           true,
	"core_group_get_activity_allowed_groups":                      true,
	"core_calendar_get_calendar_events":                           true,
	"core_calendar_get_action_events_by_courses":                  true,
	"core_calendar_get_action_events_by_course":                   true,
	"core_calendar_get_action_events_by_timesort":                 true,
	"core_calendar_get_calendar_upcoming_view":                    true,
	"core_calendar_get_calendar_monthly_view":                     true,
	"core_calendar_get_calendar_day_view":                         true,
	"core_calendar_get_calendar_event_by_id":                      true,
	"gradereport_user_get_grade_items":                            true,
	"gradereport_user_get_grades_table":                           true,
	"gradereport_overview_get_course_grades":                      true,
	"mod_assign_get_assignments":                                  true,
	"mod_assign_get_submission_status":                            true,
	"mod_forum_get_forums_by_courses":                             true,
	"mod_forum_get_forum_discussions":                             true,
	"mod_forum_get_discussion_posts":                              true,
	"mod_forum_get_forum_access_information":                      true,
	"mod_page_get_pages_by_courses":                               true,
	"mod_resource_get_resources_by_courses":                       true,
	"mod_url_get_urls_by_courses":                                 true,
	"mod_folder_get_folders_by_courses":                           true,
	"mod_label_get_labels_by_courses":                             true,
	"mod_book_get_books_by_courses":                               true,
	"mod_quiz_get_quizzes_by_courses":                             true,
	"mod_quiz_get_user_best_grade":                                true,
	"mod_quiz_get_user_attempts":                                  true,
	"mod_quiz_get_user_quiz_attempts":                             true,
	"mod_quiz_get_quiz_access_information":                        true,
	"mod_quiz_get_quiz_feedback_for_grade":                        true,
	FnChoices:                                                     true,
	FnChoiceOptions:                                               true,
	"mod_feedback_get_feedbacks_by_courses":                       true,
	"mod_lesson_get_lessons_by_courses":                           true,
	"mod_glossary_get_glossaries_by_courses":                      true,
	FnGlossaryEntries:                                             true,
	FnSubwikis:                                                    true,
	FnWikiPages:                                                   true,
	"mod_wiki_get_wikis_by_courses":                               true,
	"mod_data_get_databases_by_courses":                           true,
	"mod_workshop_get_workshops_by_courses":                       true,
	"mod_scorm_get_scorms_by_courses":                             true,
	"mod_h5pactivity_get_h5pactivities_by_courses":                true,
	"mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses":         true,
	"mod_bigbluebuttonbn_get_recordings":                          true,
	"mod_chat_get_chats_by_courses":                               true,
	"mod_survey_get_surveys_by_courses":                           true,
	"mod_imscp_get_imscps_by_courses":                             true,
	"core_course_get_user_navigation_options":                     true,
	"core_course_get_user_administration_options":                 true,
}

// deniedFunctions are read-like functions the generic call refuses even
// though their names look harmless, with the reason (DeniedReason).
var deniedFunctions = map[string]string{
	"core_enrol_get_enrolled_users":                 "lists every participant; moodle_course_participants asks for full names and roles only", //nolint:misspell // British on purpose: Moodle function name
	"core_enrol_get_enrolled_users_with_capability": "lists other people",                                                                     //nolint:misspell // British on purpose: Moodle function name
	"core_course_get_enrolled_users_by_cmid":        "lists other people",
	"core_user_get_users_by_field":                  "other people's profiles",
	"core_user_get_course_user_profiles":            "other people's profiles and roles; moodle_overview and moodle_my_courses show the user's own role per course",
	"core_message_get_messages":                     "private messages; can mark them read",
	"core_files_get_unused_draft_itemid":            "creates a draft area",
	"tool_mobile_get_autologin_key":                 "a sign-in key",
	"mod_lti_get_tool_launch_data":                  "signed launch parameters",
	"mod_quiz_get_attempt_data":                     "may record the attempt as viewed",
	FnQuizReview:                                    "each question as raw HTML; moodle_quiz_review gives it as text",
	FnGroupChoiceOptions:                            "takes any user's id; moodle_choices asks for the user's own answer only",
	"mod_lesson_get_page_data":                      "may record progress",
	"mod_assign_get_user_flags":                     "teacher data",
	"mod_assign_get_grades":                         "every student's grades (teacher data)",
	"mod_assign_get_submissions":                    "every student's submissions (teacher data)",
	"mod_assign_list_participants":                  "lists other people; moodle_assignment_submissions shows names and states only",
}

// readOnlyPattern is the shape a read-only function name must have.
var readOnlyPattern = regexp.MustCompile(`^(core_[a-z]+_get_[a-z_]+|mod_[a-z0-9]+_get_[a-z0-9_]+|gradereport_[a-z]+_get_[a-z_]+|core_calendar_get_[a-z_]+)$`)

// denyWords are parts of a function name that write, administrate or reach
// other people's private data; any of them refuses the function, also when
// it is on the allowlist.
var denyWords = []string{
	"save", "submit", "add", "delete", "update", "create", "set", "send", "edit", "remove", "mark", "start",
	"process", "launch", "import", "upload", "toggle", "lock", "unlock", "copy", "move", "duplicate",
	"enrol", "unenrol", "unassign", "autologin", "key", "token", "message", "draft", //nolint:misspell // British on purpose: Moodle's words
}

// denyPrefixes are areas the generic call never reaches.
var denyPrefixes = []string{"core_message_", "core_auth_", "core_role_", "core_user_", "tool_", "auth_", "enrol_", "core_files_", "core_admin_"} //nolint:misspell // British on purpose: Moodle plugin type

// ErrNotReadOnly refuses a function outside the read-only allowlist.
var ErrNotReadOnly = errors.New("this Moodle function is not on the read-only allowlist")

// CheckReadOnly tells whether the generic read-only call may run function.
func CheckReadOnly(function string) error { return checkReadOnly(function, readOnlyFunctions) }

// IsReadOnly tells whether the generic read-only call may run function.
func IsReadOnly(function string) bool { return CheckReadOnly(function) == nil }

// ReadOnlyNames returns the read-only allowlist, sorted; the list is a
// copy.
func ReadOnlyNames() []string {
	var out []string
	for fn := range readOnlyFunctions {
		if IsReadOnly(fn) {
			out = append(out, fn)
		}
	}
	slices.Sort(out)
	return out
}

// checkReadOnly is CheckReadOnly against an allowlist of the caller's.
func checkReadOnly(function string, allow map[string]bool) error {
	if _, denied := deniedFunctions[function]; denied || !allow[function] || !readOnlyPattern.MatchString(function) {
		return ErrNotReadOnly
	}
	for _, p := range denyPrefixes {
		if strings.HasPrefix(function, p) {
			return ErrNotReadOnly
		}
	}
	// The verb part: everything after the "get". "get_updates_since" holds
	// "updates", not the word "update".
	_, rest, _ := strings.Cut(function, "_get_")
	parts := "_" + rest + "_"
	for _, w := range denyWords {
		if strings.Contains(parts, "_"+w+"_") {
			return ErrNotReadOnly
		}
	}
	// Write verbs before the "get" (mod_x_save_get_...) are caught too.
	before, _, _ := strings.Cut(function, "_get_")
	head := "_" + before + "_"
	for _, w := range []string{"save", "submit", "add", "delete", "update", "create", "set", "send"} {
		if strings.Contains(head, "_"+w+"_") {
			return ErrNotReadOnly
		}
	}
	return nil
}

// Write functions: the only ones the write tools may call. The generic
// read-only call refuses every one of them (CheckReadOnly).
const (
	FnCompletionManually = "core_completion_update_activity_completion_status_manually"
	FnSaveSubmission     = "mod_assign_save_submission"
	FnSubmitForGrading   = "mod_assign_submit_for_grading"
	FnAddPost            = "mod_forum_add_discussion_post"
	FnAddDiscussion      = "mod_forum_add_discussion"
)

// writeFunctions is the explicit write allowlist, separate from the read
// allowlist, with what each function does (WriteNames, WriteDescription).
var writeFunctions = map[string]string{
	FnCompletionManually: "marks an activity done or not done for the user (manual completion)",
	FnSaveSubmission:     "saves the online text of the user's assignment submission (a draft until handed in)",
	FnSubmitForGrading:   "hands the user's assignment submission in for grading (final on most sites)",
	FnAddPost:            "replies to a forum post under the user's name",
	FnAddDiscussion:      "starts a forum discussion under the user's name",
	FnSubmitChoice:       "answers a choice activity for the user, in place of an earlier answer",
	FnSubmitGroupChoice:  "puts the user into a group of a group choice, in place of an earlier one",
}

// ErrNotWritable refuses a function outside the write allowlist.
var ErrNotWritable = errors.New("this Moodle function is not on the write allowlist")

// CheckWrite tells whether a write tool may run function.
func CheckWrite(function string) error {
	if _, ok := writeFunctions[function]; !ok {
		return ErrNotWritable
	}
	return nil
}

// WriteDescription returns what a function on the write allowlist does,
// and whether it is on that list.
func WriteDescription(function string) (string, bool) {
	d, ok := writeFunctions[function]
	return d, ok
}

// WriteNames returns the write allowlist, sorted; the list is a copy.
func WriteNames() []string {
	out := make([]string, 0, len(writeFunctions))
	for fn := range writeFunctions {
		out = append(out, fn)
	}
	slices.Sort(out)
	return out
}

// Access is how the server treats a function.
type Access string

// Access kinds of Classify.
const (
	// AccessRead: the generic read-only call may run it.
	AccessRead Access = "read"
	// AccessWrite: a confirmed write tool may run it.
	AccessWrite Access = "write"
	// AccessDenied: neither; DeniedReason may say why.
	AccessDenied Access = "denied"
)

// Classify tells how the server treats a function name.
func Classify(function string) Access {
	switch {
	case CheckReadOnly(function) == nil:
		return AccessRead
	case CheckWrite(function) == nil:
		return AccessWrite
	}
	return AccessDenied
}

// DeniedReason explains why a function is denied ("" for read or write).
func DeniedReason(function string) string {
	if Classify(function) != AccessDenied {
		return ""
	}
	if r, ok := deniedFunctions[function]; ok {
		return r
	}
	for _, p := range denyPrefixes {
		if strings.HasPrefix(function, p) {
			return "area " + strings.TrimSuffix(p, "_") + " is never reached"
		}
	}
	for _, w := range denyWords {
		for part := range strings.SplitSeq(function, "_") {
			if part != w {
				continue
			}
			switch w {
			case "enrol", "unenrol", "message": //nolint:misspell // British on purpose: Moodle's words
				// Enrollment and messaging are areas, not writes:
				// "message_popup_get_popup_notifications" only reads.
				return "area " + strings.TrimPrefix(w, "un") + " is never reached"
			case "key", "token", "autologin":
				return "reaches keys or credentials (" + w + ")"
			}
			return "writes, administrates or reaches private data (" + w + ")"
		}
	}
	return "not on the read-only allowlist"
}
