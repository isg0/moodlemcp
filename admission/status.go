// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Moodle grades an assignment as a whole; a sheet whose tasks are
// assignments of their own has the tasks' points (tasks.go).

package admission

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

// Sheet is one exercise sheet with its points: Max and Achieved are nil
// when unknown; Achieved set means graded. Hidden: the sheet may be graded
// but the grade is hidden from the user, so its points are unknown.
// Closed: not graded, not handed in, and its cut-off has passed: it adds
// nothing and its maximum is lost. Scale: graded on a scale (Pass, Fail),
// whose value is a position on the scale and no points; its result is
// unknown.
type Sheet struct {
	ID       int64
	Title    string
	Max      *float64
	Achieved *float64
	Hidden   bool
	Closed   bool
	Scale    bool
	// CourseID is the Moodle course of the sheet (0: unknown); Type is
	// the exercise type its Moodle section names (ExerciseTypeOf), if any.
	CourseID int64
	Type     string
	// Partial: some tasks are graded, some with a maximum are not; their
	// maximum is Pending, still open, and Achieved the points so far.
	Partial bool
	Pending float64
	// Tasks are the sheet's tasks when each is an assignment of its own.
	Tasks []Task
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
	// ResultNotHandedIn: closed without a submission where no per-sheet
	// minimum or allowed fails exist (no rule to fail): its points are
	// lost, nothing more.
	ResultNotHandedIn = "not_handed_in"
	// ResultHidden: the grade is hidden from the user.
	ResultHidden = "hidden"
	// ResultUnknown: graded on a scale, or graded while a percent minimum
	// cannot be checked without the sheet's known maximum (none, or only
	// an estimate).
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
	// Closed: not handed in before the cut-off; lost, result fail under
	// a per-sheet minimum or allowed fails, else not_handed_in.
	Closed bool `json:"closed,omitempty"`
	// Scale: graded on a scale, no points; result unknown.
	Scale    bool     `json:"scale,omitempty"`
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
	// is hidden) or unknown (a scale, or graded without a known maximum
	// against a percent minimum).
	Result string `json:"result"`
	// Partial: some tasks are graded, some are open (Open is their
	// maximum); Tasks are the sheet's tasks with their points.
	Partial bool   `json:"partial,omitempty"`
	Tasks   []Task `json:"tasks,omitempty"`
	// origin is the sheet's course and type, for its group.
	origin Sheet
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
	// Note says why the state is unknown when no sheet matches the group.
	Note string `json:"note,omitempty"`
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
	// SheetQuizzes is the per-sheet quiz condition when the rule has one.
	SheetQuizzes *QuizStatus `json:"sheetQuizzes,omitempty"`
}

// QuizStatus is the per-sheet quiz condition. The quiz results are not
// read, so its state is always unknown.
type QuizStatus struct {
	AllowedMisses int   `json:"allowedMisses"`
	State         State `json:"state"`
}

