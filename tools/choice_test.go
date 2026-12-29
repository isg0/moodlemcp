// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

func choiceEnv(t *testing.T) *env {
	t.Helper()
	e := writeEnv(t)
	e.f.SeedChoices()
	return e
}

// change edits one of the seeded choices.
func (e *env) change(cmid int64, edit func(ch *testmoodle.ChoiceData)) {
	e.f.Lock(func() { edit(e.f.Choices[cmid]) })
}

// mine are the option ids the fake holds for the user.
func (e *env) mine(cmid int64) string {
	ids := []int64{}
	e.f.Lock(func() {
		for _, o := range e.f.Choices[cmid].Options {
			if o.Mine {
				ids = append(ids, o.ID)
			}
		}
	})
	return fmt.Sprint(ids)
}

func choose(cmid int64, ids string) string {
	return fmt.Sprintf(`{"cmid":%d,"optionIds":[%s]}`, cmid, ids)
}

func TestChoices(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	e.conforms(tools.ToolChoices, `{"detail":"full"}`)
	cs := items(e.ok(tools.ToolChoices, `{}`), "choices")
	if len(cs) != 2 {
		t.Fatalf("choices: %v", cs)
	}
	topic, group := cs[0], cs[1]
	if topic["kind"] != "choice" || topic["state"] != "open" || topic["canChange"] != true || topic["severalAllowed"] != false ||
		topic["answered"] != false || topic["closes"] == nil || topic["opens"] != nil || topic["intro"] != nil {
		t.Errorf("choice: %v", topic)
	}
	if o := items(topic, "options"); len(o) != 3 || o[0]["free"] != 0.0 || o[1]["free"] != 1.0 || o[1]["places"] != 2.0 || o[2]["taken"] != 0.0 {
		t.Errorf("options: %v", o)
	}
	if group["kind"] != "group_choice" || group["answered"] != true || group["canChange"] != nil || group["severalAllowed"] != nil {
		t.Errorf("group choice: %v", group)
	}
	if o := items(group, "options"); len(o) != 3 || o[2]["mine"] != true || o[2]["taken"] != 6.0 || o[2]["free"] != 14.0 || o[2]["groupId"] != 203.0 {
		t.Errorf("groups: %v", o)
	}

	// A group over its limit that is still offered: the limits do not count.
	e.change(testmoodle.GroupChoiceCMID, func(ch *testmoodle.ChoiceData) { ch.Limits = false })
	e.change(testmoodle.ChoiceCMID, func(ch *testmoodle.ChoiceData) { ch.Limits, ch.Closes = false, testmoodle.LastWeek })
	cs = items(e.ok(tools.ToolChoices, `{"course":"ALGO"}`), "choices")
	if o := items(cs[1], "options"); o[0]["places"] != nil || o[1]["free"] != nil || o[0]["taken"] != 20.0 {
		t.Errorf("without limits: %v", o)
	}
	if cs[0]["state"] != "closed" || len(items(cs[0], "options")) != 0 {
		t.Errorf("closed: %v", cs[0])
	}
	e.change(testmoodle.ChoiceCMID, func(ch *testmoodle.ChoiceData) { ch.Opens, ch.Closes, ch.Preview = testmoodle.DueSoon, 0, true })
	if c := items(e.ok(tools.ToolChoices, `{}`), "choices")[0]; c["state"] != "not_yet_open" || len(items(c, "options")) != 3 {
		t.Errorf("a preview before the opening: %v", c)
	}
}

