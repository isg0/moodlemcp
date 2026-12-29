// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"slices"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// moodle_choices and moodle_choose: Moodle's choice activity and the group
// choice plugin (tutorial groups with a number of places).

// Kinds and states of a choice.
const (
	kindChoice      = "choice"
	kindGroupChoice = "group_choice"

	choiceOpen       = "open"
	choiceNotYet     = "not_yet_open"
	choiceClosed     = "closed"
	choiceRestricted = "restricted"
)

type choiceItem struct {
	CMID     int64  `json:"cmid"`
	Kind     string `json:"kind"`
	CourseID int64  `json:"courseId"`
	Course   string `json:"course,omitempty"`
	Name     string `json:"name"`
	// State of a group choice is open unless it is restricted: the plugin
	// does not tell its times.
	State  string `json:"state"`
	Opens  *stamp `json:"opens,omitempty"`
	Closes *stamp `json:"closes,omitempty"`
	// SeveralAllowed and CanChange are unknown (absent) for a group choice.
	SeveralAllowed *bool        `json:"severalAllowed,omitempty"`
	CanChange      *bool        `json:"canChange,omitempty"`
	Answered       bool         `json:"answered"`
	Options        []optionItem `json:"options"`
	Restriction    string       `json:"restriction,omitempty"`
	Intro          string       `json:"intro,omitempty"`
	Error          string       `json:"error,omitempty"`

	instance int64
	limited  bool
}

type optionItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// GroupID is the group an option of a group choice joins.
	GroupID int64 `json:"groupId,omitempty"`
	Taken   int64 `json:"taken"`
	// Places is the limit, where there is one; Free what is left of it.
	Places *int64 `json:"places,omitempty"`
	Free   *int64 `json:"free,omitempty"`
	Mine   bool   `json:"mine,omitempty"`
	closed bool
}

type choicesOut struct {
	zoned
	answerMeta
	readErrors
	Choices []choiceItem `json:"choices"`
	// OptionsOmitted counts the choices whose options were not read.
	OptionsOmitted int  `json:"optionsOmitted,omitempty"`
	Stored         bool `json:"stored"`
}

func (k *kit) choicesTool() *Tool {
	t := readTool(k, ToolChoices, "Choices and group choices",
		"The choice activities of one course or every course, group choices (tutorial groups) included: options with taken and free places, "+
			"the user's own answer, and whether it is open.",
		obj(map[string]any{"courseId": optionalCourseProp, "course": courseNameProp, "detail": detailProp()}),
		[]string{moodle.FnUsersCourses, moodle.FnChoices, moodle.FnContents, moodle.FnChoiceOptions, moodle.FnGroupChoiceOptions},
		func(c *call, in courseOptIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			return c.choices(k.now(), id, wantsFull(in.Detail))
		})
	t.OutputSchema = outSchema[choicesOut](map[string][]string{
		"kind": {kindChoice, kindGroupChoice}, "state": {choiceOpen, choiceNotYet, choiceClosed, choiceRestricted}})
	return t
}