var (
	reTracker = regexp.MustCompile(`(?i)(zulassung|übungsschein|uebungsschein|praktikumsschein|schein erreicht|vorrechnen|anmeldung|admission|registration)`)
	// A numbered sheet ("Übungsblatt 4 (zulassungsrelevant)", "Sheet 7:
	// Image Registration") is a sheet with points, whatever its title says.
	// "set" stands alone ("Problem set 3"), never ends a word ("Dataset 3");
	// the other words may end a compound ("Übungsblatt 4").
	reNumberedSheet = regexp.MustCompile(`(?i)(?:blatt|zettel|serie|sheet|assignment|homework|hausaufgabe|übung|uebung|exercise|(?:^|[^\p{L}])set)\s*(?:nr\.?\s*)?\d`)
	// A bonus word starts the title or a word ("Bonusblatt", "Blatt 13
	// (Bonus)") or ends a compound ("Übungsbonus", "Klausurbonus").
	reBonus = regexp.MustCompile(`(?i)(?:^|[^\p{L}])bonus|bonus(?:$|[^\p{L}])`)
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

// The grade-item name rules.
var (
	// "Example sheet" is no exam, nor is "Homework 3: Exam questions".
	reExam = regexp.MustCompile(`(?i)klausur|prüfung|pruefung|\b(?:exam(?:s|en|ination)?|final|resit|retake)\b`)
	// Nor is a session about the exam: a review, a question time, an
	// office hour, a revision course, its minutes or its rules.
	reNotExam = regexp.MustCompile(`(?i)probe|altklausur|mock|practice|sample|prep|zulassung|vorleistung|anmeld|abmeld|einsicht|vorbereitung|übung|uebung|blatt|quiz|admission|registr|homework|assignment|sheet|exercise|` +
		`review|inspection|besprechung|fragestunde|(?:^|[^\p{L}])fragen?(?:[^\p{L}]|$)|question|q\s*(?:&|\+|und|and)\s*a\b|sprechstunde|office.?hour|repetitorium|tutorium|protokoll|rules|regeln|regulation|info`)
)

// Grade item roles.
const (
	RoleBonus = "bonus"
	RoleExam  = "exam"
)

// GradeItemRole tells what a grade item counts for from its name: bonus
// points (RoleBonus, the same names IsBonus takes for a bonus sheet), the
// module exam (RoleExam), or "" when the name does not tell. A mock exam,
// an exam registration or an exercise sheet is no exam.
func GradeItemRole(name string) string {
	switch {
	case IsBonus(name):
		return RoleBonus
	case reExam.MatchString(name) && !reNotExam.MatchString(name) && !reNumberedSheet.MatchString(name):
		return RoleExam
	}
	return ""
}

// IsExam tells the module exam from an exercise sheet: a numbered sheet
// ("Blatt 3: Klausuraufgaben") is a sheet, whatever its title says.
func IsExam(title string) bool { return GradeItemRole(title) == RoleExam }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func ptr[T any](v T) *T { return &v }

const eps = 1e-9

// Compute returns the status of the sheets under a rule; a nil rule gives
// the points only (state no_rule).
func Compute(rule *Rule, sheets []Sheet) Status {
	st := Status{Groups: []GroupStatus{}, Sheets: []SheetStatus{}, Excluded: []string{}}
	estimate := estimateMax(sheets)
	counted := 0
	for _, s := range sheets {
		if IsTracker(s.Title) || IsExam(s.Title) {
			st.Excluded = append(st.Excluded, s.Title)
			continue
		}
		ss := sheetStatus(s, estimate)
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
		st.Estimated = st.Estimated || s.Estimated
		st.Incomplete = st.Incomplete || unknownPoints(s)
		if rule == nil {
			s.Result = sheetResult(s, nil, false)
			continue
		}
		s.Group = groupOf(rule.Groups, s.origin, s.Title)
		per := rule.PerSheet
		if g := groupNamed(rule.Groups, s.Group); g != nil && g.Each {
			per = &g.Min
		}
		if per != nil && !s.Bonus && s.Max != nil {
			req := per.Value
			if per.Unit == Percent {
				req = *s.Max * per.Value / 100
			}
			s.Required = ptr(round2(req))
		}
		s.Result = sheetResult(s, per, rule.AllowedFails != nil)
	}
	if rule == nil {
		st.Combined = totals(st.Sheets, func(*SheetStatus) bool { return true }, nil)
		st.State = NoRule
		return st
	}
	// Without the number of sheets in the term more sheets can come; with
	// it, sheets not published yet count with an estimated maximum. Either
	// way falling short is not yet missed.
	more := rule.ExpectedSheets == nil
	unsure := more || placeholders > 0
	var states []State
	st.Combined = totals(st.Sheets, func(*SheetStatus) bool { return true }, rule.Combined)
	if rule.Combined != nil {
		st.Combined.State = settle(guard(st.Combined.State, st.Incomplete), unsure, rule.Combined.Unit)
		states = append(states, st.Combined.State)
	}
	if rule.PerSheet != nil || rule.AllowedFails != nil {
		st.PerSheet = perSheet(st.Sheets, rule.AllowedFails, more)
		states = append(states, st.PerSheet.State)
	}
	for _, g := range rule.Groups {
		gs := groupStatus(st.Sheets, g, unsure)
		st.Groups = append(st.Groups, gs)
		states = append(states, gs.State)
	}
	st.State = overall(states)
	// The quizzes are not read: with them in the rule the points alone
	// never make the admission reached.
	if rule.SheetQuizzes != nil {
		st.SheetQuizzes = &QuizStatus{AllowedMisses: rule.SheetQuizzes.AllowedMisses, State: Unknown}
		if st.State == Reached || len(states) == 0 {
			st.State = Unknown
		}
	}
	return st
}

// estimateMax is the average known maximum of the sheets with points, to
// stand in for unknown ones; nil when none is known.
func estimateMax(sheets []Sheet) *float64 {
	var sum float64
	var n int
	for _, s := range sheets {
		if IsTracker(s.Title) || IsExam(s.Title) || IsBonus(s.Title) || s.Scale || s.Max == nil || *s.Max <= 0 {
			continue
		}
		sum += *s.Max
		n++
	}
	if n == 0 {
		return nil
	}
	return ptr(round2(sum / float64(n)))
}

// sheetStatus is a sheet as the status counts it, before the rule.
func sheetStatus(s Sheet, estimate *float64) SheetStatus {
	ss := SheetStatus{ID: s.ID, Title: s.Title, Bonus: IsBonus(s.Title), Hidden: s.Hidden, Scale: s.Scale,
		Graded: s.Achieved != nil && !s.Hidden && !s.Partial, Max: s.Max, origin: Sheet{CourseID: s.CourseID, Type: s.Type},
		Partial: s.Partial && s.Achieved != nil && !s.Hidden && !s.Scale, Tasks: s.Tasks}
	ss.Closed = s.Closed && !ss.Graded && !s.Hidden
	switch {
	case ss.Scale:
		// A scale's value is a position on the scale, not points.
		ss.Max = nil
	case ss.Graded, ss.Partial:
		ss.Achieved = s.Achieved
	}
	if ss.Max == nil && !ss.Bonus && !ss.Scale && estimate != nil {
		ss.Max, ss.Estimated = estimate, true
	}
	ss.Open, ss.Lost = openLost(ss)
	if ss.Partial {
		ss.Open, ss.Lost = partialOpenLost(ss, s.Pending)
	}
	return ss
}

// partialOpenLost is what a partly graded sheet can still add (the
// maximum of its ungraded tasks, at most what its maximum leaves) and
// what its graded tasks lost.
func partialOpenLost(s SheetStatus, pending float64) (float64, float64) {
	if s.Bonus {
		return 0, 0
	}
	if s.Max == nil || s.Estimated {
		return round2(pending), 0
	}
	open := math.Min(pending, math.Max(0, *s.Max-*s.Achieved))
	return round2(open), round2(math.Max(0, *s.Max-*s.Achieved-open))
}

// unknownPoints tells a counted sheet whose points cannot be told: a
// hidden grade, a scale, or an open sheet without a known or estimated
// maximum.
func unknownPoints(s *SheetStatus) bool {
	return !s.Bonus && (s.Hidden || s.Scale || !s.Graded && !s.Partial && !s.Closed && s.Max == nil)
}

// perSheet counts the sheets against the per-sheet minimum.
func perSheet(sheets []SheetStatus, allowedFails *int, more bool) *PerSheetStatus {
	ps := &PerSheetStatus{}
	if allowedFails != nil {
		ps.AllowedFails = *allowedFails
	}
	for _, s := range sheets {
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
	return ps
}

// The notes that say why a group's state is unknown.
const (
	noSheetNote       = "no sheet title holds one of this group's keywords"
	noCourseSheetNote = "no sheet comes from this group's courses"
	noTypeSheetNote   = "no sheet lies in a section that names this group's exercise type"
)

// groupStatus is one group of the rule. A group no sheet matches is
// unknown: its keywords, courses or type may not fit the sheets.
func groupStatus(sheets []SheetStatus, g Group, unsure bool) GroupStatus {
	name, gmin := g.Name, g.Min
	if g.Each {
		// Every sheet of the group must reach the minimum.
		t := totals(sheets, func(s *SheetStatus) bool { return s.Group == name }, nil)
		t.State = eachState(sheets, name, unsure)
		if !slices.ContainsFunc(sheets, func(s SheetStatus) bool { return s.Group == name }) {
			return GroupStatus{Name: name, Totals: Totals{State: Unknown}, Note: noMatchNote(g)}
		}
		return GroupStatus{Name: name, Totals: t}
	}
	t := totals(sheets, func(s *SheetStatus) bool { return s.Group == name }, &gmin)
	incomplete, matched := false, false
	for i := range sheets {
		if s := &sheets[i]; s.Group == name {
			matched = true
			incomplete = incomplete || unknownPoints(s)
		}
	}
	if !matched {
		t.State = Unknown
		return GroupStatus{Name: name, Totals: t, Note: noMatchNote(g)}
	}
	t.State = settle(guard(t.State, incomplete), unsure, gmin.Unit)
	return GroupStatus{Name: name, Totals: t}
}

// openLost is what a sheet can still add and what it lost: a graded sheet
// lost what it missed of its maximum; an ungraded one is open with its
// maximum; a closed one lost its maximum. Bonus sheets and hidden grades
// neither open nor lose anything.
func openLost(s SheetStatus) (float64, float64) {
	switch {
	case s.Bonus, s.Hidden, s.Scale:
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

// noMatchNote says why no sheet went to a group.
func noMatchNote(g Group) string {
	switch {
	case g.ByOrigin():
		return noCourseSheetNote
	case g.ByType():
		return noTypeSheetNote
	}
	return noSheetNote
}

// groupNamed is the rule's group of that name, nil for none.
func groupNamed(groups []Group, name string) *Group {
	if name == "" {
		return nil
	}
	for i := range groups {
		if groups[i].Name == name {
			return &groups[i]
		}
	}
	return nil
}

// eachState is the state of a group whose minimum holds for each sheet:
// missed once a sheet failed, unknown while a sheet's result cannot be
// told, reached when all passed and no more come.
func eachState(sheets []SheetStatus, name string, more bool) State {
	open, unknown := more, false
	for _, s := range sheets {
		if s.Group != name || s.Bonus {
			continue
		}
		switch s.Result {
		case ResultFail:
			return Missed
		case ResultOpen:
			open = true
		case ResultHidden, ResultUnknown:
			unknown = true
		}
	}
	switch {
	case unknown:
		return Unknown
	case open:
		return Reachable
	}
	return Reached
}

// groupOf is the group of a sheet: the group of its own Moodle course
// first, then the group of its section's exercise type, then by the
// keywords of its title. A group by course or part takes no sheet of a
// known course by its title, and a group by type no sheet with a type,
// so two lectures whose sheets are both named "Blatt 1" each count only
// their own.
func groupOf(groups []Group, o Sheet, title string) string {
	if o.CourseID != 0 {
		for _, g := range groups {
			if slices.Contains(g.Courses, o.CourseID) {
				return g.Name
			}
		}
	}
	if o.Type != "" {
		for _, g := range groups {
			if g.ExerciseType == o.Type {
				return g.Name
			}
		}
	}
	t := strings.ToLower(title)
	if t == "" {
		return ""
	}
	for _, g := range groups {
		if o.CourseID != 0 && g.ByOrigin() || o.Type != "" && g.ByType() {
			continue
		}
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
	case s.Closed && per == nil && !failsCounted:
		return ResultNotHandedIn
	case s.Closed:
		return ResultFail
	case s.Scale:
		return ResultUnknown
	case s.Partial:
		return partialResult(s, per, failsCounted)
	case !s.Graded:
		return ResultOpen
	case per != nil && s.Required != nil && (!s.Estimated || per.Unit != Percent):
		if *s.Achieved+eps >= *s.Required {
			return ResultPass
		}
		return ResultFail
	case per != nil:
		// A per-sheet minimum in points needs no maximum; a percent one
		// cannot be checked against an unknown or estimated maximum.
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
