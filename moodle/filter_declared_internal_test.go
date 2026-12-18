// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"reflect"
	"slices"
	"testing"
)

// The answer fields of the course filters, the forum tracking and the
// notifications, as Moodle 4.5 and 5.3 declare them alike (v4.5.17 and
// v5.3.2): get_courses_by_field_returns (get_course_structure:
// categoryname, contacts.fullname; format, startdate and marker for a
// user who may enter the course) in course/externallib.php;
// get_forums_by_courses_returns (istracked, unreadpostscount) and
// get_forum_discussions_returns (numunread, starred) in
// mod/forum/externallib.php; get_popup_notifications_returns in
// message/output/popup/externallib.php.
func init() {
	declared[FnCoursesByField] = []string{"courses", "courses.id", "courses.shortname", "courses.fullname",
		"courses.categoryname", "courses.categoryid", "courses.summary", "courses.customfields", "courses.customfields.name",
		"courses.customfields.type", "courses.customfields.value", "courses.contacts", "courses.contacts.fullname", "courses.format", "courses.startdate",
		"courses.marker"}
	declared[FnNotifications] = []string{"notifications", "notifications.id", "notifications.useridto",
		"notifications.subject", "notifications.text", "notifications.fullmessagehtml", "notifications.contexturl", "notifications.contexturlname",
		"notifications.timecreated", "notifications.timeread", "notifications.component", "notifications.eventtype",
		"unreadcount"}
	declared[FnCategories] = []string{"id", "name", "path"}
	declared[FnCourseBlocks] = []string{"blocks", "blocks.name", "blocks.contents", "blocks.contents.title",
		"blocks.contents.content", "blocks.contents.footer"}
	declared[FnForums] = append(declared[FnForums], "istracked", "unreadpostscount")
	declared[FnDiscussions] = append(declared[FnDiscussions], "discussions.numunread", "discussions.starred")
}

// TestFilterFieldsAreDeclared is TestDecodedFieldsAreDeclared for the
// types of filter.go.
func TestFilterFieldsAreDeclared(t *testing.T) {
	t.Parallel()
	cases := []struct {
		fn     string
		prefix string
		v      any
	}{
		{FnCoursesByField, "courses.", CourseInfo{}},
		{FnCategories, "", Category{}},
		{FnCourseBlocks, "blocks.", Block{}},
		{FnForums, "", TrackedForum{}},
		{FnDiscussions, "discussions.", TrackedDiscussion{}},
		{FnNotifications, "", Notifications{}},
	}
	for _, c := range cases {
		fields := decodedFields(reflect.TypeOf(c.v), c.prefix)
		if len(fields) == 0 {
			t.Errorf("%s: no fields", c.fn)
		}
		for _, field := range fields {
			if !slices.Contains(declared[c.fn], field) {
				t.Errorf("%s: the code decodes %q, which Moodle does not declare", c.fn, field)
			}
		}
	}
}
