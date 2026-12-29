// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// Options that cannot be read leave the choice listed, with the reason.
func TestChoicesUnreadableOptions(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	e.f.Override[moodle.FnChoiceOptions] = map[string]any{"options": "none"}
	v := e.ok(tools.ToolChoices, `{}`)
	cs := items(v, "choices")
	if len(cs) != 2 || cs[0]["error"] == nil || len(items(cs[0], "options")) != 0 || cs[1]["error"] != nil || len(items(cs[1], "options")) != 3 {
		t.Errorf("choices: %v", cs)
	}
	if v["incomplete"] != true || !strings.Contains(fmt.Sprint(v["errors"]), "options of Topic") {
		t.Errorf("errors: %v, incomplete %v", v["errors"], v["incomplete"])
	}
}

// Each activity needs its own function for its options.
func TestChoicesWithoutOptionsFunction(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	e.f.Offer(moodle.FnChoiceOptions, false)
	cs := items(e.ok(tools.ToolChoices, `{}`), "choices")
	if len(cs) != 2 || cs[0]["error"] != nil || len(items(cs[0], "options")) != 0 || len(items(cs[1], "options")) != 3 {
		t.Errorf("choices: %v", cs)
	}
}

// The options of 60 choices are read; of the rest the answer says how many.
func TestChoicesOmitOptions(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	e.f.Lock(func() {
		for i := range int64(60) {
			e.f.Choices[600+i] = &testmoodle.ChoiceData{Course: testmoodle.CourseAlgo, Name: "More", Options: []testmoodle.ChoiceSlot{{ID: 100 + i, Name: "A"}}}
		}
	})
	v := e.ok(tools.ToolChoices, `{}`)
	read := 0
	for _, c := range items(v, "choices") {
		if len(items(c, "options")) > 0 {
			read++
		}
	}
	if read != 60 || v["optionsOmitted"] != 2.0 {
		t.Errorf("read the options of %d choices, omitted %v", read, v["optionsOmitted"])
	}
}

func TestChooseBounds(t *testing.T) {
	t.Parallel()
	e := choiceEnv(t)
	const bounds = "1 to 50 optionIds"
	if a := e.call(tools.ToolChoose, choose(1, "1"), tools.Confirm{}); a.Err == "" || strings.Contains(a.Err, bounds) {
		t.Errorf("cmid 1: %q", a.Err)
	}
	ids := make([]string, 50)
	for i := range ids {
		ids[i] = strconv.Itoa(1000 + i)
	}
	e.fails(tools.ToolChoose, choose(testmoodle.ChoiceCMID, strings.Join(ids, ",")), "one option only")
	// A first answer gives nothing up.
	p := e.preview(tools.ToolChoose, choose(testmoodle.ChoiceCMID, "2"), tools.Confirm{})
	if v, ok := p.Preview.Details["giveUp"]; ok {
		t.Errorf("giveUp = %v", v)
	}
}
