// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"strconv"
	"time"
)

// Functions of the task-shaped tools beyond those of the curated tools.
const (
	FnUpdatesSince = "core_course_get_updates_since"
	// FnQuizAttempts replaces FnQuizAttemptsOld (Moodle 5.0 added it and
	// deprecated the old one; 4.5 has only the old one).
	FnQuizAttempts     = "mod_quiz_get_user_quiz_attempts"
	FnQuizAttemptsOld  = "mod_quiz_get_user_attempts"
	FnListParticipants = "mod_assign_list_participants"
	// FnActivityGroups lists the groups the user may see in an activity
	// (moodle_mobile_app in 4.5 and 5.3).
	FnActivityGroups = "core_group_get_activity_allowed_groups"
)

// ActivityGroupsReq reads the groups the user may see in an activity, by
// its course module id. The user is the token's: the optional userid
// (another user needs moodle/course:managegroups) is never sent.
func ActivityGroupsReq(cmid int64) Req {
	return Req{Function: FnActivityGroups, Params: url.Values{"cmid": {itoa(cmid)}}}
}

// ActivityGroups decodes the groups of an activity: id, name and
// description of each (group_description in group/externallib.php).
func ActivityGroups(r Res) ([]Group, error) {
	var out struct {
		Groups []Group `json:"groups"`
	}
	err := Decode(r, &out)
	return out.Groups, err
}

// Fallback names the function the tools use in fn's place on a site
// without fn ("" when none): FnQuizAttemptsOld for FnQuizAttempts.
func Fallback(fn string) string {
	if fn == FnQuizAttempts {
		return FnQuizAttemptsOld
	}
	return ""
}

// GradingSummary is what mod_assign_get_submission_status adds for a user
// who may view the grades of an assignment (a teacher or tutor): counts
// only, no names.
type GradingSummary struct {
	ParticipantCount int64 `json:"participantcount"`
	DraftCount       int64 `json:"submissiondraftscount"`
	SubmittedCount   int64 `json:"submissionssubmittedcount"`
	NeedGradingCount int64 `json:"submissionsneedgradingcount"`
}

// StatusWithSummary is mod_assign_get_submission_status with the grading
// summary a teacher gets.
type StatusWithSummary struct {
	SubmissionStatus
	GradingSummary *GradingSummary `json:"gradingsummary"`
}

// SubmissionStatusForGroupReq reads the status of an assignment for the
// caller, the grading summary limited to a group (groupID 0: all).
func SubmissionStatusForGroupReq(assignID, groupID int64) Req {
	r := SubmissionStatusReq(assignID)
	if groupID > 0 {
		r.Params.Set("groupid", itoa(groupID))
	}
	return r
}

// UpdatesSinceReq asks what changed in a course since a time.
func UpdatesSinceReq(courseID int64, since time.Time) Req {
	return Req{Function: FnUpdatesSince, Params: url.Values{"courseid": {itoa(courseID)}, "since": {itoa(since.Unix())}}}
}

// Update is one changed area of an activity ("configuration",
// "contentfiles", "gradeitems", "discussions").
type Update struct {
	Name        string  `json:"name"`
	TimeUpdated int64   `json:"timeupdated"`
	ItemIDs     []int64 `json:"itemids"`
}

// UpdatedInstance is an activity (contextlevel "module", ID its cmid)
// with its changed areas.
type UpdatedInstance struct {
	ContextLevel string   `json:"contextlevel"`
	ID           int64    `json:"id"`
	Updates      []Update `json:"updates"`
}

// UpdatesSince decodes core_course_get_updates_since.
func UpdatesSince(r Res) ([]UpdatedInstance, error) {
	var out struct {
		Instances []UpdatedInstance `json:"instances"`
	}
	err := Decode(r, &out)
	return out.Instances, err
}

// ContentsLightReq reads a course's sections and activities without their
// files (names, types and instances only).
func ContentsLightReq(courseID int64) Req {
	return Req{Function: FnContents, Params: url.Values{
		"courseid": {itoa(courseID)}, "options[0][name]": {"excludecontents"}, "options[0][value]": {"1"},
	}}
}

// QuizAttemptsReq reads the user's attempts of a quiz (all states) with
// function, FnQuizAttempts or on older sites FnQuizAttemptsOld.
func QuizAttemptsReq(function string, quizID int64) Req {
	return Req{Function: function, Params: url.Values{"quizid": {itoa(quizID)}, "status": {"all"}}}
}

// QuizAttempt is one attempt: state inprogress, overdue, finished or
// abandoned, since Moodle 5.0 (FnQuizAttempts only) also submitted
// (waiting for grading) or notstarted (created in advance).
type QuizAttempt struct {
	ID         int64  `json:"id"`
	Quiz       int64  `json:"quiz"`
	Number     int    `json:"attempt"`
	State      string `json:"state"`
	TimeStart  int64  `json:"timestart"`
	TimeFinish int64  `json:"timefinish"`
	// Marks is the sum of the marks, nil when the quiz hides them.
	Marks *float64 `json:"sumgrades"`
}

// QuizAttempts decodes the attempts.
func QuizAttempts(r Res) ([]QuizAttempt, error) {
	var out struct {
		Attempts []QuizAttempt `json:"attempts"`
	}
	err := Decode(r, &out)
	return out.Attempts, err
}

// MaxListedParticipants caps one list of an assignment's participants.
const MaxListedParticipants = 500

// ListParticipantsReq lists an assignment's participants with their
// submission state (a teacher's view), optionally of one group: groupID
// 0 lists all, another id only the members of that group (Moodle's
// groupid parameter, VALUE_REQUIRED in 4.5 and 5.3). Moodle names a
// participant's group (GroupName) only in a team submission assignment;
// to filter by group, pass its id (ActivityGroups resolves a name).
func ListParticipantsReq(assignID, groupID int64) Req {
	return Req{Function: FnListParticipants, Params: url.Values{
		"assignid": {itoa(assignID)}, "groupid": {itoa(groupID)}, "filter": {""},
		"skip": {"0"}, "limit": {strconv.Itoa(MaxListedParticipants)}, "onlyids": {"0"}, "includeenrolments": {"0"},
	}}
}

// GradableAssignmentsReq reads the assignments of courses where the user
// holds mod/assign:grade (a teacher or tutor); Moodle leaves out the other
// courses.
func GradableAssignmentsReq(courseIDs []int64) Req {
	r := AssignmentsReq(courseIDs)
	r.Params.Set("capabilities[0]", "mod/assign:grade")
	return r
}

// AssignParticipant is one participant of an assignment, reduced to what
// the tools hand out: the name, the group and the submission state. Ids,
// e-mail addresses and other profile fields are never decoded.
type AssignParticipant struct {
	FullName         string `json:"fullname"`
	Submitted        Bool   `json:"submitted"`
	RequireGrading   Bool   `json:"requiregrading"`
	GrantedExtension Bool   `json:"grantedextension"`
	SubmissionStatus string `json:"submissionstatus"`
	GroupName        string `json:"groupname"`
}

// AssignParticipants decodes mod_assign_list_participants.
func AssignParticipants(r Res) ([]AssignParticipant, error) {
	var out []AssignParticipant
	err := Decode(r, &out)
	return out, err
}
