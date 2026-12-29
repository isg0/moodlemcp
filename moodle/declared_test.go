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
		FnGlossaryEntries:  {"entries.glossaryid", "entries.sourceglossaryid"},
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

// TestOptionalFieldsAreRead: every field marked optional is one of those read.
func TestOptionalFieldsAreRead(t *testing.T) {
	t.Parallel()
	for fn, paths := range optional {
		for _, p := range paths {
			if !slices.Contains(ReadFields(fn), p) {
				t.Errorf("%s: %s is not a field that is read", fn, p)
			}
		}
	}
}
