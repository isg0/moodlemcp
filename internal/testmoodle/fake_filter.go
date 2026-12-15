// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import (
	"cmp"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// The functions of the course filters (semester, teacher), the section
// dates and the notifications, as Moodle 4.5 and 5.3 declare them (the
// same in both lines; source at v4.5.17 and v5.3.2):
// core_course_get_courses_by_field (course/externallib.php) and
// message_popup_get_popup_notifications
// (message/output/popup/externallib.php and classes/api.php).
const (
	fnCoursesByField = "core_course_get_courses_by_field"
	fnNotifications  = "message_popup_get_popup_notifications"
	fnCategories     = "core_course_get_categories"
	fnCourseBlocks   = "core_block_get_course_blocks"
)

// FilterData is the data of these functions.
type FilterData struct {
	// Contacts are the full names of each course's contacts (Moodle's
	// course contacts: the teachers by default), by course id.
	Contacts map[int64][]string
	// CategoryNames name the course categories by id; CategoryParents
	// gives a category's parent (none: a top category).
	CategoryNames   map[int64]string
	CategoryParents map[int64]int64
	// CustomFields are each course's custom fields as
	// export_instance_data gives them (name, shortname, type, valueraw,
	// value), by course id.
	CustomFields map[int64][]map[string]any
	// Notifications are the user's popup notifications (id, subject,
	// smallmessage, fullmessage, fullmessagehtml, contexturl,
	// contexturlname, timecreated, timeread, component, eventtype,
	// useridfrom); NotificationsOff is the user's emailstop: Moodle then
	// answers none.
	Notifications    []map[string]any
	NotificationsOff bool
}

func init() {
	signatures[fnCoursesByField] = []string{"field:alpha", "value"}
	signatures[fnNotifications] = []string{"useridto:int!", "newestfirst:bool", "limit:int", "offset:int"}
	signatures[fnCategories] = []string{"criteria[][key]:alpha!", "criteria[][value]!", "addsubcategories:bool"}
	featureAnswers[fnCoursesByField] = (*Fake).coursesByField
	featureAnswers[fnCategories] = (*Fake).categories
	signatures[fnCourseBlocks] = []string{"courseid:int!", "returncontents:bool"}
	featureAnswers[fnCourseBlocks] = (*Fake).courseBlocks
	featureAnswers[fnNotifications] = (*Fake).popupNotifications
	featureSeeds = append(featureSeeds, (*Fake).seedFilter)
}

func (f *Fake) seedFilter() {
	f.Filter = FilterData{
		Contacts:      map[int64][]string{CourseAlgo: {"Prof. Dr. Ada Müller"}, CourseDB: {"Edgar Codd", "Grace Hopper"}},
		CategoryNames: map[int64]string{5: "Informatik", 1: "Archiv"},
		Notifications: []map[string]any{
			{"id": 701, "useridfrom": 7, "subject": "New grade: Sheet 1", "smallmessage": "Your grade for Sheet 1 is 8/10.",
				"fullmessage": "Your grade for Sheet 1 is 8/10.", "fullmessagehtml": "<p>Your grade for <b>Sheet 1</b> is 8/10.</p>",
				"fullmessageformat": 1, "contexturl": "https://moodle.invalid/mod/assign/view.php?id=301", "contexturlname": "Sheet 1",
				"timecreated": Now - 3600, "timeread": nil, "component": "mod_assign", "eventtype": "assign_notification"},
			{"id": 702, "useridfrom": 8, "subject": "Forum post in Announcements", "smallmessage": "",
				"fullmessage": "Exam on 3 February.", "fullmessagehtml": "", "fullmessageformat": 0,
				"contexturl": "https://moodle.invalid/mod/forum/discuss.php?d=101", "contexturlname": "Exam date",
				"timecreated": Now - 3*day, "timeread": Now - 2*day, "component": "mod_forum", "eventtype": "posts"},
		},
	}
}

