// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package admission computes where a student stands toward the admission
// to a module exam from exercise points: a rule (a combined minimum, a
// per-sheet minimum, sheets that may fail, the expected number of sheets,
// groups by exercise type) applied to the sheets' achieved and maximum
// points.
//
// The package never invents a rule. A rule comes from the caller (the
// user said it) or from a host that stored the user's confirmed rule; the
// JSON form is stable, so a host can store it and pass it through
// unchanged. Without a rule, Compute returns the points only (state
// no_rule).
package admission

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode"
)

// Unit says how a minimum is measured.
type Unit string

// Units of a minimum.
const (
	Percent Unit = "percent"
	Points  Unit = "points"
)

// Min is a minimum in percent of the points that can be reached, or in
// points.
type Min struct {
	Value float64 `json:"value"`
	Unit  Unit    `json:"unit"`
}

// Group is a set of sheets with its own minimum: the sheets of one Moodle
// course of a module (Courses), of one part of the module (Part, the name
// a host gives a later term's course of the same lecture), of one
// exercise type (ExerciseType, the type the sheet's Moodle section names)
// or with a keyword in their title (Match, case ignored). A sheet goes to
// the group of its course first, then to the group of its section's
// type, then to the first group with a keyword its title holds; a group
// by course, part or type never takes a sheet by its title.
type Group struct {
	Name    string   `json:"name"`
	Match   []string `json:"match"`
	Courses []int64  `json:"courses,omitempty"`
	Part    string   `json:"part,omitempty"`
	// ExerciseType is TypeTheory, TypePractical or TypeLab.
	ExerciseType string `json:"exerciseType,omitempty"`
	Min          Min    `json:"min"`
	// Each: the minimum holds for each sheet of the group, not their sum.
	Each bool `json:"each,omitempty"`
}

// ByOrigin tells whether the group takes its sheets by their course.
// moodlemcp knows no parts: a group by part takes the sheets of the
// courses the host listed in Courses.
func (g Group) ByOrigin() bool { return len(g.Courses) > 0 || g.Part != "" }

// ByType tells whether the group takes its sheets by their section's type.
func (g Group) ByType() bool { return g.ExerciseType != "" }

// SheetQuizzes is the condition "every sheet's quiz must be passed, except
// at most AllowedMisses". The quiz results are not read: its state stays
// unknown and the user checks it in Moodle.
type SheetQuizzes struct {
	AllowedMisses int `json:"allowedMisses"`
}

// Rule is a module's admission rule. Every part is optional, but a rule
// has at least one condition.
type Rule struct {
	// Combined is the minimum over all counted sheets.
	Combined *Min `json:"combined,omitempty"`
	// PerSheet is the minimum on each sheet.
	PerSheet *Min `json:"perSheet,omitempty"`
	// AllowedFails is how many sheets may miss the per-sheet minimum
	// (without one: may be graded with no points). Nil is none.
	AllowedFails *int `json:"allowedFails,omitempty"`
	// ExpectedSheets is how many sheets the term has; sheets not
	// published yet count as open with an estimated maximum.
	ExpectedSheets *int `json:"expectedSheets,omitempty"`
	// Groups are minimums per course, part or exercise type.
	Groups []Group `json:"groups,omitempty"`
	// SheetQuizzes: every sheet's quiz must be passed, but a few.
	SheetQuizzes *SheetQuizzes `json:"sheetQuizzes,omitempty"`
}

// Limits of a rule.
const (
	maxGroups       = 6
	maxKeywords     = 8
	maxKeywordLen   = 40
	maxGroupNameLen = 60
	maxPointsValue  = 9999
	// maxGroupCourses bounds the Moodle courses of one group (a lecture
	// over several terms).
	maxGroupCourses = 20
	maxPartLen      = 80
	// MaxSheets bounds expectedSheets and allowedFails.
	MaxSheets = 60
)

func (m Min) validate(what string) error {
	if m.Unit != Percent && m.Unit != Points {
		return fmt.Errorf("%s: unit must be percent or points", what)
	}
	if math.IsNaN(m.Value) || m.Value <= 0 {
		return fmt.Errorf("%s: the minimum must be above 0", what)
	}
	if m.Unit == Percent && m.Value > 100 {
		return fmt.Errorf("%s: a percentage must be at most 100", what)
	}
	if m.Unit == Points && m.Value > maxPointsValue {
		return fmt.Errorf("%s: at most %d points", what, maxPointsValue)
	}
	return nil
}

