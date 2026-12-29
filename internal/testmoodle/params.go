// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// signatures are the parameters of each function the fake answers, as
// Moodle 4.5 declares them (read in its source, tag v4.5.17; since53
// adds what 5.3 declares on top): "name", "list[]", "list[][field]" or
// "struct[field]", then a type and "!" for a required one
// (VALUE_REQUIRED; "list[][field]!" is required in every element of the
// list, "struct[field]!" whenever the structure is sent). The types:
// ":int" (PARAM_INT), ":bool" (PARAM_BOOL: "0" or "1" only, as
// external_api::validate_parameters takes it), ":alpha" (PARAM_ALPHA:
// letters only), ":alphanum" (PARAM_ALPHANUM: letters and digits) and
// ":alphanumext" (PARAM_ALPHANUMEXT: also "_" and "-"); other types are
// not checked. Moodle refuses a call with an unknown or a missing
// required parameter, or a value its type cleans to something else, with
// an invalid_parameter_exception, and so does the fake. A function
// without an entry (Extra) is not checked.
var signatures = map[string][]string{
	"core_webservice_get_site_info":             {"serviceshortnames[]"},
	"core_enrol_get_users_courses":              {"userid:int!", "returnusercount:bool"}, //nolint:misspell // British on purpose: Moodle function name
	"core_course_get_contents":                  {"courseid:int!", "options[][name]:alphanum!", "options[][value]!"},
	"core_course_get_course_module":             {"cmid:int!"},
	"core_course_get_course_module_by_instance": {"module!", "instance:int!"},
	"mod_assign_get_assignments":                {"courseids[]:int", "capabilities[]", "includenotenrolledcourses:bool"},
	"mod_assign_get_submission_status":          {"assignid:int!", "userid:int", "groupid:int"},
	"gradereport_user_get_grade_items":          {"courseid:int!", "userid:int", "groupid:int"},
	"gradereport_overview_get_course_grades":    {"userid:int"},
	"core_calendar_get_calendar_events": {"events[eventids][]:int", "events[courseids][]:int", "events[groupids][]:int",
		"events[categoryids][]:int", "options[userevents]:bool", "options[siteevents]:bool", "options[timestart]:int", "options[timeend]:int",
		"options[ignorehidden]:bool"},
	"core_calendar_get_action_events_by_timesort": {"timesortfrom:int", "timesortto:int", "aftereventid:int", "limitnum:int",
		"limittononsuspendedevents:bool", "userid:int", "searchvalue"},
	"mod_forum_get_forums_by_courses":                     {"courseids[]:int"},
	"mod_forum_get_forum_discussions":                     {"forumid:int!", "sortorder:int", "page:int", "perpage:int", "groupid:int"},
	"mod_forum_get_discussion_posts":                      {"discussionid:int!", "sortby:alpha", "sortdirection:alpha", "includeinlineattachments:bool"},
	"core_enrol_get_enrolled_users":                       {"courseid:int!", "options[][name]:alphanumext!", "options[][value]!"}, //nolint:misspell // British on purpose: Moodle function name
	"mod_quiz_get_quizzes_by_courses":                     {"courseids[]:int"},
	"mod_quiz_get_user_best_grade":                        {"quizid:int!", "userid:int"},
	"mod_page_get_pages_by_courses":                       {"courseids[]:int"},
	"mod_resource_get_resources_by_courses":               {"courseids[]:int"},
	"mod_url_get_urls_by_courses":                         {"courseids[]:int"},
	"mod_folder_get_folders_by_courses":                   {"courseids[]:int"},
	"core_group_get_course_user_groups":                   {"courseid:int", "userid:int", "groupingid:int"},
	"mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses": {"courseids[]:int"},
	"mod_bigbluebuttonbn_get_recordings":                  {"bigbluebuttonbnid:int!", "tools", "groupid:int"},
	"core_completion_get_activities_completion_status":    {"courseid:int!", "userid:int!"},
	"core_message_get_messages": {"useridto:int!", "useridfrom:int", "type:alpha", "read:int", "newestfirst:bool", "limitfrom:int",
		"limitnum:int"},
	"core_user_get_users_by_field":                               {"field:alpha!", "values[]!"},
	"tool_mobile_get_config":                                     {"section:alphanumext"},
	"core_completion_update_activity_completion_status_manually": {"cmid:int!", "completed:bool!"},
	"mod_assign_save_submission": {"assignmentid:int!", "plugindata!", "plugindata[onlinetext_editor][text]!",
		"plugindata[onlinetext_editor][format]:int!", "plugindata[onlinetext_editor][itemid]:int!", "plugindata[files_filemanager]:int"},
	"mod_assign_submit_for_grading": {"assignmentid:int!", "acceptsubmissionstatement:bool!"},
	"mod_forum_add_discussion_post": {"postid:int!", "subject!", "message!", "messageformat:int", "options[][name]:alphanum!",
		"options[][value]!"},
	"mod_forum_add_discussion":                    {"forumid:int!", "subject!", "message!", "groupid:int", "options[][name]:alphanum!", "options[][value]!"},
	"core_course_get_updates_since":               {"courseid:int!", "since:int!", "filter[]"},
	"mod_quiz_get_user_quiz_attempts":             {"quizid:int!", "userid:int", "status:alpha", "includepreviews:bool"},
	"mod_choice_get_choices_by_courses":           {"courseids[]:int"},
	"mod_choice_get_choice_options":               {"choiceid:int!"},
	"mod_choice_submit_choice_response":           {"choiceid:int!", "responses[]:int!"},
	"mod_choicegroup_get_choicegroup_options":     {"choicegroupid:int!", "userid:int!"},
	"mod_choicegroup_submit_choicegroup_response": {"choicegroupid:int!", "data[][name]:raw!", "data[][value]:raw!"},
	"mod_glossary_get_entries_by_letter":          {"id:int!", "letter:alpha!", "from:int", "limit:int", "options[includenotapproved]:bool"},
	"mod_wiki_get_subwikis":                       {"wikiid:int!"},
	"mod_wiki_get_subwiki_pages":                  {"wikiid:int!", "groupid:int", "userid:int", "options[sortby]:alpha", "options[sortdirection]:alpha", "options[includecontent]:int"},
	"mod_quiz_get_attempt_review":                 {"attemptid:int!", "page:int"},
	"mod_quiz_get_user_attempts":                  {"quizid:int!", "userid:int", "status:alpha", "includepreviews:bool"},
	"mod_assign_list_participants": {"assignid:int!", "groupid:int!", "filter!", "skip:int", "limit:int", "onlyids:bool",
		"includeenrolments:bool", "tablesort:bool"},
	"core_user_get_course_user_profiles":     {"userlist[]!", "userlist[][userid]:int!", "userlist[][courseid]:int!"},
	"core_group_get_activity_allowed_groups": {"cmid:int!", "userid:int"},
	"tool_mobile_call_external_functions": {"requests[]!", "requests[][function]:alphanumext!", "requests[][arguments]",
		"requests[][settingraw]:bool", "requests[][settingfilter]:bool", "requests[][settingfileurl]:bool", "requests[][settinglang]"},
}

