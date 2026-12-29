// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import (
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// ChoiceData is a choice activity or a group choice of the fake. It
// answers as mod_choice and the plugin mod_choicegroup do.
type ChoiceData struct {
	Group                                       bool
	Course                                      int64
	Name                                        string
	Opens, Closes                               int64
	Preview, AllowUpdate, AllowMultiple, Limits bool
	// NoRules leaves the rules out, as for a user who may not answer.
	NoRules bool
	Options []ChoiceSlot
}

// ChoiceSlot is one option: Others counts the answers of other users.
type ChoiceSlot struct {
	ID, Group   int64
	Name        string
	Max, Others int64
	Mine        bool
}

func (s ChoiceSlot) taken() int64 {
	if s.Mine {
		return s.Others + 1
	}
	return s.Others
}

func init() {
	featureAnswers["mod_choice_get_choices_by_courses"] = (*Fake).choicesByCourses
	featureAnswers["mod_choice_get_choice_options"] = func(f *Fake, form url.Values) any { return f.choiceOptions(form, false) }
	featureAnswers["mod_choicegroup_get_choicegroup_options"] = func(f *Fake, form url.Values) any { return f.choiceOptions(form, true) }
	featureAnswers["mod_choice_submit_choice_response"] = func(f *Fake, form url.Values) any { return f.submitChoice(form, false) }
	featureAnswers["mod_choicegroup_submit_choicegroup_response"] = func(f *Fake, form url.Values) any { return f.submitChoice(form, true) }
}

// Course modules of the seeded choices (SeedChoices).
const (
	ChoiceCMID      = 520
	GroupChoiceCMID = 521
)

// SeedChoices adds a choice (a talk's topic) and a group choice (tutorial
// groups) to the algorithms course.
func (f *Fake) SeedChoices() {
	f.Lock(func() {
		f.Choices = map[int64]*ChoiceData{
			ChoiceCMID: {Course: CourseAlgo, Name: "Topic", Closes: DueSoon, AllowUpdate: true, Limits: true, Options: []ChoiceSlot{
				{ID: 1, Name: "Sorting", Max: 2, Others: 2}, {ID: 2, Name: "Graphs", Max: 2, Others: 1}, {ID: 3, Name: "Hashing", Max: 2}}},
			GroupChoiceCMID: {Group: true, Course: CourseAlgo, Name: "Tutorial groups", AllowUpdate: true, Limits: true, Options: []ChoiceSlot{
				{ID: 11, Group: 201, Name: "Mon 10", Max: 20, Others: 20}, {ID: 12, Group: 202, Name: "Tue 12", Max: 20, Others: 19},
				{ID: 13, Group: 203, Name: "Wed 14", Max: 20, Others: 5, Mine: true}}},
		}
		mods := []map[string]any{}
		for _, cmid := range slices.Sorted(maps.Keys(f.Choices)) {
			ch := f.Choices[cmid]
			mod := map[string]any{"id": cmid, "name": ch.Name, "instance": cmid + 1000, "modname": modOf(ch.Group), "description": "<p>Pick one</p>"}
			mods = append(mods, mod)
			f.Modules[cmid] = map[string]any{"id": cmid, "course": ch.Course, "module": 30, "name": ch.Name, "modname": modOf(ch.Group),
				"instance": cmid + 1000, "completion": 0}
		}
		f.Contents[CourseAlgo] = append(slices.Clone(f.Contents[CourseAlgo]),
			map[string]any{"id": 9, "name": "Organization", "section": 9, "modules": mods})
	})
}

func modOf(group bool) string {
	if group {
		return "choicegroup"
	}
	return "choice"
}

func (f *Fake) choicesByCourses(form url.Values) any {
	out := []map[string]any{}
	for _, cmid := range slices.Sorted(maps.Keys(f.Choices)) {
		ch := f.Choices[cmid]
		asked := false
		for k, v := range form {
			asked = asked || strings.HasPrefix(k, "courseids[") && v[0] == strconv.FormatInt(ch.Course, 10)
		}
		if ch.Group || !asked {
			continue
		}
		c := map[string]any{"id": cmid + 1000, "coursemodule": cmid, "course": ch.Course, "name": ch.Name, "intro": "<p>Pick one</p>", "introformat": 1}
		if !ch.NoRules {
			maps.Copy(c, map[string]any{"timeopen": ch.Opens, "timeclose": ch.Closes, "allowupdate": ch.AllowUpdate, "allowmultiple": ch.AllowMultiple,
				"limitanswers": ch.Limits, "showpreview": ch.Preview})
		}
		out = append(out, c)
	}
	return map[string]any{"choices": out, "warnings": []any{}}
}

