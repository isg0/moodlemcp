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
	tools.ToolChoices:    `{"detail":"full"}`,
	tools.ToolEntries:    `{"cmid":531,"detail":"full"}`,
	tools.ToolQuizReview: `{"quizId":71,"detail":"full"}`,
	tools.ToolQuizzes:    `{"detail":"full"}`, tools.ToolResources: `{"detail":"full"}`, tools.ToolGroups: `{"detail":"full"}`,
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
			e.f.SeedChoices()
			e.f.SeedBooks()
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

// When Moodle refuses the token in the middle of a call (the user reset
// the key while the call ran), the call fails with the token text: no
// answer is built from the reads before the refusal as if it were all
// (the download answers incomplete, names the refusal and fetches
// nothing). The sweep runs every read and teach tool, the
// download and the graph sync with the refusal in their first batch,
// then their second, and so on until the tool sends no further batch.
func TestEveryToolFailsOnATokenRefusedMidCall(t *testing.T) {
	t.Parallel()
	probe := newEnv(t)
	refused := 0
	for _, tl := range probe.reg.Tools() {
		if tl.Group != tools.GroupRead && tl.Group != tools.GroupTeach {
			continue
		}
		refused += tokenRefusals(t, tl.Name, failedReadCalls[tl.Name], func() *env {
			e := newEnv(t)
			seedSecondCourse(e.f)
			e.f.SeedTeacher()
			e.f.SeedNotes()
			e.f.SeedChoices()
			e.f.SeedBooks()
			return e
		})
	}
	refused += tokenRefusals(t, tools.ToolDownload, `{"courseId":13,"due":"week"}`, func() *env {
		e, _ := dlEnv(t, tools.Options{})
		return e
	})
	refused += tokenRefusals(t, tools.ToolGraphSync, `{"term":"all"}`, func() *env {
		e, _ := graphEnv(t, testmoodle.DefaultLine())
		return e
	})
	if refused == 0 {
		t.Error("no call met a refused token")
	}
}

// tokenRefusals runs one call in fresh fakes (mk) with Moodle refusing
// the token in the call's first batch, its second, and so on, and checks
// each fails with the token text, or answers incomplete with the refusal
// among its errors; it answers how many batches it tried.
func tokenRefusals(t *testing.T, name, args string, mk func() *env) int {
	t.Helper()
	exc, _ := json.Marshal(map[string]any{"exception": "moodle_exception", "errorcode": "invalidtoken",
		"message": "Invalid token - token not found"})
	for at := 0; ; at++ {
		e := mk()
		hit := false
		e.f.Lock(func() {
			e.f.Reorder = func(r []map[string]any) []map[string]any {
				// Two canaries open a batch: the refusal takes the place
				// of its first request, and Moodle stops there.
				if e.f.Reordered != at || len(r) < 3 {
					return r
				}
				hit = true
				return append(r[:2], map[string]any{"error": true, "exception": string(exc)})
			}
		})
		a := e.call(name, args, tools.Confirm{})
		var done bool
		e.f.Lock(func() { done = !hit })
		if done {
			return at
		}
		failed := strings.Contains(a.Err, "refused the token") && a.Value == nil
		partial := a.Err == "" && strings.Contains(string(a.Value), `"incomplete":true`) &&
			strings.Contains(string(a.Value), "refused the token") && strings.Contains(string(a.Value), `"files":[]`)
		if !failed && !partial {
			t.Errorf("%s with the token refused in batch %d: %q %s", name, at+1, a.Err, a.Value)
		}
	}
}