// HasSignature tells whether the fake checks the parameters of fn (it
// has fn's signature).
func HasSignature(fn string) bool {
	_, ok := signatures[fn]
	return ok
}

// since53 are the parameters 5.3 declares beyond 4.5's (tag v5.3.2).
var since53 = map[string][]string{
	"mod_assign_list_participants": {"marking:bool"},
}

// signatureOf is fn's signature on a line.
func signatureOf(line Line, fn string) ([]string, bool) {
	sig, ok := signatures[fn]
	if line.Name != Line45.Name {
		sig = append(slices.Clone(sig), since53[fn]...)
	}
	return sig, ok
}

// param is one entry of a signature.
type param struct {
	key      string // normalized: list indexes as "[]"
	kind     string // "int", "bool", "alpha", "alphanum", "alphanumext" or "" (not checked)
	required bool
}

func parseSignature(entries []string) []param {
	out := make([]param, 0, len(entries))
	for _, e := range entries {
		p := param{}
		e, p.required = strings.CutSuffix(e, "!")
		if i := strings.LastIndexByte(e, ':'); i >= 0 {
			e, p.kind = e[:i], e[i+1:]
		}
		p.key = e
		out = append(out, p)
	}
	return out
}

var (
	reAlpha       = regexp.MustCompile(`^[A-Za-z]*$`)
	reAlphanum    = regexp.MustCompile(`^[A-Za-z0-9]*$`)
	reAlphanumext = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)
)

