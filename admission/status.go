// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code),
// without tasks: Moodle grades a sheet (an assignment) as a whole.

package admission

import (
	"math"
	"regexp"
	"strings"
)

// Sheet is one exercise sheet with its points: Max and Achieved are nil
// when unknown; Achieved set means graded. Hidden: the sheet may be graded
// but the grade is hidden from the user, so its points are unknown.
// Closed: not graded, not handed in, and its cut-off has passed: it adds
// nothing and its maximum is lost.
type Sheet struct {
	ID       int64
	Title    string
	Max      *float64
	Achieved *float64
	Hidden   bool
	Closed   bool
}

// State is where a condition or the whole admission stands.
type State string

// States.
const (
	// Reached: met with the points so far, whatever comes.
	Reached State = "reached"
	// Reachable: not met yet, but the open sheets can still make it.
	Reachable State = "reachable"
	// Missed: no longer reachable with the open sheets.
	Missed State = "missed"
	// Unknown: the points do not tell (no maximum known).
	Unknown State = "unknown"
	// NoRule: no rule is known; only the points are counted.
	NoRule State = "no_rule"
)

// Result of one sheet against the per-sheet minimum.
const (
	ResultPass  = "pass"
	ResultFail  = "fail"
	ResultOpen  = "open"
	ResultBonus = "bonus"
	// ResultHidden: the grade is hidden from the user.
	ResultHidden = "hidden"
	// ResultUnknown: graded, but a percent minimum cannot be checked
	// without the sheet's maximum.
	ResultUnknown = "unknown"
)

// SheetStatus is one sheet as the status counts it.
type SheetStatus struct {
	// ID is the sheet's id (the Moodle assignment id); 0 for a sheet the
	// rule expects that is not published yet.
	ID       int64  `json:"id,omitempty"`
	Title    string `json:"title,omitempty"`
	Group    string `json:"group,omitempty"`
	Bonus    bool   `json:"bonus,omitempty"`
	Expected bool   `json:"expected,omitempty"`
	Hidden   bool   `json:"hidden,omitempty"`
	// Closed: not handed in before the cut-off; lost, result fail.
	Closed   bool     `json:"closed,omitempty"`
	Graded   bool     `json:"graded"`
	Max      *float64 `json:"max"`
	Achieved *float64 `json:"achieved"`
	// Open is what the sheet can still add (its maximum when not graded).
	Open float64 `json:"open"`
	// Lost is what a graded sheet missed of its maximum.
	Lost float64 `json:"lost"`
	// Estimated: the maximum is the average of the known ones.
	Estimated bool `json:"estimated,omitempty"`
	// Required is the per-sheet minimum in points, when the rule has one.
	Required *float64 `json:"required,omitempty"`
	// Result is pass, fail, open (not graded), bonus, hidden (the grade
	// is hidden) or unknown (graded, but without a maximum a percent
	// minimum cannot be checked).
	Result string `json:"result"`
}

// Totals are the points of a set of sheets against one minimum.
type Totals struct {
	// Achieved includes bonus points.
	Achieved float64 `json:"achieved"`
	Bonus    float64 `json:"bonus"`
	// Lost is what graded sheets missed of their maximum.
	Lost float64 `json:"lost"`
	// Open is the maximum of the sheets not graded yet.
	Open float64 `json:"open"`
	// Total is the maximum of all counted sheets (no bonus).
	Total    float64  `json:"total"`
	Required *float64 `json:"required"`
	Needed   *float64 `json:"needed"`
	State    State    `json:"state"`
}

// GroupStatus is one group of the rule.
type GroupStatus struct {
	Name string `json:"name"`
	Totals
}

// PerSheetStatus counts the sheets against the per-sheet minimum.
// Unknown counts sheets whose result cannot be told (hidden, or graded
// without a known maximum against a percent minimum).
type PerSheetStatus struct {
	Passed       int   `json:"passed"`
	Failed       int   `json:"failed"`
	Open         int   `json:"open"`
	Unknown      int   `json:"unknown,omitempty"`
	AllowedFails int   `json:"allowedFails"`
	State        State `json:"state"`
}