// Without one of the two activities the other is still listed; a hidden
// group choice shows why, and its groups are not asked for.
func TestChoicesPartly(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	e.f.Lock(func() {
		secs := e.f.Contents[testmoodle.CourseAlgo]
		mods := secs[len(secs)-1]["modules"].([]map[string]any)
		mods[1]["uservisible"], mods[1]["availabilityinfo"] = false, "<b>Not available</b> until 5 January"
		e.f.Calls = map[string]int{}
	})
	g := items(e.ok(tools.ToolChoices, `{}`), "choices")[1]
	if g["state"] != "restricted" || g["restriction"] != "Not available until 5 January" {
		t.Errorf("restricted: %v", g)
	}
	e.f.Lock(func() {
		if n := e.f.Calls[moodle.FnGroupChoiceOptions]; n != 0 {
			t.Errorf("read the groups of a restricted choice %d times", n)
		}
	})
	e.f.Offer(moodle.FnGroupChoiceOptions, false)
	if cs := items(e.ok(tools.ToolChoices, `{}`), "choices"); len(cs) != 1 || cs[0]["kind"] != "choice" {
		t.Errorf("without the plugin: %v", cs)
	}
	e.f.Offer(moodle.FnGroupChoiceOptions, true)
	e.f.Offer(moodle.FnChoices, false)
	if cs := items(e.ok(tools.ToolChoices, `{}`), "choices"); len(cs) != 1 || cs[0]["kind"] != "group_choice" {
		t.Errorf("without choices: %v", cs)
	}
	e.f.Offer(moodle.FnGroupChoiceOptions, false)
	e.fails(tools.ToolChoices, `{}`, "does not offer")
}

func TestChoose(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	p := e.preview(tools.ToolChoose, choose(testmoodle.ChoiceCMID, "2"), tools.Confirm{})
	if p.Preview.Summary != `Choose "Graphs" in "Topic" in course ALGO (id 12).` || p.Preview.Warning != "" || p.Preview.Details["closes"] == nil {
		t.Errorf("preview: %+v", p.Preview)
	}
	a := e.confirmed(tools.ToolChoose, choose(testmoodle.ChoiceCMID, "2"))
	if a.Err != "" || !strings.Contains(string(a.Value), `"yourAnswer":["Graphs"]`) || strings.Contains(string(a.Value), `"note"`) || e.mine(testmoodle.ChoiceCMID) != "[2]" {
		t.Errorf("chosen: %q %s, holds %s", a.Err, a.Value, e.mine(testmoodle.ChoiceCMID))
	}
	p = e.preview(tools.ToolChoose, choose(testmoodle.ChoiceCMID, "3"), tools.Confirm{})
	if !strings.Contains(p.Preview.Warning, `The place in "Graphs" is given up`) || fmt.Sprint(p.Preview.Details["giveUp"]) != "[Graphs]" {
		t.Errorf("another answer: %+v", p.Preview)
	}
	e.change(testmoodle.ChoiceCMID, func(ch *testmoodle.ChoiceData) { ch.AllowMultiple = true })
	if a := e.confirmed(tools.ToolChoose, choose(testmoodle.ChoiceCMID, "2,3")); a.Err != "" || e.mine(testmoodle.ChoiceCMID) != "[2 3]" {
		t.Errorf("two answers: %q, holds %s", a.Err, e.mine(testmoodle.ChoiceCMID))
	}
}

// The same request joins exactly the groups asked for, whether the group
// choice allows one group or several.
func TestChooseGroup(t *testing.T) {
	t.Parallel()
	for _, several := range []bool{false, true} {
		e := choiceEnv(t)
		e.change(testmoodle.GroupChoiceCMID, func(ch *testmoodle.ChoiceData) { ch.AllowMultiple = several })
		p := e.preview(tools.ToolChoose, choose(testmoodle.GroupChoiceCMID, "12"), tools.Confirm{})
		if w := p.Preview.Warning; !strings.Contains(w, `"Wed 14" is given up`) || !strings.Contains(w, "changes the user's group") || strings.Contains(w, "just the first") {
			t.Errorf("several %v: warning %q", several, w)
		}
		a := e.confirmed(tools.ToolChoose, choose(testmoodle.GroupChoiceCMID, "12"))
		if a.Err != "" || !strings.Contains(string(a.Value), `"yourAnswer":["Tue 12"]`) || e.mine(testmoodle.GroupChoiceCMID) != "[12]" {
			t.Errorf("several %v: %q %s, holds %s", several, a.Err, a.Value, e.mine(testmoodle.GroupChoiceCMID))
		}
		if p := e.preview(tools.ToolChoose, choose(testmoodle.GroupChoiceCMID, "13,12"), tools.Confirm{}); !strings.Contains(p.Preview.Warning, "just the first") {
			t.Errorf("two groups: warning %q", p.Preview.Warning)
		}
		a = e.confirmed(tools.ToolChoose, choose(testmoodle.GroupChoiceCMID, "13,12"))
		want := map[bool]string{false: "[13]", true: "[12 13]"}[several]
		if a.Err != "" || e.mine(testmoodle.GroupChoiceCMID) != want || strings.Contains(string(a.Value), "differs") == several {
			t.Errorf("two groups, several %v: %q %s, holds %s", several, a.Err, a.Value, e.mine(testmoodle.GroupChoiceCMID))
		}
	}
}