func (f *Fake) choice(form url.Values, group bool) *ChoiceData {
	id, _ := strconv.ParseInt(form.Get(modOf(group)+"id"), 10, 64)
	if ch := f.Choices[id-1000]; ch != nil && ch.Group == group {
		return ch
	}
	return nil
}

func (f *Fake) choiceOptions(form url.Values, group bool) any {
	ch := f.choice(form, group)
	if ch == nil {
		return noRecord()
	}
	early, late := ch.Opens > Now, ch.Closes > 0 && ch.Closes < Now
	out, warn := []map[string]any{}, []map[string]any{}
	if early {
		warn = append(warn, map[string]any{"item": "choice", "itemid": 1, "warningcode": "1", "message": "x"})
	}
	if late {
		warn = append(warn, map[string]any{"item": "choice", "itemid": 1, "warningcode": "3", "message": "x"})
	}
	if !group && (late || early && !ch.Preview) {
		return map[string]any{"options": out, "warnings": warn}
	}
	for _, s := range ch.Options {
		full := ch.Limits && s.taken() >= s.Max && !s.Mine
		o := map[string]any{"id": s.ID, "maxanswers": s.Max, "countanswers": s.taken(), "checked": s.Mine, "displaylayout": 0}
		if group {
			o["name"], o["groupid"], o["disabled"] = s.Name, s.Group, full
			if full {
				o["name"] = s.Name + " (full)"
			}
		} else {
			o["text"], o["disabled"] = s.Name, full || early || s.Mine && !ch.AllowUpdate
		}
		out = append(out, o)
	}
	return map[string]any{"options": out, "warnings": warn}
}

// submitChoice saves an answer. A group choice for one group reads the
// first entry "responses", one for several the entries "..._<option>" with
// the value "true" (parse_data_to_responses).
func (f *Fake) submitChoice(form url.Values, group bool) any {
	fn := "mod_choice_submit_choice_response"
	if group {
		fn = "mod_choicegroup_submit_choicegroup_response"
	}
	f.Writes = append(f.Writes, Write{Function: fn, Params: maps.Clone(form)})
	fail := func(code string) any {
		return map[string]any{"exception": "moodle_exception", "errorcode": code, "message": "x"}
	}
	ch := f.choice(form, group)
	if ch == nil {
		return noRecord()
	}
	var ids []int64
	for i := 0; ; i++ {
		value := form.Get("responses[" + strconv.Itoa(i) + "]")
		if group {
			k := "data[" + strconv.Itoa(i) + "]"
			name := form.Get(k + "[name]")
			value = form.Get(k + "[value]")
			switch {
			case name == "":
			case ch.AllowMultiple && name != "responses" && value == "true":
				value = name[strings.LastIndex(name, "_")+1:]
			case ch.AllowMultiple || name != "responses" || len(ids) > 0:
				continue
			}
		}
		if value == "" {
			break
		}
		n, _ := strconv.ParseInt(value, 10, 64)
		ids = append(ids, n)
	}
	had := slices.ContainsFunc(ch.Options, func(s ChoiceSlot) bool { return s.Mine })
	switch {
	case ch.Opens > Now:
		return fail("notopenyet")
	case ch.Closes > 0 && ch.Closes < Now:
		return fail("expired")
	case had && !ch.AllowUpdate:
		return fail("missingrequiredcapability")
	case len(ids) > 1 && !ch.AllowMultiple:
		return fail("multiplenotallowederror")
	}
	for _, s := range ch.Options {
		if slices.Contains(ids, s.ID) && !s.Mine && ch.Limits && s.taken() >= s.Max {
			return fail(modOf(group) + "full")
		}
	}
	for i := range ch.Options {
		ch.Options[i].Mine = slices.Contains(ids, ch.Options[i].ID)
	}
	if group {
		return map[string]any{"status": true, "warnings": []any{}}
	}
	return map[string]any{"answers": []any{}, "warnings": []any{}}
}