func (c *call) choices(now time.Time, courseID int64, isFull bool) (any, error) {
	cs, err := c.courses(courseID)
	if err != nil {
		return nil, err
	}
	out := choicesOut{Choices: []choiceItem{}}
	hasChoice, hasGroup := c.ws.Has(moodle.FnChoices), c.ws.Has(moodle.FnGroupChoiceOptions) && c.ws.Has(moodle.FnContents)
	if !hasChoice && !hasGroup {
		return nil, c.ws.Need(moodle.FnChoices)
	}
	if len(cs) == 0 {
		return out, nil
	}
	var reqs []moodle.Req
	if hasChoice {
		reqs = append(reqs, moodle.ByCoursesReq(moodle.FnChoices, courseIDs(cs)))
	}
	if hasGroup {
		for _, co := range cs {
			reqs = append(reqs, moodle.ContentsOfTypeReq(co.ID, moodle.ModGroupChoice))
		}
	}
	res, err := c.run(reqs)
	if err != nil {
		return nil, err
	}
	var probs problems
	names := courseNames(cs)
	if hasChoice {
		acts, err := moodle.Activities(res[0])
		if err != nil {
			probs.add("choices", err)
		}
		for _, a := range acts {
			if _, ok := names[a.Course]; ok { // only courses the caller may see
				out.Choices = append(out.Choices, c.choiceOf(a, now, isFull))
			}
		}
		res = res[1:]
	}
	for i, r := range res {
		secs, err := moodle.DecodeSections(r)
		if err != nil {
			probs.add("group choices of "+names[cs[i].ID], err)
		}
		for _, s := range secs {
			for _, m := range s.Modules {
				if m.ModName == moodle.ModGroupChoice {
					out.Choices = append(out.Choices, groupChoiceOf(m, cs[i].ID, isFull))
				}
			}
		}
	}
	reqs = nil
	var at []int
	for i := range out.Choices {
		it := &out.Choices[i]
		it.Course = names[it.CourseID]
		if it.State == choiceRestricted || !c.ws.Has(it.optionsFn()) {
			continue
		}
		if len(reqs) == maxStatusPerCall {
			out.OptionsOmitted++
			continue
		}
		reqs, at = append(reqs, c.optionsReq(it)), append(at, i)
	}
	if res, err = c.run(reqs); err != nil {
		return nil, err
	}
	for j, r := range res {
		it := &out.Choices[at[j]]
		if err := it.readOptions(r); err != nil {
			it.Error = PublicError(err)
			probs.add("options of "+it.Name, err)
		}
	}
	out.failed(probs)
	return out, nil
}

// choiceOf is a choice activity without its options.
func (c *call) choiceOf(a moodle.Activity, now time.Time, isFull bool) choiceItem {
	it := choiceItem{CMID: a.CourseModule, Kind: kindChoice, CourseID: a.Course, Name: a.Name, State: choiceOpen, Options: []optionItem{},
		Opens: c.at(a.TimeOpen), Closes: c.at(a.TimeClose), instance: a.ID, limited: bool(a.LimitAnswers)}
	switch {
	case a.TimeOpen > now.Unix():
		it.State = choiceNotYet
	case a.TimeClose > 0 && a.TimeClose < now.Unix():
		it.State = choiceClosed
	}
	if a.AllowUpdate != nil {
		change, several := bool(*a.AllowUpdate), bool(a.AllowMultiple)
		it.CanChange, it.SeveralAllowed = &change, &several
	}
	if isFull {
		it.Intro = text(a.Intro, 1000)
	}
	return it
}

// groupChoiceOf is a group choice without its groups.
func groupChoiceOf(m moodle.Module, courseID int64, isFull bool) choiceItem {
	it := choiceItem{CMID: m.ID, Kind: kindGroupChoice, CourseID: courseID, Name: m.Name, State: choiceOpen, Options: []optionItem{},
		instance: m.Instance, limited: true}
	if m.UserVisible != nil && !bool(*m.UserVisible) {
		it.State, it.Restriction = choiceRestricted, text(m.AvailabilityInfo, 300)
	}
	if isFull {
		it.Intro = text(m.Description, 1000)
	}
	return it
}

func (it *choiceItem) optionsFn() string {
	if it.Kind == kindGroupChoice {
		return moodle.FnGroupChoiceOptions
	}
	return moodle.FnChoiceOptions
}

func (c *call) optionsReq(it *choiceItem) moodle.Req {
	if it.Kind == kindGroupChoice {
		return moodle.GroupChoiceOptionsReq(it.instance, c.ws.Info.UserID)
	}
	return moodle.ChoiceOptionsReq(it.instance)
}