func TestChooseRefuses(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	const topic, groups = testmoodle.ChoiceCMID, testmoodle.GroupChoiceCMID
	e.fails(tools.ToolChoose, choose(topic, "1"), `"Sorting" is full`)
	e.fails(tools.ToolChoose, choose(groups, "11"), "is full")
	e.fails(tools.ToolChoose, choose(topic, "2,3"), "one option only")
	e.fails(tools.ToolChoose, choose(topic, "12"), "12 is no option")
	e.fails(tools.ToolChoose, choose(groups, "13"), "already the user's answer")
	e.fails(tools.ToolChoose, choose(502, "1"), "no choice")
	e.fails(tools.ToolChoose, choose(0, "1"), "positive")
	e.fails(tools.ToolChoose, choose(topic, ""), "optionIds")

	e.change(topic, func(ch *testmoodle.ChoiceData) { ch.AllowUpdate = false })
	if p := e.preview(tools.ToolChoose, choose(topic, "2"), tools.Confirm{}); !strings.Contains(p.Preview.Warning, "cannot be changed afterwards") {
		t.Errorf("a final answer: %q", p.Preview.Warning)
	}
	e.change(topic, func(ch *testmoodle.ChoiceData) { ch.Options[1].Mine = true })
	e.fails(tools.ToolChoose, choose(topic, "3"), "no second answer")
	e.change(topic, func(ch *testmoodle.ChoiceData) { ch.Closes = testmoodle.LastWeek })
	e.fails(tools.ToolChoose, choose(topic, "3"), "this choice is closed")
	e.change(topic, func(ch *testmoodle.ChoiceData) { ch.Opens, ch.Closes, ch.Preview = testmoodle.DueSoon, 0, true })
	e.fails(tools.ToolChoose, choose(topic, "3"), "this choice is not yet open")
	if writes(e) != 0 {
		t.Errorf("%d writes", writes(e))
	}

	// The last place goes between the preview and the confirmation.
	p := e.preview(tools.ToolChoose, choose(groups, "12"), tools.Confirm{})
	e.change(groups, func(ch *testmoodle.ChoiceData) { ch.Options[1].Others = 20 })
	if a := e.call(tools.ToolChoose, withConfirm(choose(groups, "12"), p.Token), tools.Confirm{}); !strings.Contains(a.Err, "is full") || e.mine(groups) != "[13]" {
		t.Errorf("a group that filled up: %q, holds %s", a.Err, e.mine(groups))
	}
	// The plugin alone knows that its group cannot be changed.
	e.change(groups, func(ch *testmoodle.ChoiceData) { ch.Options[1].Others, ch.AllowUpdate = 3, false })
	if a := e.confirmed(tools.ToolChoose, choose(groups, "12")); !strings.Contains(a.Err, "missingrequiredcapability") || e.mine(groups) != "[13]" {
		t.Errorf("a fixed group: %q", a.Err)
	}
	e.pol.Courses = []int64{testmoodle.CourseDB}
	e.fails(tools.ToolChoose, choose(groups, "12"), "not part")
}
