// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"errors"
	"strings"
	"testing"
)

// A stored rule with a field this version does not read is refused with
// ErrUnknownField: dropping it would count the sheets under another rule.
func TestParseRefusesUnknownField(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{"combined":{"value":50,"unit":"percent"},"future":1}`,
		`{"groups":[{"name":"A","match":["a"],"min":{"value":1,"unit":"points"},"weight":2}]}`,
		`{"sheetQuizzes":{"allowedMisses":1,"strict":true}}`,
	} {
		_, err := Parse([]byte(raw))
		if !errors.Is(err, ErrUnknownField) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if _, err := Parse([]byte(`{"combined":{"value":50,"unit":"percent"}} {}`)); err == nil {
		t.Error("trailing data parsed")
	}
}

// A host's group by course, part or exercise type, and a per-sheet group
// minimum, survive Parse and Normalize.
func TestParseHostFields(t *testing.T) {
	t.Parallel()
	r, err := Parse([]byte(`{"groups":[
		{"name":"Part 1","match":[],"courses":[12,40],"min":{"value":50,"unit":"percent"}},
		{"name":"Part 2","part":" Lecture B ","min":{"value":50,"unit":"percent"}},
		{"name":"Theory","exerciseType":"theory","min":{"value":5,"unit":"points"},"each":true}],
		"sheetQuizzes":{"allowedMisses":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	g := r.Groups
	if len(g[0].Courses) != 2 || g[1].Part != "Lecture B" || g[2].ExerciseType != TypeTheory || !g[2].Each ||
		r.SheetQuizzes == nil || r.SheetQuizzes.AllowedMisses != 2 {
		t.Errorf("%+v", r)
	}
	// A rule of only the quiz condition is a rule.
	if _, err := Parse([]byte(`{"sheetQuizzes":{"allowedMisses":0}}`)); err != nil {
		t.Error(err)
	}
	pts := Min{Value: 1, Unit: Points}
	bad := []struct {
		rule Rule
		want string
	}{
		{Rule{Groups: []Group{{Name: "A", Courses: []int64{0}, Min: pts}}}, `group "A": a course id is positive`},
		{Rule{Groups: []Group{{Name: "A", Courses: make([]int64, 21), Min: pts}}}, `group "A": at most 20 courses`},
		{Rule{Groups: []Group{{Name: "A", Part: strings.Repeat("x", 81), Min: pts}}}, `group "A": a part of 1 to 80 characters`},
		{Rule{Groups: []Group{{Name: "A", ExerciseType: "art", Min: pts}}}, `group "A": no exercise type "art"`},
		{Rule{SheetQuizzes: &SheetQuizzes{AllowedMisses: 61}}, "quizzes that may be missed: 0 to 60"},
	}
	for _, c := range bad {
		if _, err := c.rule.Normalize(); err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v, want %q", c.rule, err, c.want)
		}
	}
}

// A sheet goes to the group of its course first, then of its section's
// exercise type, then by keyword; a group by course or type never takes a
// sheet by its title.
func TestGroupByCourseAndType(t *testing.T) {
	t.Parallel()
	rule := &Rule{Groups: []Group{
		{Name: "Other course", Courses: []int64{40}, Match: []string{"Sheet"}, Min: Min{Value: 1, Unit: Points}},
		{Name: "Lab", ExerciseType: TypeLab, Min: Min{Value: 1, Unit: Points}},
		{Name: "Theory", Match: []string{"theo"}, Min: Min{Value: 1, Unit: Points}},
	}}
	st := Compute(rule, []Sheet{
		{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(5), CourseID: 12, Type: TypeLab},
		{ID: 2, Title: "Sheet 2 theo", Max: f(10), Achieved: f(5), CourseID: 12},
		{ID: 3, Title: "Sheet 3", Max: f(10), Achieved: f(5), CourseID: 40},
	})
	want := map[int64]string{1: "Lab", 2: "Theory", 3: "Other course"}
	for _, s := range st.Sheets {
		if s.Group != want[s.ID] {
			t.Errorf("sheet %d: group %q, want %q", s.ID, s.Group, want[s.ID])
		}
	}
}

// A group whose minimum holds for each sheet is missed once one sheet
// falls short, though the sum would be enough.
func TestGroupEach(t *testing.T) {
	t.Parallel()
	rule := &Rule{ExpectedSheets: n(2), Groups: []Group{{Name: "All", Match: []string{"Sheet"}, Min: Min{Value: 50, Unit: Percent}, Each: true}}}
	st := Compute(rule, []Sheet{
		{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(10)},
		{ID: 2, Title: "Sheet 2", Max: f(10), Achieved: f(4)},
	})
	if st.Groups[0].State != Missed || st.State != Missed || st.Sheets[1].Result != ResultFail {
		t.Errorf("%+v", st)
	}
	st = Compute(rule, []Sheet{
		{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(5)},
		{ID: 2, Title: "Sheet 2", Max: f(10)},
	})
	if st.Groups[0].State != Reachable {
		t.Errorf("open: %+v", st.Groups[0])
	}
	st = Compute(rule, []Sheet{
		{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(5)},
		{ID: 2, Title: "Sheet 2", Max: f(10), Achieved: f(6)},
	})
	if st.Groups[0].State != Reached || st.State != Reached {
		t.Errorf("all passed: %+v", st)
	}
	st = Compute(rule, []Sheet{
		{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(5)},
		{ID: 2, Title: "Sheet 2", Max: f(10), Hidden: true},
	})
	if st.Groups[0].State != Unknown {
		t.Errorf("hidden: %+v", st.Groups[0])
	}
}

// The quiz condition is not read from Moodle: the points alone never make
// the admission reached.
func TestSheetQuizzesStayUnknown(t *testing.T) {
	t.Parallel()
	rule := &Rule{Combined: &Min{Value: 5, Unit: Points}, SheetQuizzes: &SheetQuizzes{AllowedMisses: 1}}
	st := Compute(rule, []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(10)}})
	if st.State != Unknown || st.SheetQuizzes == nil || st.SheetQuizzes.State != Unknown || st.SheetQuizzes.AllowedMisses != 1 {
		t.Errorf("%+v", st)
	}
	st = Compute(&Rule{SheetQuizzes: &SheetQuizzes{}}, []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(10)}})
	if st.State != Unknown {
		t.Errorf("quizzes only: %+v", st)
	}
}

// A group by course, part or type that takes no sheet says why.
func TestGroupWithoutSheetsNote(t *testing.T) {
	t.Parallel()
	rule := &Rule{Groups: []Group{
		{Name: "Part B", Part: "Lecture B", Min: Min{Value: 1, Unit: Points}},
		{Name: "Lab", ExerciseType: TypeLab, Min: Min{Value: 1, Unit: Points}},
	}}
	st := Compute(rule, []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(5), CourseID: 12}})
	if st.Groups[0].State != Unknown || !strings.Contains(st.Groups[0].Note, "course") ||
		st.Groups[1].State != Unknown || !strings.Contains(st.Groups[1].Note, "section") {
		t.Errorf("%+v", st.Groups)
	}
}

// The exercise type a section name gives.
func TestExerciseTypeOf(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Theoretische Aufgaben":                   TypeTheory,
		"Theory exercises":                        TypeTheory,
		"Praktische Übungen":                      TypePractical,
		"Programming assignments":                 TypePractical,
		"Praktikum":                               TypeLab,
		"Lab":                                     TypeLab,
		"Week 2":                                  "",
		"Labyrinth":                               "",
		"Theoretische Aufgaben und das Praktikum": "",
	} {
		if got := ExerciseTypeOf(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