// readOptions fills in the options. The group choice plugin does not say
// whether its limits count; a group over its limit that is still offered
// shows that they do not.
func (it *choiceItem) readOptions(r moodle.Res) error {
	opts, err := moodle.ChoiceOptions(r)
	if err != nil {
		return err
	}
	limited := it.limited
	if it.Kind == kindGroupChoice {
		limited = !slices.ContainsFunc(opts, func(o moodle.ChoiceOption) bool {
			return o.CountAnswers >= o.MaxAnswers && !bool(o.Checked) && !bool(o.Disabled)
		})
	}
	for _, o := range opts {
		item := optionItem{ID: o.ID, Name: text(o.Text+o.Name, 300), GroupID: o.GroupID, Taken: o.CountAnswers, Mine: bool(o.Checked), closed: bool(o.Disabled)}
		if limited {
			places, free := o.MaxAnswers, max(0, o.MaxAnswers-o.CountAnswers)
			item.Places, item.Free = &places, &free
		}
		it.Answered = it.Answered || item.Mine
		it.Options = append(it.Options, item)
	}
	return nil
}

// moodle_choose

type chooseIn struct {
	CMID      int64   `json:"cmid"`
	OptionIDs []int64 `json:"optionIds"`
}

const maxChosen = 50

func (k *kit) chooseTool() *Tool {
	t := plannedWriteTool(k, ToolChoose, "Choose an option or group",
		"Answers a choice activity, or joins a group in a group choice, for the user. optionIds is the whole answer: "+
			"an option chosen before and not named again is given up, and its place with it.",
		obj(map[string]any{
			"cmid": intProp("cmid of moodle_choices", 1, 0),
			"optionIds": map[string]any{"type": "array", "minItems": 1, "maxItems": maxChosen, "uniqueItems": true,
				"items": map[string]any{"type": "integer", "minimum": 1}, "description": "ids of the options"},
		}, "cmid", "optionIds"),
		[]string{moodle.FnCourseModule, moodle.FnChoices, moodle.FnChoiceOptions, moodle.FnGroupChoiceOptions, moodle.FnSubmitChoice, moodle.FnSubmitGroupChoice},
		func(c *call, in chooseIn) (*writePlan, error) { return c.planChoice(k.now(), in) })
	t.zoned = true
	t.Functions = append(t.Functions, moodle.ZoneFunctions()...)
	return t
}

func (c *call) planChoice(now time.Time, in chooseIn) (*writePlan, error) {
	if in.CMID < 1 || len(in.OptionIDs) == 0 || len(in.OptionIDs) > maxChosen {
		return nil, inputError("cmid must be positive, with 1 to 50 optionIds")
	}
	cm, err := c.cmOf(moodle.CourseModuleReq(in.CMID))
	if err != nil {
		return nil, err
	}
	it, err := c.choiceToAnswer(now, cm)
	if err != nil {
		return nil, err
	}
	chosen, left, err := it.pick(in.OptionIDs)
	if err != nil {
		return nil, err
	}
	function, req := moodle.FnSubmitChoice, moodle.SubmitChoiceReq(cm.Instance, in.OptionIDs)
	if it.Kind == kindGroupChoice {
		function, req = moodle.FnSubmitGroupChoice, moodle.SubmitGroupChoiceReq(cm.Instance, in.OptionIDs)
	}
	details := map[string]any{"cmid": in.CMID, "activity": cm.Name, "courseId": cm.Course, "kind": it.Kind, "choose": chosen}
	if len(left) > 0 {
		details["giveUp"] = left
	}
	if it.Closes != nil {
		details["closes"] = it.Closes
	}
	return &writePlan{
		preview: &Preview{Summary: "Choose " + quoteAll(chosen) + " in \"" + cm.Name + "\" in course " + c.courseLabel(cm.Course) + ".",
			Details: details, Warning: it.warning(chosen, left)},
		function: function,
		prepare:  func() (moodle.Req, error) { return req, nil },
		after:    func(answer map[string]any) { c.checkChosen(it, in.OptionIDs, answer) },
	}, nil
}