func cleanText(s string, maxLen int) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > maxLen {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// Normalize checks a rule and returns it with trimmed names and keywords.
func (r Rule) Normalize() (Rule, error) {
	out := Rule{Combined: r.Combined, PerSheet: r.PerSheet, AllowedFails: r.AllowedFails, ExpectedSheets: r.ExpectedSheets,
		SheetQuizzes: r.SheetQuizzes}
	if r.Combined != nil {
		if err := r.Combined.validate("combined"); err != nil {
			return Rule{}, err
		}
	}
	if r.PerSheet != nil {
		if err := r.PerSheet.validate("per sheet"); err != nil {
			return Rule{}, err
		}
	}
	if r.AllowedFails != nil && (*r.AllowedFails < 0 || *r.AllowedFails > MaxSheets) {
		return Rule{}, fmt.Errorf("allowed fails: 0 to %d", MaxSheets)
	}
	if r.ExpectedSheets != nil && (*r.ExpectedSheets < 1 || *r.ExpectedSheets > MaxSheets) {
		return Rule{}, fmt.Errorf("expected sheets: 1 to %d", MaxSheets)
	}
	if r.SheetQuizzes != nil && (r.SheetQuizzes.AllowedMisses < 0 || r.SheetQuizzes.AllowedMisses > MaxSheets) {
		return Rule{}, fmt.Errorf("quizzes that may be missed: 0 to %d", MaxSheets)
	}
	if len(r.Groups) > maxGroups {
		return Rule{}, fmt.Errorf("at most %d groups", maxGroups)
	}
	seen := map[string]bool{}
	for i, g := range r.Groups {
		name, ok := cleanText(g.Name, maxGroupNameLen)
		if !ok {
			return Rule{}, fmt.Errorf("group %d: a name of 1 to %d characters", i+1, maxGroupNameLen)
		}
		if seen[strings.ToLower(name)] {
			return Rule{}, fmt.Errorf("group %q: names must differ", name)
		}
		seen[strings.ToLower(name)] = true
		ng, err := g.normalizeKeys(name)
		if err != nil {
			return Rule{}, err
		}
		for _, k := range g.Match {
			kw, ok := cleanText(k, maxKeywordLen)
			if !ok {
				return Rule{}, fmt.Errorf("group %q: keywords of 1 to %d characters", name, maxKeywordLen)
			}
			ng.Match = append(ng.Match, kw)
		}
		if err := g.Min.validate("group " + name); err != nil {
			return Rule{}, err
		}
		out.Groups = append(out.Groups, ng)
	}
	if out.Combined == nil && out.PerSheet == nil && out.AllowedFails == nil && len(out.Groups) == 0 && out.SheetQuizzes == nil {
		return Rule{}, errors.New("a rule needs at least one minimum")
	}
	return out, nil
}

// normalizeKeys checks how a group takes its sheets (keywords, courses,
// part, exercise type) and returns the group with them, without its
// keywords.
func (g Group) normalizeKeys(name string) (Group, error) {
	if len(g.Match) == 0 && !g.ByOrigin() && !g.ByType() || len(g.Match) > maxKeywords {
		return Group{}, fmt.Errorf("group %q: 1 to %d keywords", name, maxKeywords)
	}
	switch g.ExerciseType {
	case "", TypeTheory, TypePractical, TypeLab:
	default:
		return Group{}, fmt.Errorf("group %q: no exercise type %q", name, g.ExerciseType)
	}
	if len(g.Courses) > maxGroupCourses {
		return Group{}, fmt.Errorf("group %q: at most %d courses", name, maxGroupCourses)
	}
	ng := Group{Name: name, Min: g.Min, ExerciseType: g.ExerciseType, Each: g.Each}
	for _, id := range g.Courses {
		if id <= 0 {
			return Group{}, fmt.Errorf("group %q: a course id is positive", name)
		}
		ng.Courses = append(ng.Courses, id)
	}
	if g.Part != "" {
		part, ok := cleanText(g.Part, maxPartLen)
		if !ok {
			return Group{}, fmt.Errorf("group %q: a part of 1 to %d characters", name, maxPartLen)
		}
		ng.Part = part
	}
	return ng, nil
}

// ErrUnknownField is the error of Parse for a stored rule with a field
// this version does not read. Such a rule is refused, not read without
// the field: a field dropped silently would count the sheets under
// another rule. A host returns it (wrapped or not) from AdmissionRule,
// and the admission then reads unknown.
var ErrUnknownField = errors.New("the rule has a field this version does not read")

// Parse reads a stored rule in its JSON form; a broken one reads as
// an error, one with a field this version does not read as
// ErrUnknownField.
func Parse(raw []byte) (Rule, error) {
	var r Rule
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			return Rule{}, fmt.Errorf("%w (%s)", ErrUnknownField, strings.TrimPrefix(err.Error(), "json: "))
		}
		return Rule{}, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Rule{}, errors.New("the rule has data after its end")
	}
	return r.Normalize()
}
