// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"net/url"
	"testing"
)

func TestCheckAnswer(t *testing.T) {
	t.Parallel()
	const user = 42
	contents := ContentsReq(12, 504)
	byInstance := ModuleByInstanceReq("assign", 61)
	for _, c := range []struct {
		name string
		req  Req
		raw  string
		want verdict
	}{
		{"empty", SubmissionStatusReq(61), ``, unchecked},
		{"null", SubmissionStatusReq(61), `null`, unchecked},
		{"broken", SubmissionStatusReq(61), `{`, unchecked},
		{"unknown function", Req{Function: "core_x_y"}, `{"a":1}`, unchecked},
		{"status no ids", SubmissionStatusReq(61), `{"lastattempt":{"gradingstatus":"notgraded"},"warnings":[]}`, unchecked},
		{"status own", SubmissionStatusReq(61), `{"lastattempt":{"submission":{"assignment":61,"userid":42}}}`, matched},
		{"status as strings", SubmissionStatusReq(61), `{"lastattempt":{"submission":{"assignment":"61","userid":"42"}}}`, matched},
		{"status other assignment", SubmissionStatusReq(61), `{"lastattempt":{"submission":{"assignment":62,"userid":42}}}`, mismatched},
		{"status other team", SubmissionStatusReq(61), `{"lastattempt":{"teamsubmission":{"assignment":62,"userid":0}}}`, mismatched},
		{"status other grade", SubmissionStatusReq(61), `{"feedback":{"grade":{"assignment":70,"userid":42}}}`, mismatched},
		{"status other user", SubmissionStatusReq(61), `{"feedback":{"grade":{"assignment":61,"userid":7}}}`, mismatched},
		{"status is a best grade", SubmissionStatusReq(61), `{"hasgrade":false,"warnings":[]}`, mismatched},
		{"status is a list", SubmissionStatusReq(61), `[]`, mismatched},
		{"grade items own", GradeItemsReq(12, user), `{"usergrades":[{"courseid":12,"userid":42,"gradeitems":[]}]}`, matched},
		{"grade items other course", GradeItemsReq(12, user), `{"usergrades":[{"courseid":13,"userid":42}]}`, mismatched},
		{"grade items no key", GradeItemsReq(12, user), `{"warnings":[]}`, mismatched},
		{"grade items a list", GradeItemsReq(12, user), `[]`, mismatched},
		{"best grade", QuizBestGradeReq(71), `{"hasgrade":true,"grade":7.5}`, unchecked},
		{"best grade is recordings", QuizBestGradeReq(71), `{"status":true,"tabledata":{}}`, mismatched},
		{"course module", CourseModuleReq(504), `{"cm":{"id":504}}`, matched},
		{"course module other", CourseModuleReq(504), `{"cm":{"id":505}}`, mismatched},
		{"by instance", byInstance, `{"cm":{"instance":61,"modname":"assign"}}`, matched},
		{"by instance other type", byInstance, `{"cm":{"instance":61,"modname":"quiz"}}`, mismatched},
		{"one module", contents, `[{"modules":[{"id":504}]}]`, matched},
		{"one module other", contents, `[{"modules":[{"id":999}]}]`, mismatched},
		{"contents", ContentsReq(12, 0), `[{"modules":[{"id":999}]}]`, unchecked},
		{"contents an object", ContentsReq(12, 0), `{"cm":{}}`, mismatched},
		{"assignments", AssignmentsReq([]int64{12, 13}), `{"courses":[{"id":13,"assignments":[{"id":63,"course":13}]}]}`, matched},
		{"assignments other course", AssignmentsReq([]int64{12}), `{"courses":[{"id":13,"assignments":[]}]}`, mismatched},
		{"assignment under another course", AssignmentsReq([]int64{12, 13}), `{"courses":[{"id":12,"assignments":[{"id":63,"course":13}]}]}`, mismatched},
		{"forums", ForumsReq([]int64{12}), `[{"id":31,"course":12}]`, matched},
		{"forums other course", ForumsReq([]int64{12}), `[{"id":33,"course":13}]`, mismatched},
		{"quizzes", ByCoursesReq(FnQuizzes, []int64{12}), `{"quizzes":[{"id":71,"course":12}]}`, matched},
		{"pages other course", ByCoursesReq(FnPages, []int64{12}), `{"pages":[{"id":1,"course":13}]}`, mismatched},
		{"attempts", QuizAttemptsReq(FnQuizAttempts, 71), `{"attempts":[{"quiz":71,"userid":42}]}`, matched},
		{"attempts other quiz", QuizAttemptsReq(FnQuizAttempts, 71), `{"attempts":[{"quiz":72,"userid":42}]}`, mismatched},
		{"posts", PostsReq(101), `{"posts":[{"id":1,"discussionid":101}]}`, matched},
		{"posts other discussion", PostsReq(101), `{"posts":[{"id":1,"discussionid":202}]}`, mismatched},
		{"groups", UserGroupsReq(12, user), `{"groups":[{"id":3,"courseid":12}]}`, matched},
		{"groups other course", UserGroupsReq(12, user), `{"groups":[{"id":3,"courseid":13}]}`, mismatched},
		{"groups without course", UserGroupsReq(12, user), `{"groups":[{"id":3}]}`, unchecked},
		{"recordings", RecordingsReq(91), `{"status":true}`, unchecked},
		{"id not a number", CourseModuleReq(504), `{"cm":{"id":"x"}}`, unchecked},
		{"id a float", CourseModuleReq(504), `{"cm":{"id":504.0}}`, matched},
		{"id a fraction", CourseModuleReq(504), `{"cm":{"id":504.5}}`, unchecked},
	} {
		if got := checkAnswer(c.req, json.RawMessage(c.raw), user); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestOptionValueAndIDSet(t *testing.T) {
	t.Parallel()
	p := url.Values{"options[0][name]": {"excludecontents"}, "options[0][value]": {"1"},
		"options[1][name]": {"cmid"}, "options[1][value]": {"504"}}
	if got := optionValue(p, "cmid"); got != 504 {
		t.Errorf("cmid option: %d", got)
	}
	if got := optionValue(p, "modname"); got != 0 {
		t.Errorf("absent option: %d", got)
	}
	in := idSet(url.Values{"courseids[0]": {"12"}, "courseids[1]": {"x"}, "courseids[2]": {"13"}}, "courseids")
	if !in[12] || !in[13] || len(in) != 2 {
		t.Errorf("ids skip a broken one: %v", in)
	}
}

// An assignment is filed under the course Moodle lists it under.
func TestAssignmentsByCourseKeepsTheCourse(t *testing.T) {
	t.Parallel()
	r := Res{Function: FnAssignments, Raw: json.RawMessage(`{"courses":[{"id":12,"assignments":[{"id":61},{"id":62,"course":12},{"id":63,"course":13}]}]}`)}
	m, err := AssignmentsByCourse(r)
	if err != nil || len(m[12]) != 2 || m[12][0].Course != 12 || len(m[13]) != 0 {
		t.Errorf("%+v %v", m, err)
	}
}
