// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"strconv"
)

// The choice activity (mod_choice) and the group choice plugin
// (mod_choicegroup), where picking an option joins a group.
const (
	FnChoices            = "mod_choice_get_choices_by_courses"
	FnChoiceOptions      = "mod_choice_get_choice_options"
	FnGroupChoiceOptions = "mod_choicegroup_get_choicegroup_options"
	FnSubmitChoice       = "mod_choice_submit_choice_response"
	FnSubmitGroupChoice  = "mod_choicegroup_submit_choicegroup_response"
)

// Module names of the two activities.
const (
	ModChoice      = "choice"
	ModGroupChoice = "choicegroup"
)

// ChoiceOption is one option, of a choice (Text) or a group choice (Name
// and GroupID).
type ChoiceOption struct {
	ID      int64  `json:"id"`
	Text    string `json:"text"`
	Name    string `json:"name"`
	GroupID int64  `json:"groupid"`
	// MaxAnswers holds only where the activity limits its answers.
	MaxAnswers   int64 `json:"maxanswers"`
	CountAnswers int64 `json:"countanswers"`
	Checked      Bool  `json:"checked"`
	// Disabled: Moodle offers the option no more: it is full, or the
	// choice is not open or takes no second answer.
	Disabled Bool `json:"disabled"`
}

// ChoiceOptionsReq reads the options of a choice with the user's answer.
// Outside its opening times Moodle lists none.
func ChoiceOptionsReq(choiceID int64) Req {
	return Req{Function: FnChoiceOptions, Params: url.Values{"choiceid": {itoa(choiceID)}}}
}

// GroupChoiceOptionsReq reads the groups of a group choice; userID is the
// token's user.
func GroupChoiceOptionsReq(id, userID int64) Req {
	return Req{Function: FnGroupChoiceOptions, Params: url.Values{"choicegroupid": {itoa(id)}, "userid": {itoa(userID)}}}
}

// ChoiceOptions decodes the options of either activity.
func ChoiceOptions(r Res) ([]ChoiceOption, error) {
	var out struct {
		Options []ChoiceOption `json:"options"`
	}
	err := Decode(r, &out)
	return out.Options, err
}

// SubmitChoiceReq makes options the user's whole answer to a choice.
func SubmitChoiceReq(choiceID int64, options []int64) Req {
	p := url.Values{"choiceid": {itoa(choiceID)}}
	for i, id := range options {
		p.Set("responses["+strconv.Itoa(i)+"]", itoa(id))
	}
	return Req{Function: FnSubmitChoice, Params: p}
}

// SubmitGroupChoiceReq makes options the user's groups of a group choice.
// Where one group is allowed the plugin reads only the entry "responses",
// where several are, only entries "..._<option>" (and it takes the user
// out of every group not named). Nothing in its answers tells which of
// the two holds, so both go along: the result is the same.
func SubmitGroupChoiceReq(id int64, options []int64) Req {
	p := url.Values{"choicegroupid": {itoa(id)}}
	add := func(i int, name, value string) {
		k := "data[" + strconv.Itoa(i) + "]"
		p.Set(k+"[name]", name)
		p.Set(k+"[value]", value)
	}
	for i, o := range options {
		if i == 0 {
			add(0, "responses", itoa(o))
		}
		add(i+1, "choicegroup_"+itoa(o), "true")
	}
	return Req{Function: FnSubmitGroupChoice, Params: p}
}

// ContentsOfTypeReq reads a course's activities of one type, without
// their files.
func ContentsOfTypeReq(courseID int64, modName string) Req {
	r := ContentsLightReq(courseID)
	r.Params.Set("options[1][name]", "modname")
	r.Params.Set("options[1][value]", modName)
	return r
}