// coursesByField answers core_course_get_courses_by_field for the field
// ids (and id), as get_course_public_information and the course fields
// for a user who may enter the course make it; a course the user is not
// in gets a warning (util::validate_courses).
func (f *Fake) coursesByField(form url.Values) any {
	var ids []string
	switch form.Get("field") {
	case "id", "ids":
		ids = strings.Split(form.Get("value"), ",")
	case "", "shortname", "idnumber", "category", "sectionid":
		return map[string]any{"courses": []any{}, "warnings": []any{}}
	default:
		return map[string]any{"exception": "invalid_parameter_exception", "errorcode": "invalidparameter",
			"message": "Invalid parameter value detected (Invalid field name)"}
	}
	courses, warnings := []map[string]any{}, []map[string]any{}
	for _, raw := range ids {
		id, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		i := slices.IndexFunc(f.Courses, func(c map[string]any) bool { return toInt(c["id"]) == id })
		if i < 0 {
			warnings = append(warnings, map[string]any{"item": "course", "itemid": id, "warningcode": "1",
				"message": "No access rights in course context"})
			continue
		}
		c := f.Courses[i]
		contacts := []map[string]any{}
		for n, name := range f.Filter.Contacts[id] {
			role := map[string]any{"id": 3, "name": "Teacher"}
			contacts = append(contacts, map[string]any{"id": 900 + n, "fullname": name, "roles": []any{role}, "role": role,
				"rolename": "Teacher"})
		}
		course := map[string]any{
			"id": id, "fullname": c["fullname"], "displayname": c["fullname"], "shortname": c["shortname"],
			"categoryid": c["category"], "categoryname": f.Filter.CategoryNames[toInt(c["category"])],
			"summary": cmp.Or(c["summary"], any("")), "summaryformat": 1, "summaryfiles": []any{}, "overviewfiles": []any{},
			"contacts": contacts, "enrollmentmethods": []any{"manual"}, "sortorder": 10000 + id,
			"showactivitydates": true, "showcompletionconditions": true, "courseimage": "data:image/svg+xml;base64,AA==",
			"format": cmp.Or(c["format"], any("topics")), "showgrades": true, "newsitems": 5,
			"startdate": c["startdate"], "enddate": c["enddate"], "maxbytes": 0, "showreports": 0, "visible": visible(c),
			"groupmode": 0, "groupmodeforce": 0, "defaultgroupingid": 0, "enablecompletion": 1, "completionnotify": 0,
			"lang": "", "theme": "", "marker": cmp.Or(c["marker"], any(0)), "filters": []any{},
			"courseformatoptions": []any{map[string]any{"name": "hiddensections", "value": 1}},
		}
		if cf := f.Filter.CustomFields[id]; cf != nil {
			course["customfields"] = cf
		}
		for _, k := range []string{"startdate", "enddate"} {
			if course[k] == nil {
				course[k] = 0
			}
		}
		courses = append(courses, course)
	}
	return map[string]any{"courses": courses, "warnings": warnings}
}

// categories answers core_course_get_categories for the criterion ids
// (course/externallib.php, 4.5 and 5.3 alike): the categories asked for
// that exist, sorted by path, each with its name and path of ids; with
// addsubcategories (the default) their subcategories too.
func (f *Fake) categories(form url.Values) any {
	var ids []int64
	for i := 0; form.Has("criteria[" + strconv.Itoa(i) + "][key]"); i++ {
		k := "criteria[" + strconv.Itoa(i) + "]"
		if form.Get(k+"[key]") != "ids" {
			return map[string]any{"exception": "invalid_parameter_exception", "errorcode": "invalidparameter",
				"message": "Invalid parameter value detected (the fake knows the key ids only)"}
		}
		for _, raw := range strings.Split(form.Get(k+"[value]"), ",") {
			if id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
				ids = append(ids, id)
			}
		}
	}
	path := func(id int64) string {
		p := ""
		for at, n := id, 0; at != 0 && n < 10; at, n = f.Filter.CategoryParents[at], n+1 {
			p = "/" + strconv.FormatInt(at, 10) + p
		}
		return p
	}
	want := map[int64]bool{}
	for _, id := range ids {
		if _, ok := f.Filter.CategoryNames[id]; ok {
			want[id] = true
		}
	}
	if form.Get("addsubcategories") != "0" {
		for id := range f.Filter.CategoryNames {
			for _, top := range ids {
				if id != top && strings.Contains(path(id)+"/", "/"+strconv.FormatInt(top, 10)+"/") {
					want[id] = true
				}
			}
		}
	}
	out := []map[string]any{}
	for _, id := range slices.Sorted(maps.Keys(want)) {
		out = append(out, map[string]any{"id": id, "name": f.Filter.CategoryNames[id], "idnumber": "", "description": "",
			"descriptionformat": 1, "parent": f.Filter.CategoryParents[id], "sortorder": 10000 + id, "coursecount": 1,
			"depth": strings.Count(path(id), "/"), "path": path(id)})
	}
	slices.SortStableFunc(out, func(a, b map[string]any) int { return cmp.Compare(a["path"].(string), b["path"].(string)) })
	return out
}

