// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Course filters, forum tracking, section dates and notifications. Every
// field here is declared by Moodle 4.5 and 5.3 alike (source at v4.5.17
// and v5.3.2).

// CourseInfo is one course of core_course_get_courses_by_field
// (course/externallib.php get_course_public_information plus the course
// fields for a user who may enter the course): the category's name, the
// course contacts (the teachers by default: $CFG->coursecontact) and the
// course format with its start and the section the teacher highlighted
// (marker).
type CourseInfo struct {
	ID           int64  `json:"id"`
	ShortName    string `json:"shortname"`
	FullName     string `json:"fullname"`
	CategoryName string `json:"categoryname"`
	CategoryID   int64  `json:"categoryid"`
	// Summary is the course summary (HTML); CustomFields the course's
	// custom fields the user may see (export_instance_data).
	Summary      string `json:"summary"`
	CustomFields []struct {
		Name  string `json:"name"`
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"customfields"`
	Contacts []struct {
		FullName string `json:"fullname"`
	} `json:"contacts"`
	Format    string `json:"format"`
	StartDate int64  `json:"startdate"`
	Marker    int    `json:"marker"`
}

// Teachers are the full names of the course contacts.
func (c CourseInfo) Teachers() []string {
	out := make([]string, 0, len(c.Contacts))
	for _, ct := range c.Contacts {
		if n := strings.TrimSpace(ct.FullName); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// CoursesByIDsReq reads courses by id (field ids: a comma-separated list,
// PARAM_SEQUENCE).
func CoursesByIDsReq(ids []int64) Req {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, itoa(id))
	}
	return Req{Function: FnCoursesByField, Params: url.Values{"field": {"ids"}, "value": {strings.Join(parts, ",")}}}
}

// CourseInfos decodes the courses of a CoursesByIDsReq by id; only the
// ids asked for are kept (an answer about another course is dropped).
func CourseInfos(r Res, asked []int64) (map[int64]CourseInfo, error) {
	var out struct {
		Courses []CourseInfo `json:"courses"`
	}
	if err := Decode(r, &out); err != nil {
		return nil, err
	}
	want := make(map[int64]bool, len(asked))
	for _, id := range asked {
		want[id] = true
	}
	m := make(map[int64]CourseInfo, len(out.Courses))
	for _, c := range out.Courses {
		if want[c.ID] {
			m[c.ID] = c
		}
	}
	return m, nil
}

// FnCategories reads course categories (course/externallib.php,
// get_categories, the same in 4.5 and 5.3): only those the user may see
// (core_course_category::can_view_category), each with its name and its
// path of ids from the top ("/1/5/12").
const FnCategories = "core_course_get_categories"

// CategoriesReq reads the categories of ids, without their
// subcategories (criteria key ids: a comma-separated list).
func CategoriesReq(ids []int64) Req {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, itoa(id))
	}
	return Req{Function: FnCategories, Params: url.Values{
		"criteria[0][key]": {"ids"}, "criteria[0][value]": {strings.Join(parts, ",")}, "addsubcategories": {"0"},
	}}
}

// Category is a course category; Path lists the ids from the top.
type Category struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Parents are the ids of the category's parents, from the top.
func (c Category) Parents() []int64 {
	var out []int64
	for p := range strings.SplitSeq(strings.Trim(c.Path, "/"), "/") {
		if id, err := strconv.ParseInt(p, 10, 64); err == nil && id > 0 && id != c.ID {
			out = append(out, id)
		}
	}
	return out
}

// Categories decodes the categories of a CategoriesReq by id; only the
// ids asked for are kept, with plain names.
func Categories(r Res, asked []int64) (map[int64]Category, error) {
	var out []Category
	if err := Decode(r, &out); err != nil {
		return nil, err
	}
	m := make(map[int64]Category, len(out))
	for _, c := range out {
		if slices.Contains(asked, c.ID) {
			plainNames(&c.Name)
			m[c.ID] = c
		}
	}
	return m, nil
}

// FnCourseBlocks reads a course's blocks (blocks/classes/external.php,
// get_course_blocks, the same in 4.5 and 5.3): the blocks of the course
// page the user sees, with their contents when asked.
const FnCourseBlocks = "core_block_get_course_blocks"

// CourseBlocksReq reads the blocks of a course with their contents.
func CourseBlocksReq(courseID int64) Req {
	return Req{Function: FnCourseBlocks, Params: url.Values{"courseid": {itoa(courseID)}, "returncontents": {"1"}}}
}

// Block is one block of a course page: its type (Name, "html" for a
// text block) and its contents as the page shows them.
type Block struct {
	Name     string `json:"name"`
	Contents struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Footer  string `json:"footer"`
	} `json:"contents"`
}

// Blocks decodes the blocks of a CourseBlocksReq.
func Blocks(r Res) ([]Block, error) {
	var out struct {
		Blocks []Block `json:"blocks"`
	}
	err := Decode(r, &out)
	return out.Blocks, err
}

// TrackedForum is a forum of mod_forum_get_forums_by_courses with the
// user's read tracking: IsTracked, and UnreadPosts only for a tracked
// forum (forum_tp_count_forum_unread_posts).
type TrackedForum struct {
	Forum
	IsTracked   Bool   `json:"istracked"`
	UnreadPosts *int64 `json:"unreadpostscount"`
}

// TrackedForums decodes the forums with their tracking.
func TrackedForums(r Res) ([]TrackedForum, error) {
	var out []TrackedForum
	err := Decode(r, &out)
	for i := range out {
		out[i].plain()
	}
	return out, err
}

// ForumNews is the type of a course's announcements forum.
const ForumNews = "news"

// TrackedDiscussion is a discussion of mod_forum_get_forum_discussions
// with its unread posts (numunread: 0 when the forum is not tracked for
// the user) and the user's star (Moodle lists pinned, then starred
// discussions first).
type TrackedDiscussion struct {
	Discussion
	NumUnread int64 `json:"numunread"`
	Starred   Bool  `json:"starred"`
}

// TrackedDiscussions decodes a page of discussions with their unread
// posts.
func TrackedDiscussions(r Res) ([]TrackedDiscussion, error) {
	var out struct {
		Discussions []TrackedDiscussion `json:"discussions"`
	}
	err := Decode(r, &out)
	for i := range out.Discussions {
		out.Discussions[i].plain()
	}
	return out.Discussions, err
}

// Notification is one of the user's popup notifications
// (message_popup_get_popup_notifications): Text is Moodle's formatted
// text (message_format_message_text), FullHTML the mail's HTML (which
// still holds the footer's preferences link), TimeRead nil while unread.
type Notification struct {
	ID             int64  `json:"id"`
	UserIDTo       int64  `json:"useridto"`
	Subject        string `json:"subject"`
	Text           string `json:"text"`
	FullHTML       string `json:"fullmessagehtml"`
	ContextURL     string `json:"contexturl"`
	ContextURLName string `json:"contexturlname"`
	TimeCreated    int64  `json:"timecreated"`
	TimeRead       *int64 `json:"timeread"`
	Component      string `json:"component"`
	EventType      string `json:"eventtype"`
}

// Notifications are a page of notifications and the user's unread count.
type Notifications struct {
	Notifications []Notification `json:"notifications"`
	UnreadCount   int64          `json:"unreadcount"`
}

// NotificationsReq reads a page of the user's own popup notifications,
// newest first. Moodle's get_popup_notifications only selects (it marks
// nothing read).
func NotificationsReq(userID int64, limit, offset int) Req {
	return Req{Function: FnNotifications, Params: url.Values{
		"useridto": {itoa(userID)}, "newestfirst": {"1"}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)},
	}}
}

// DecodeNotifications decodes the notifications; those addressed to
// another user than userID are dropped.
func DecodeNotifications(r Res, userID int64) (Notifications, error) {
	var out Notifications
	if err := Decode(r, &out); err != nil {
		return Notifications{}, err
	}
	own := out.Notifications[:0]
	for _, n := range out.Notifications {
		if n.UserIDTo == userID {
			own = append(own, n)
		}
	}
	out.Notifications = own
	return out, nil
}