// Status is the admission computed from the sheets.
type Status struct {
	State    State           `json:"state"`
	Combined Totals          `json:"combined"`
	PerSheet *PerSheetStatus `json:"perSheet,omitempty"`
	Groups   []GroupStatus   `json:"groups"`
	Sheets   []SheetStatus   `json:"sheets"`
	// Estimated: some maximum is an estimate.
	Estimated bool `json:"estimated"`
	// Incomplete: some open sheet has no known or estimated maximum, or a
	// grade is hidden.
	Incomplete bool `json:"incomplete"`
	// Excluded are the titles of sheets left out: admission trackers
	// ("Übungsschein erreicht", "Zulassung", "Vorrechnen") and the exam
	// ("Klausur", "Final exam").
	Excluded []string `json:"excluded"`
}

var (
	reTracker = regexp.MustCompile(`(?i)(zulassung|übungsschein|uebungsschein|praktikumsschein|schein erreicht|vorrechnen|anmeldung|admission|registration)`)
	// A numbered sheet ("Übungsblatt 4 (zulassungsrelevant)", "Sheet 7:
	// Image Registration") is a sheet with points, whatever its title says.
	reNumberedSheet = regexp.MustCompile(`(?i)(?:blatt|zettel|serie|sheet|assignment|homework|hausaufgabe|übung|uebung|exercise|set)\s*(?:nr\.?\s*)?\d`)
	reBonus         = regexp.MustCompile(`(?i)(^|[^\p{L}])bonus`)
	// "Blatt 3 mit Bonusaufgabe": a sheet with a bonus task, not a bonus sheet.
	reWithBonus = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:mit|with|inkl\.?|incl\.?|including|inklusive|plus|und|and)\s+(?:(?:eine[rm]?|a|der|the)\s+)?bonus`)
)

// IsTracker tells a sheet that only records the admission (or a duty
// without points) from a sheet with points.
func IsTracker(title string) bool {
	return reTracker.MatchString(title) && !reNumberedSheet.MatchString(title)
}

// IsBonus tells a bonus sheet: its points count, its maximum does not.
func IsBonus(title string) bool { return reBonus.MatchString(title) && !reWithBonus.MatchString(title) }

// The grade-item name rules of the host app (web/src/lib/moodle/module.ts).
var (
	// "Bonus" anywhere in the name: "Übungsbonus", "Klausurbonus".
	reItemBonus = regexp.MustCompile(`(?i)bonus`)
	// "Example sheet" is no exam.
	reExam    = regexp.MustCompile(`(?i)klausur|prüfung|pruefung|\bexam(?:s|en)?\b`)
	reNotExam = regexp.MustCompile(`(?i)probe|altklausur|mock|practice|sample|prep|zulassung|vorleistung|anmeld|einsicht|vorbereitung|übung|uebung|blatt|quiz|admission|registration`)
)

// Grade item roles.
const (
	RoleBonus = "bonus"
	RoleExam  = "exam"
)

// GradeItemRole tells what a grade item counts for from its name: bonus
// points (RoleBonus), the module exam (RoleExam), or "" when the name does
// not tell. A mock exam, an exam registration or an exercise sheet is no
// exam.
func GradeItemRole(name string) string {
	switch {
	case reItemBonus.MatchString(name):
		return RoleBonus
	case reExam.MatchString(name) && !reNotExam.MatchString(name):
		return RoleExam
	}
	return ""
}

// IsExam tells the module exam from an exercise sheet.
func IsExam(title string) bool { return GradeItemRole(title) == RoleExam }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func ptr[T any](v T) *T { return &v }

const eps = 1e-9

// Compute returns the status of the sheets under a rule; a nil rule gives
// the points only (state no_rule).
func Compute(rule *Rule, sheets []Sheet) Status {
	st := Status{Groups: []GroupStatus{}, Sheets: []SheetStatus{}, Excluded: []string{}}

	// The average known maximum stands in for unknown ones.
	var sum float64
	var n int
	for _, s := range sheets {
		if IsTracker(s.Title) || IsExam(s.Title) || IsBonus(s.Title) || s.Max == nil || *s.Max <= 0 {
			continue
		}
		sum += *s.Max
		n++
	}
	var estimate *float64
	if n > 0 {
		estimate = ptr(round2(sum / float64(n)))
	}

	counted := 0
	for _, s := range sheets {
		if IsTracker(s.Title) || IsExam(s.Title) {
			st.Excluded = append(st.Excluded, s.Title)
			continue
		}
		ss := SheetStatus{ID: s.ID, Title: s.Title, Bonus: IsBonus(s.Title), Hidden: s.Hidden, Graded: s.Achieved != nil && !s.Hidden,
			Max: s.Max}
		ss.Closed = s.Closed && !ss.Graded && !s.Hidden
		if ss.Graded {
			ss.Achieved = s.Achieved
		}
		if ss.Max == nil && !ss.Bonus && estimate != nil {
			ss.Max, ss.Estimated = estimate, true
		}
		ss.Open, ss.Lost = openLost(ss)
		if !ss.Bonus {
			counted++
		}
		st.Sheets = append(st.Sheets, ss)
	}
	placeholders := 0
	if rule != nil && rule.ExpectedSheets != nil {
		for i := counted; i < *rule.ExpectedSheets; i++ {
			placeholders++
			ss := SheetStatus{Expected: true, Max: estimate, Estimated: estimate != nil}
			ss.Open, ss.Lost = openLost(ss)
			st.Sheets = append(st.Sheets, ss)
		}
	}

	for i := range st.Sheets {
		s := &st.Sheets[i]
		if s.Estimated {
			st.Estimated = true
		}
		if !s.Bonus && (s.Hidden || !s.Graded && !s.Closed && s.Max == nil) {
			st.Incomplete = true
		}
		if rule == nil {
			s.Result = sheetResult(s, nil, false)
			continue
		}
		s.Group = groupOf(rule.Groups, s.Title)
		if rule.PerSheet != nil && !s.Bonus && s.Max != nil {
			req := rule.PerSheet.Value
			if rule.PerSheet.Unit == Percent {
				req = *s.Max * rule.PerSheet.Value / 100
			}
			s.Required = ptr(round2(req))
		}
		s.Result = sheetResult(s, rule.PerSheet, rule.AllowedFails != nil)
	}

	if rule == nil {
		st.Combined = totals(st.Sheets, func(*SheetStatus) bool { return true }, nil)
		st.State = NoRule
		return st
	}

	// Without the number of sheets in the term more sheets can come, and
	// a group can still get some while sheets are not published yet.
	more := rule.ExpectedSheets == nil
	var states []State
	st.Combined = totals(st.Sheets, func(*SheetStatus) bool { return true }, rule.Combined)
	if rule.Combined != nil {
		st.Combined.State = settle(guard(st.Combined.State, st.Incomplete), more, rule.Combined.Unit)
		states = append(states, st.Combined.State)
	}
	if rule.PerSheet != nil || rule.AllowedFails != nil {
		ps := &PerSheetStatus{}
		if rule.AllowedFails != nil {
			ps.AllowedFails = *rule.AllowedFails
		}
		for _, s := range st.Sheets {
			switch s.Result {
			case ResultPass:
				ps.Passed++
			case ResultFail:
				ps.Failed++
			case ResultOpen:
				ps.Open++
			case ResultHidden, ResultUnknown:
				ps.Unknown++
			}
		}
		switch {
		case ps.Failed > ps.AllowedFails:
			ps.State = Missed
		case ps.Failed+ps.Open+ps.Unknown <= ps.AllowedFails && !more:
			ps.State = Reached
		case ps.Failed+ps.Unknown > ps.AllowedFails:
			// The sheets that cannot be told may be fails.
			ps.State = Unknown
		default:
			ps.State = Reachable
		}
		st.PerSheet = ps
		states = append(states, ps.State)
	}
	for _, g := range rule.Groups {
		name := g.Name
		gmin := g.Min
		t := totals(st.Sheets, func(s *SheetStatus) bool { return s.Group == name }, &gmin)
		incomplete := false
		for _, s := range st.Sheets {
			if s.Group == name && !s.Bonus && (s.Hidden || !s.Graded && !s.Closed && s.Max == nil) {
				incomplete = true
			}
		}
		t.State = settle(guard(t.State, incomplete), more || placeholders > 0, gmin.Unit)
		st.Groups = append(st.Groups, GroupStatus{Name: name, Totals: t})
		states = append(states, t.State)
	}
	st.State = overall(states)
	return st
}

// openLost is what a sheet can still add and what it lost: a graded sheet
// lost what it missed of its maximum; an ungraded one is open with its
// maximum; a closed one lost its maximum. Bonus sheets and hidden grades
// neither open nor lose anything.
func openLost(s SheetStatus) (float64, float64) {
	switch {
	case s.Bonus, s.Hidden:
		return 0, 0
	case s.Closed:
		if s.Max == nil {
			return 0, 0
		}
		return 0, *s.Max
	case s.Graded:
		if s.Max == nil {
			return 0, 0
		}
		return 0, round2(math.Max(0, *s.Max-*s.Achieved))
	case s.Max != nil:
		return *s.Max, 0
	}
	return 0, 0
}

// guard keeps "missed" from being claimed while an open sheet's maximum
// is unknown.
func guard(s State, incomplete bool) State {
	if incomplete && s == Missed {
		return Unknown
	}
	return s
}

// settle keeps a state that more sheets could change from being claimed:
// while more can come, falling short is not yet missed, and a share
// reached can still slip as the total grows (points reached stay reached).
func settle(s State, more bool, unit Unit) State {
	switch {
	case !more:
		return s
	case s == Missed:
		return Unknown
	case s == Reached && unit == Percent:
		return Reachable
	}
	return s
}

func overall(states []State) State {
	if len(states) == 0 {
		return Unknown
	}
	all := true
	unknown := false
	for _, s := range states {
		switch s {
		case Missed:
			return Missed
		case Unknown:
			unknown = true
		case Reached, Reachable, NoRule:
			// Decided by all and unknown below.
		}
		if s != Reached {
			all = false
		}
	}
	switch {
	case all:
		return Reached
	case unknown:
		return Unknown
	}
	return Reachable
}

func groupOf(groups []Group, title string) string {
	t := strings.ToLower(title)
	if t == "" {
		return ""
	}
	for _, g := range groups {
		for _, k := range g.Match {
			if strings.Contains(t, strings.ToLower(k)) {
				return g.Name
			}
		}
	}
	return ""
}

func sheetResult(s *SheetStatus, per *Min, failsCounted bool) string {
	switch {
	case s.Bonus:
		return ResultBonus
	case s.Hidden:
		return ResultHidden
	case s.Closed:
		return ResultFail
	case !s.Graded:
		return ResultOpen
	case per != nil && s.Required != nil:
		if *s.Achieved+eps >= *s.Required {
			return ResultPass
		}
		return ResultFail
	case per != nil:
		// A per-sheet minimum in points without a known maximum.
		if per.Unit == Points {
			if *s.Achieved+eps >= per.Value {
				return ResultPass
			}
			return ResultFail
		}
		return ResultUnknown
	case failsCounted && *s.Achieved <= 0:
		return ResultFail
	}
	return ResultPass
}

// totals adds up the sheets in a set against a minimum (nil: none).
func totals(sheets []SheetStatus, in func(*SheetStatus) bool, floor *Min) Totals {
	var t Totals
	for i := range sheets {
		s := &sheets[i]
		if !in(s) {
			continue
		}
		if s.Bonus {
			if s.Achieved != nil {
				t.Bonus += *s.Achieved
				t.Achieved += *s.Achieved
			}
			continue
		}
		if s.Achieved != nil {
			t.Achieved += *s.Achieved
		}
		if s.Max != nil {
			t.Total += *s.Max
		}
		t.Open += s.Open
		t.Lost += s.Lost
	}
	t.Achieved, t.Bonus, t.Lost, t.Open, t.Total = round2(t.Achieved), round2(t.Bonus), round2(t.Lost), round2(t.Open), round2(t.Total)
	if floor == nil {
		t.State = NoRule
		return t
	}
	req := floor.Value
	if floor.Unit == Percent {
		if t.Total <= 0 {
			t.State = Unknown
			return t
		}
		req = t.Total * floor.Value / 100
	}
	// The state compares against the required points as shown, so "needed
	// 0" and "reached" never disagree.
	req = round2(req)
	t.Required = ptr(req)
	t.Needed = ptr(round2(math.Max(0, req-t.Achieved)))
	switch {
	case t.Achieved+eps >= req:
		t.State = Reached
	case t.Achieved+t.Open+eps >= req:
		t.State = Reachable
	default:
		t.State = Missed
	}
	return t
}
