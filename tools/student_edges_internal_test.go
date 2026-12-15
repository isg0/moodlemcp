// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/admission"
	"github.com/isg0/moodlemcp/moodle"
)

func f64(v float64) *float64 { return &v }

// sheetsByTitle runs sheetsOf and indexes the sheets by title.
func sheetsByTitle(items []moodle.GradeItem, assigns map[int64]moodle.Assignment, quizzes bool) map[string]admission.Sheet {
	sheets, _ := sheetsOf(12, items, assigns, map[int64]bool{}, nil, nil, quizzes, time.UTC)
	out := map[string]admission.Sheet{}
	for _, s := range sheets {
		out[s.Title] = s
	}
	return out
}

// The maximum of a sheet: the grade item's range (less its minimum)
// first, the assignment's grade when the item has none, none when both
// are missing or the range is empty. Quiz items count when asked, other
// modules never; an assignment without points and without a grade item
// is no sheet.
func TestSheetMaximums(t *testing.T) {
	t.Parallel()
	mod := func(id, inst int64, module, name string, lo, hi *float64) moodle.GradeItem {
		return moodle.GradeItem{ID: id, ItemName: name, ItemType: "mod", ItemModule: module, ItemInstance: inst, GradeMin: lo, GradeMax: hi}
	}
	items := []moodle.GradeItem{
		mod(1, 61, "assign", "Ranged", f64(2), f64(10)),
		mod(2, 62, "assign", "Item without max", nil, nil),
		mod(3, 0, "assign", "Nothing anywhere", nil, nil),
		mod(4, 0, "assign", "Empty range", f64(5), f64(5)),
		mod(5, 71, "quiz", "Quiz", nil, f64(3)),
		mod(6, 81, "forum", "Forum", nil, f64(3)),
	}
	assigns := map[int64]moodle.Assignment{
		61: {ID: 61, Course: 12, Name: "Ranged", Grade: 20},
		62: {ID: 62, Course: 12, Name: "Item without max", Grade: 15},
		1:  {ID: 1, Course: 12, Name: "No item", Grade: 7},
		64: {ID: 64, Course: 12, Name: "No points", Grade: 0},
	}
	got := sheetsByTitle(items, assigns, true)
	for title, want := range map[string]float64{"Ranged": 8, "Item without max": 15, "Quiz": 3, "No item": 7} {
		if s, ok := got[title]; !ok || s.Max == nil || *s.Max != want {
			t.Errorf("%s: %+v, want max %v", title, s, want)
		}
	}
	for _, title := range []string{"Nothing anywhere", "Empty range"} {
		if s, ok := got[title]; !ok || s.Max != nil {
			t.Errorf("%s: %+v, want no max", title, s)
		}
	}
	for _, title := range []string{"Forum", "No points"} {
		if _, ok := got[title]; ok {
			t.Errorf("%s is a sheet", title)
		}
	}
	// A sheet of an assignment without a grade item never takes the id of
	// a grade item.
	if s := got["No item"]; s.ID != -1 || got["Ranged"].ID != 1 {
		t.Errorf("ids %d and %d", s.ID, got["Ranged"].ID)
	}
	if _, ok := sheetsByTitle(items, assigns, false)["Quiz"]; ok {
		t.Error("a quiz counts without includeQuizzes")
	}
}

// A grade item with a negative minimum and a maximum of 0 adds no points.
func TestLeftOutReasonNeedsAPositiveMaximum(t *testing.T) {
	t.Parallel()
	if leftOutReason(moodle.GradeItem{ItemName: "Sheet", GradeMin: f64(-1), GradeMax: f64(0)}) != leftRange {
		t.Error("max 0 adds points")
	}
	if why := leftOutReason(moodle.GradeItem{ItemName: "Sheet", GradeMin: f64(0), GradeMax: f64(10)}); why != "" {
		t.Errorf("max 10 adds no points: %s", why)
	}
}

// A running extension, also one ending exactly now, keeps a sheet open.
func TestNotHandedInWithExtension(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	withExt := func(ext int64) moodle.StatusWithSummary {
		return *status(t, `{"lastattempt":{"extensionduedate":`+strconv.FormatInt(ext, 10)+`}}`)
	}
	for _, ext := range []int64{now.Unix(), now.Unix() + 3600} {
		if notHandedIn(withExt(ext), now) {
			t.Errorf("extension until %d counts as lost", ext-now.Unix())
		}
	}
	if !notHandedIn(withExt(now.Unix()-1), now) {
		t.Error("an expired extension keeps the sheet open")
	}
}

// Ungraded assignments become closed candidates only once a cut-off has
// passed; graded ones never.
func TestClosedCandidates(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	n := now.Unix()
	cs := []moodle.Course{{ID: 12}}
	items := [][]moodle.GradeItem{{{ItemModule: "assign", ItemInstance: 1, GradeRaw: f64(3)}}}
	assigns := map[int64]moodle.Assignment{
		1: {ID: 1, Course: 12, CutoffDate: n - 10},
		2: {ID: 2, Course: 12, CutoffDate: 0},
		3: {ID: 3, Course: 12, CutoffDate: n},
		4: {ID: 4, Course: 12, CutoffDate: n - 10},
	}
	got := closedCandidates(cs, items, []error{nil}, assigns, now)
	if len(got) != 1 || got[0].ID != 4 {
		t.Errorf("candidates %v, want only 4", got)
	}
}

// The concise sheet list keeps what is open or failed, the groups of a
// rule always reach the answer.
func TestFillAdmissionConcise(t *testing.T) {
	t.Parallel()
	st := admission.Status{State: admission.State("open"),
		Groups: []admission.GroupStatus{{Name: "A"}},
		Sheets: []admission.SheetStatus{
			{ID: 1, Title: "Passed", Graded: true, Result: admission.ResultPass},
			{ID: 2, Title: "Failed", Graded: true, Result: admission.ResultFail},
			{ID: 3, Title: "Open", Result: admission.ResultOpen},
		}}
	var ac admissionCourse
	fillAdmission(&ac, &admission.Rule{}, st, map[int64]*stamp{}, false)
	var titles []string
	for _, s := range ac.Sheets {
		titles = append(titles, s.Title)
	}
	if strings.Join(titles, ",") != "Failed,Open" {
		t.Errorf("concise sheets %v", titles)
	}
	if len(ac.Groups) != 1 {
		t.Errorf("groups %v", ac.Groups)
	}
}

// The summary sentence counts graded, open, hidden and closed sheets.
func TestAdmissionSummaryCounts(t *testing.T) {
	t.Parallel()
	st := admission.Status{State: admission.State("open"), Sheets: []admission.SheetStatus{
		{Graded: true}, {Graded: true}, {}, {Hidden: true}, {Closed: true}, {Closed: true}, {Bonus: true},
	}}
	s := admissionSummary(st, false)
	for _, want := range []string{"on 2 graded sheets", "open on 1 sheets", "2 sheets closed without a submission", "1 sheets with a hidden grade"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q lacks %q", s, want)
		}
	}
	st.Sheets = []admission.SheetStatus{{Graded: true}}
	s = admissionSummary(st, false)
	if strings.Contains(s, "closed") || strings.Contains(s, "hidden") {
		t.Errorf("no closed or hidden sheet: %q", s)
	}
	st.Sheets = []admission.SheetStatus{{Closed: true}}
	if s = admissionSummary(st, false); !strings.Contains(s, "1 sheet closed without a submission (its points are lost)") {
		t.Errorf("one closed sheet: %q", s)
	}
}
