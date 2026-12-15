// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// failedReadCalls are the calls of the sweep: arguments that make each
// read and teach tool read every function it lists.
var failedReadCalls = map[string]string{
	tools.ToolOverview: `{"days":30,"detail":"full"}`, tools.ToolDue: `{"days":30,"detail":"full"}`,
	tools.ToolGradeSum: `{"courseId":12,"detail":"full"}`, tools.ToolAdmission: `{"detail":"full"}`,
	tools.ToolWhatsNew: `{"detail":"full"}`, tools.ToolMyCourses: `{"detail":"full"}`,
	tools.ToolCourseContents: `{"courseId":12,"detail":"full"}`, tools.ToolAssignments: `{"detail":"full"}`,
	tools.ToolCalendar: `{"detail":"full"}`, tools.ToolForums: `{"courseId":12,"forumId":32,"detail":"full"}`,
	tools.ToolForumPosts: `{"discussionId":101,"detail":"full"}`, tools.ToolParticipants: `{"courseId":12,"detail":"full"}`,
	tools.ToolQuizzes: `{"detail":"full"}`, tools.ToolResources: `{"detail":"full"}`, tools.ToolGroups: `{"detail":"full"}`,
	tools.ToolRecordings: `{"detail":"full"}`, tools.ToolGradingQ: `{"detail":"full"}`, tools.ToolNotifications: `{"detail":"full"}`,
	tools.ToolSubmissions: `{"courseId":14,"assignmentId":81,"detail":"full"}`,
	tools.ToolReadFile:    `{"courseId":12,"fileUrl":"/webservice/pluginfile.php/77/mod_resource/content/1/notes.md"}`,
	tools.ToolSearch:      `{"query":"exam","includeFiles":true,"detail":"full"}`,
}

// failedReadMarks are the ways an answer says that a read failed: the
// errors list, the incomplete flag, the parts left out of a course's
// contents, the note that times are not in the user's zone.
var failedReadMarks = []string{`"errors":`, `"incomplete":true`, `"leftOut":`, `"timezoneNote":`}

// When Moodle fails one function a tool reads (a proxy's error page in
// place of the answer), the tool either fails with a fixed text or
// answers what it could read, as its output schema says, and says what
// is missing. The page and the token never reach the answer. The sweep
// runs every read and teach tool with each of its functions failing in
// turn (a function the call does not reach is counted, not checked).
func TestEveryToolSurvivesEachFailedRead(t *testing.T) {
	t.Parallel()
	const page = "<html><body>upstream-page-must-not-leak</body></html>"
	probe := newEnv(t)
	outcomes := map[string]int{}
	for _, tl := range probe.reg.Tools() {
		if tl.Group != tools.GroupRead && tl.Group != tools.GroupTeach {
			continue
		}
		args, ok := failedReadCalls[tl.Name]
		if !ok {
			t.Errorf("%s: no sweep call", tl.Name)
			continue
		}
		for _, fn := range tl.Functions {
			if fn == moodle.SiteInfoFunction {
				continue
			}
			e := newEnv(t)
			seedSecondCourse(e.f)
			e.f.SeedTeacher()
			e.f.SeedNotes()
			e.f.Offer(moodle.BatchFunction, false)
			e.f.Lock(func() {
				e.f.Outage = &testmoodle.Outage{Status: 502, Body: page, Functions: []string{fn}}
			})
			a, err := e.reg.Call(t.Context(), e.sess, e.pol, tl.Name, json.RawMessage(args), tools.Confirm{})
			if err != nil {
				t.Errorf("%s with %s failing: %v", tl.Name, fn, err)
				continue
			}
			all := a.Err + string(a.Value)
			if strings.Contains(all, "upstream-page-must-not-leak") || strings.Contains(all, testmoodle.Token) {
				t.Errorf("%s with %s failing leaked the page or the token: %s", tl.Name, fn, all)
			}
			reached := e.f.Count(fn) > 0
			switch {
			case !reached:
				outcomes["not reached"]++
			case a.Err != "":
				outcomes["failed"]++
				if a.Value != nil {
					t.Errorf("%s with %s failing: an error and a value", tl.Name, fn)
				}
			default:
				outcomes["answered"]++
				e.conforms(tl.Name, args)
				if !slices.ContainsFunc(failedReadMarks, func(m string) bool { return strings.Contains(string(a.Value), m) }) {
					t.Errorf("%s with %s failing answered as if all was read: %s", tl.Name, fn, a.Value)
				}
			}
		}
	}
	keys := make([]string, 0, len(outcomes))
	for k := range outcomes {
		keys = append(keys, fmt.Sprintf("%s %d", k, outcomes[k]))
	}
	sort.Strings(keys)
	t.Log(strings.Join(keys, ", "))
	if outcomes["failed"] == 0 || outcomes["answered"] == 0 {
		t.Errorf("the sweep did not reach both outcomes: %v", outcomes)
	}
}