// courseBlocks answers core_block_get_course_blocks
// (blocks/classes/external.php, 4.5 and 5.3 alike): the course's blocks
// (Blocks), their contents only with returncontents; a course the user
// is not in is refused as validate_context refuses it.
func (f *Fake) courseBlocks(form url.Values) any {
	id, _ := strconv.ParseInt(form.Get("courseid"), 10, 64)
	if !slices.ContainsFunc(f.Courses, func(c map[string]any) bool { return toInt(c["id"]) == id }) {
		return map[string]any{"exception": "require_login_exception", "errorcode": "requireloginerror",
			"message": "Course or activity not accessible. (Not enrolled)"}
	}
	blocks := []map[string]any{}
	for _, b := range f.Blocks[id] {
		b = maps.Clone(b)
		if form.Get("returncontents") != "1" {
			delete(b, "contents")
		}
		blocks = append(blocks, b)
	}
	return map[string]any{"blocks": blocks, "warnings": []any{}}
}

// popupNotifications answers message_popup_get_popup_notifications as
// Moodle does: only the user's own (useridto 0 or the user; anyone else
// is refused without moodle/site:readallmessages), none when the user
// turned notifications off, sorted by time created, limit and offset as
// SQL limits (limit 0: all), each exported as popup_notification does,
// and the unread count. Reading marks nothing read.
func (f *Fake) popupNotifications(form url.Values) any {
	to, _ := strconv.ParseInt(form.Get("useridto"), 10, 64)
	if to != 0 && to != UserID {
		return map[string]any{"exception": "moodle_exception", "errorcode": "accessdenied", "message": "Access denied"}
	}
	rows := []map[string]any{}
	if !f.Filter.NotificationsOff {
		rows = slices.Clone(f.Filter.Notifications)
	}
	newest := form.Get("newestfirst") != "0"
	slices.SortStableFunc(rows, func(a, b map[string]any) int {
		if newest {
			return cmp.Compare(toInt(b["timecreated"]), toInt(a["timecreated"]))
		}
		return cmp.Compare(toInt(a["timecreated"]), toInt(b["timecreated"]))
	})
	unread := 0
	for _, n := range f.Filter.Notifications {
		if n["timeread"] == nil {
			unread++
		}
	}
	offset, _ := strconv.Atoi(form.Get("offset"))
	limit, _ := strconv.Atoi(form.Get("limit"))
	rows = page(rows, offset, limit)
	out := make([]map[string]any, 0, len(rows))
	for _, n := range rows {
		n = maps.Clone(n)
		n["useridto"] = UserID
		n["read"] = n["timeread"] != nil
		n["deleted"] = false
		n["shortenedsubject"] = n["subject"]
		n["timecreatedpretty"] = "1 hour ago"
		n["iconurl"] = "https://moodle.invalid/theme/image.php/boost/core/1/i/marker"
		n["text"] = messageText(n)
		out = append(out, n)
	}
	return map[string]any{"notifications": out, "unreadcount": unread}
}

// messageText is message_format_message_text's choice of text: the short
// message, else the HTML or the plain message by the message's format.
func messageText(n map[string]any) any {
	str := func(k string) string { s, _ := n[k].(string); return s }
	switch {
	case str("smallmessage") != "":
		return str("smallmessage")
	case toInt(n["fullmessageformat"]) == 1 && str("fullmessagehtml") != "":
		return str("fullmessagehtml")
	case str("fullmessage") != "":
		return str("fullmessage")
	}
	return str("fullmessagehtml")
}