// choiceToAnswer is the activity of a course module with its options,
// when the user can answer it now.
func (c *call) choiceToAnswer(now time.Time, cm moodle.CourseModule) (*choiceItem, error) {
	var it choiceItem
	switch cm.ModName {
	case moodle.ModChoice:
		res, err := c.one(moodle.ByCoursesReq(moodle.FnChoices, []int64{cm.Course}))
		if err != nil {
			return nil, err
		}
		acts, err := moodle.Activities(res)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(acts, func(a moodle.Activity) bool { return a.ID == cm.Instance })
		if i < 0 {
			return nil, inputError("this choice is not open to the user")
		}
		it = c.choiceOf(acts[i], now, false)
	case moodle.ModGroupChoice:
		it = groupChoiceOf(moodle.Module{ID: cm.ID, Name: cm.Name, Instance: cm.Instance}, cm.Course, false)
	default:
		return nil, inputError("this activity is no choice; moodle_choices lists them")
	}
	if it.State != choiceOpen {
		return nil, inputError("this choice is " + strings.ReplaceAll(it.State, "_", " "))
	}
	res, err := c.one(c.optionsReq(&it))
	if err != nil {
		return nil, err
	}
	if err := it.readOptions(res); err != nil {
		return nil, err
	}
	if it.Answered && it.CanChange != nil && !*it.CanChange {
		return nil, inputError("the user has answered this choice, and it takes no second answer")
	}
	return &it, nil
}

// pick checks the options against what the activity offers: the names of
// those chosen and of those given up.
func (it *choiceItem) pick(ids []int64) (chosen, left []string, err error) {
	if len(ids) > 1 && it.SeveralAllowed != nil && !*it.SeveralAllowed {
		return nil, nil, inputError("this choice takes one option only")
	}
	same := true
	for _, id := range ids {
		i := slices.IndexFunc(it.Options, func(o optionItem) bool { return o.ID == id })
		if i < 0 {
			return nil, nil, inputError("optionIds: " + itoa(id) + " is no option of this activity; moodle_choices lists them")
		}
		o := it.Options[i]
		if o.closed && !o.Mine {
			return nil, nil, inputError("\"" + o.Name + "\" is full")
		}
		same = same && o.Mine
		chosen = append(chosen, o.Name)
	}
	for _, o := range it.Options {
		if o.Mine && !slices.Contains(ids, o.ID) {
			left = append(left, o.Name)
		}
	}
	if same && len(left) == 0 {
		return nil, nil, inputError("this is already the user's answer")
	}
	return chosen, left, nil
}

func (it *choiceItem) warning(chosen, left []string) string {
	var w []string
	if len(left) > 0 {
		w = append(w, "The place in "+quoteAll(left)+" is given up; someone else may take it.")
	}
	if it.Kind == kindGroupChoice {
		w = append(w, "This changes the user's group in the course. Moodle does not say beforehand whether the group can be changed again later.")
		if len(chosen) > 1 {
			w = append(w, "If the activity allows one group only, just the first is joined.")
		}
	} else if it.CanChange != nil && !*it.CanChange {
		w = append(w, "The answer cannot be changed afterwards.")
	}
	return strings.Join(w, " ")
}

// checkChosen reads the options again: what the user's answer is now.
func (c *call) checkChosen(it *choiceItem, want []int64, answer map[string]any) {
	now := choiceItem{Kind: it.Kind, instance: it.instance, limited: it.limited}
	res, err := c.one(c.optionsReq(it))
	if err == nil {
		err = now.readOptions(res)
	}
	if err != nil {
		answer["note"] = "The answer was sent, but reading it back failed; check it with moodle_choices."
		return
	}
	mine := []string{}
	missing := false
	for _, o := range now.Options {
		if o.Mine {
			mine = append(mine, o.Name)
		}
		missing = missing || o.Mine != slices.Contains(want, o.ID)
	}
	answer["yourAnswer"] = mine
	if missing {
		answer["note"] = "Moodle's list of the user's options differs from what was chosen; tell the user."
	}
}

func quoteAll(names []string) string { return "\"" + strings.Join(names, "\", \"") + "\"" }