// valid tells whether Moodle's validate_param takes v for the kind: the
// value its type cleans it to is the value sent.
func (p param) valid(v string) bool {
	switch p.kind {
	case "int":
		_, err := strconv.ParseInt(v, 10, 64)
		return err == nil
	case "bool":
		return v == "0" || v == "1"
	case "alpha":
		return reAlpha.MatchString(v)
	case "alphanum":
		return reAlphanum.MatchString(v)
	case "alphanumext":
		return reAlphanumext.MatchString(v)
	}
	return true
}

var reIndex = regexp.MustCompile(`\[\d+\]`)

// normalize writes the list indexes of a form key as "[]".
func normalize(k string) string { return reIndex.ReplaceAllString(k, "[]") }

// checkParams tells why Moodle would refuse the parameters of fn ("" when
// it would take them): Moodle's validate_parameters, which refuses
// unknown keys, missing required ones and values of the wrong type.
func checkParams(line Line, fn string, form map[string][]string) string {
	sig, ok := signatureOf(line, fn)
	if !ok {
		return ""
	}
	params := parseSignature(sig)
	known := map[string]param{}
	for _, p := range params {
		known[p.key] = p
	}
	keys := make([]string, 0, len(form))
	for k := range form {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var unexpected []string
	for _, k := range keys {
		p, ok := known[normalize(k)]
		if !ok {
			// A structure (plugindata) takes its fields; anything else
			// under a known leaf is unknown.
			unexpected = append(unexpected, k)
			continue
		}
		for _, v := range form[k] {
			if !p.valid(v) {
				return "Invalid external api parameter: the value of " + k + ", the server was expecting \"" + p.kind + "\" type"
			}
		}
	}
	if len(unexpected) > 0 {
		return "Unexpected keys (" + strings.Join(unexpected, ", ") + ") detected in parameter array."
	}
	for _, p := range params {
		if !p.required {
			continue
		}
		if msg := missingRequired(p.key, keys); msg != "" {
			return msg
		}
	}
	return ""
}

// missingRequired checks one required entry against the keys sent.
func missingRequired(key string, keys []string) string {
	last := strings.LastIndex(key, "[]")
	if parent, _, isField := cutLast(key); isField && last < 0 && !anyUnder(keys, parent) {
		// A field of a structure that was not sent (Moodle checks the
		// fields of an optional structure only when it is there).
		return ""
	}
	if last < 0 || last+2 == len(key) {
		// A top-level parameter (or a whole list or structure): some key
		// must be it or lie under it.
		for _, k := range keys {
			n := normalize(k)
			if n == key || strings.HasPrefix(n, key+"[") || (strings.HasSuffix(key, "[]") && strings.HasPrefix(n, key)) {
				return ""
			}
		}
		return "Missing required key in single structure: " + key
	}
	// A field of each element of a list.
	prefix, field := key[:last+2], key[last+2:]
	re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(prefix), `\[\]`, `\[\d+\]`))
	sent := map[string]bool{}
	for _, k := range keys {
		sent[k] = true
	}
	for _, k := range keys {
		el := re.FindString(k)
		if el != "" && !sent[el+field] && !anyUnder(keys, el+field) {
			return "Missing required key in single structure: " + strings.TrimPrefix(field, "[")[:len(field)-2]
		}
	}
	return ""
}

// cutLast splits "a[b][c]" into its structure "a[b]" and field "c".
func cutLast(key string) (parent, field string, ok bool) {
	i := strings.LastIndex(key, "[")
	if i <= 0 || !strings.HasSuffix(key, "]") {
		return "", "", false
	}
	return key[:i], key[i+1 : len(key)-1], true
}

func anyUnder(keys []string, prefix string) bool {
	for _, k := range keys {
		if strings.HasPrefix(k, prefix+"[") {
			return true
		}
	}
	return false
}
