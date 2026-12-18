// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// Dates in section names at the edges of what is read: the first of a
// month, one-digit months, week 1 and 53, the years 2000 and 2099, a date
// glued to a word, and a calendar week that runs into a date.
func TestNameRangeEdges(t *testing.T) {
	t.Parallel()
	ref := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)
	for name, want := range map[string]string{
		"1. November":  "2026-11-01 2026-11-01",
		"01.12.":       "2026-12-01 2026-12-01",
		"Termin 12.1.": "2027-01-12 2027-01-12",
		"KW 1":         "2027-01-04 2027-01-10",
		"KW 1/2027":    "2027-01-04 2027-01-10",
		"KW 53":        "2026-12-28 2027-01-03",
		"KW 2/2000":    "2000-01-10 2000-01-16",
		"KW 2/2099":    "2099-01-05 2099-01-11",
		"2000-05-01":   "2000-05-01 2000-05-01",
		"1.5.2099":     "2099-05-01 2099-05-01",
		"KW45-12.11.":  "2026-11-02 2026-11-12",
		"Grammar 12":   "",
		"123.11.":      "",
		"KW 2/1999":    "",
		"1.5.2100":     "",
	} {
		d, ok := nameRange(name, ref, time.UTC)
		got := ""
		if ok {
			got = d.from.Format(time.DateOnly) + " " + d.to.Format(time.DateOnly)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// A date without a year counts from the course start; with no start
// known, from half a year before now. A weekly course without a start
// has no week dates.
func TestSectionDatesReference(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC)
	start := time.Date(2026, time.October, 13, 0, 0, 0, 0, time.UTC).Unix()
	sec := moodle.Section{Name: "Exam 15.5.", Section: 3}
	for _, c := range []struct {
		what string
		info *moodle.CourseInfo
		want string
	}{
		{"no details", nil, "2026-05-15"},
		{"no start", &moodle.CourseInfo{}, "2026-05-15"},
		{"start", &moodle.CourseInfo{StartDate: start}, "2027-05-15"},
	} {
		d, ok := datesOf(sec, c.info, now, time.UTC)
		if !ok || d.from.Format(time.DateOnly) != c.want {
			t.Errorf("%s: %v %v, want %s", c.what, d.from, ok, c.want)
		}
	}
	if d, ok := datesOf(moodle.Section{Name: "Week", Section: 1}, &moodle.CourseInfo{Format: "weeks"}, now, time.UTC); ok {
		t.Errorf("a weekly course without a start has week dates: %v", d)
	}
}

// Old numeric profile zones at the ends of Moodle's range, and zone names
// holding the letters and digits at the ends of the allowed runes.
func TestZoneEdges(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"-12": "Etc/GMT+12", "14": "Etc/GMT-14", "-13": "", "15": ""} {
		z, _, _, ok := legacyZone(in)
		if z != want || ok != (want != "") {
			t.Errorf("legacyZone(%q) = %q %v, want %q", in, z, ok, want)
		}
	}
	for in, want := range map[string]string{
		"Europe/Paris": "Europe/Paris", "Asia/Tokyo": "Asia/Tokyo", "America/New_York": "America/New_York",
		"9.5": "Australia/Darwin", "UTC+9": "Etc/GMT-9", "Etc/GMT-9": "Etc/GMT-9", "Europe/Zurich": "Europe/Zurich", "America/Mazatlan": "America/Mazatlan",
	} {
		loc, ok := zoneOf(in)
		if !ok || loc.String() != want {
			t.Errorf("zoneOf(%q) = %v %v, want %s", in, loc, ok, want)
		}
	}
	// A padded offset of exactly 64 characters is still read; 65 are not.
	if loc, ok := zoneOf(strings.Repeat("0", 63) + "5"); !ok || loc.String() != "Etc/GMT-5" {
		t.Errorf("64 characters: %v %v", loc, ok)
	}
	if _, ok := zoneOf(strings.Repeat("0", 64) + "5"); ok {
		t.Error("65 characters read")
	}
	if s := signed(0); s != "+0" {
		t.Errorf("signed(0) = %q", s)
	}
}

// Semester labels at the ends of the century range.
func TestSemesterEdges(t *testing.T) {
	t.Parallel()
	if s := (semester{winter: true, year: 2009}).String(); s != "WiSe 2009/10" {
		t.Errorf("winter 2009: %q", s)
	}
	for in, want := range map[string]string{"SoSe 2000": "SoSe 2000", "WS00": "WiSe 2000/01", "SoSe 2099": "SoSe 2099", "SoSe 2100": ""} {
		got, ok := parseSemester(in)
		if ok != (want != "") || ok && got.String() != want {
			t.Errorf("%q: %v %v, want %q", in, got, ok, want)
		}
	}
}

// A text that links the user's own profile first and another person's
// later still links another person.
func TestOtherProfileLooksAtEveryLink(t *testing.T) {
	t.Parallel()
	s := `<a href="https://m.invalid/user/view.php?id=7">me</a> and <a href="https://m.invalid/user/view.php?id=8">Bo</a>`
	if !otherProfile(s, "7") {
		t.Error("the second link was not seen")
	}
	if otherProfile(`user/view.php?id=7 user/profile.php?course=2&amp;id=7`, "7") {
		t.Error("the user's own links count as another person")
	}
}

// A clipped text's JSON form fits the size it was clipped to, and a text
// that fits exactly is kept whole.
func TestClipJSONTextFits(t *testing.T) {
	t.Parallel()
	s := strings.Repeat(`ab"c\é`, 50)
	for _, n := range []int{10, 57, 100, 299} {
		got := clipJSONText(s, n)
		raw, _ := json.Marshal(got)
		if len(raw) > n || !strings.HasPrefix(s, got) {
			t.Errorf("n %d: %d bytes", n, len(raw))
		}
		if len(raw) < n-6 {
			t.Errorf("n %d: cut too much (%d bytes)", n, len(raw))
		}
	}
	whole, _ := json.Marshal(s)
	if got := clipJSONText(s, len(whole)); got != s {
		t.Errorf("a text of exactly n bytes lost %d bytes", len(s)-len(got))
	}
}

// The generic answer: exactly the raw limit is read, one byte more is
// refused; a cleaned answer exactly at the budget comes back whole.
func TestGenericAnswerEdges(t *testing.T) {
	t.Parallel()
	pad := func(n int) json.RawMessage {
		return json.RawMessage(`{"x":"` + strings.Repeat("a", n-8) + `"}`)
	}
	if _, err := genericAnswer("f", pad(maxCallRawBytes), "tok", 7, 2*maxCallRawBytes, nil); err != nil {
		t.Errorf("exactly the raw limit: %v", err)
	}
	if _, err := genericAnswer("f", pad(maxCallRawBytes+1), "tok", 7, 2*maxCallRawBytes, nil); !errors.Is(err, errCallTooLarge) {
		t.Errorf("one byte over the raw limit: %v", err)
	}
	raw := pad(5000)
	out, err := genericAnswer("f", raw, "tok", 7, 5000+callHeadroom, nil)
	if err != nil || out["truncated"] != nil || out["result"] == nil {
		t.Errorf("exactly the budget: %v %v", out["truncated"], err)
	}
	out, err = genericAnswer("f", raw, "tok", 7, 4999+callHeadroom, nil)
	if err != nil || out["truncated"] != true {
		t.Errorf("one byte over the budget: %v %v", out["truncated"], err)
	}
	text, _ := json.Marshal(out["text"])
	if len(text) > 4999 {
		t.Errorf("the cut text takes %d bytes", len(text))
	}
}

// The limiter tells how long to wait until the oldest call leaves the
// window, and a call exactly one window old no longer counts.
func TestLimiterWaitAndWindowEdge(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_000_000, 0)
	l := NewLimiter(1, time.Minute)
	l.now = func() time.Time { return now }
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("first call refused")
	}
	now = now.Add(20 * time.Second)
	if ok, wait := l.Allow("k"); ok || wait != 40*time.Second {
		t.Errorf("second call: %v, wait %v, want 40s", ok, wait)
	}
	now = now.Add(40 * time.Second)
	if ok, _ := l.Allow("k"); !ok {
		t.Error("a call exactly one window later was refused")
	}
}

// A queued file read waits while its bytes are not free and runs as soon
// as they exactly fit.
func TestFileGateServesExactFit(t *testing.T) {
	t.Parallel()
	g := newFileGate(10)
	if err := g.acquire(t.Context(), 6); err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() { got <- g.acquire(t.Context(), 8) }()
	waitFor(t, func() bool { return g.waiting() == 1 })
	g.release(1) // 5 used, 8 do not fit
	select {
	case err := <-got:
		t.Fatalf("a waiter ran past the budget: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	g.release(3) // 2 used, 8 fit exactly
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	g.release(10)
	if err := g.acquire(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	go func() { got <- g.acquire(t.Context(), 10) }()
	waitFor(t, func() bool { return g.waiting() == 1 })
	g.release(10)
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a waiter that fits the whole free budget was not served")
	}
}

// A registry made with zero Options has the default file budget.
func TestNewDefaultsTheFileBudget(t *testing.T) {
	t.Parallel()
	r, err := New(moodle.New(nil), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.files.size != DefaultFileReadBytes {
		t.Errorf("file budget %d, want %d", r.files.size, DefaultFileReadBytes)
	}
}

// fitAnswer keeps an answer of exactly the cap whole, and trims the
// larger of two lists first, about as many entries as the excess takes.
func TestFitAnswerEdges(t *testing.T) {
	t.Parallel()
	v := map[string]any{"a": []any{"x"}}
	raw, _ := json.Marshal(v)
	out, ok := fitAnswer(v, len(raw))
	if !ok || string(out) != string(raw) {
		t.Errorf("exactly the cap: %s %v", out, ok)
	}
	entry := strings.Repeat("e", 98) // 101 bytes with quotes and comma
	big, small := make([]any, 40), make([]any, 10)
	for i := range big {
		big[i] = entry
	}
	for i := range small {
		small[i] = entry
	}
	// The larger list has the later name, so only its size puts it first.
	ans := map[string]any{"zbig": big, "asmall": small, "omitted": json.Number("0")}
	whole, _ := json.Marshal(ans)
	out, ok = fitAnswer(ans, len(whole)-404)
	if !ok {
		t.Fatal("did not fit")
	}
	var got map[string]any
	_ = json.Unmarshal(out, &got)
	if n := len(got["asmall"].([]any)); n != 10 {
		t.Errorf("the smaller list lost %d entries", 10-n)
	}
	if n := len(got["zbig"].([]any)); n != 35 {
		t.Errorf("the larger list kept %d of 40 entries, want 35", n)
	}
	if got["truncated"] != true || got["omitted"] != float64(5) {
		t.Errorf("truncated %v, omitted %v", got["truncated"], got["omitted"])
	}
}

// The term filters at their edges: a date range covers its days in every
// zone (UTC+14 to UTC-12), the current term starts with a course that
// starts now and keeps one that ends now or started 210 days ago, and
// an end date within a day of Moodle's default counts as the default.
func TestTermFilterEdges(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC)
	n := now.Unix()
	day := int64(86400)
	from := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC).Add(-14 * time.Hour).Unix()
	to := time.Date(2026, time.November, 1, 11, 59, 59, 0, time.UTC).Unix()
	dates := termIn{TermFrom: "2026-10-01", TermTo: "2026-10-31"}
	old := n - 300*day
	for _, c := range []struct {
		what  string
		term  termIn
		start int64
		end   int64
		want  bool
	}{
		{"dates: first second", dates, from, 0, true},
		{"dates: before", dates, from - 1, 0, false},
		{"dates: last second", dates, to, 0, true},
		{"dates: after", dates, to + 1, 0, false},
		{"dates: afternoon of the last day", dates, time.Date(2026, time.October, 31, 13, 0, 0, 0, time.UTC).Unix(), 0, true},
		{"current: starts now", termIn{Term: termCurrent}, n, 0, true},
		{"future: starts now", termIn{Term: termFuture}, n, 0, false},
		{"future: starts later", termIn{Term: termFuture}, n + 1, 0, true},
		{"current: ends now", termIn{Term: termCurrent}, n - 100*day, n, true},
		{"current: ended", termIn{Term: termCurrent}, n - 100*day, n - 1, false},
		{"current: 210 days, no end", termIn{Term: termCurrent}, n - termDays*day, 0, true},
		{"past: 210 days, no end", termIn{Term: termPast}, n - termDays*day, 0, false},
		{"current: 211 days, no end", termIn{Term: termCurrent}, n - (termDays+1)*day, 0, false},
		{"current: default end less a day", termIn{Term: termCurrent}, old, old + courseYear - day, false},
		{"past: default end less a day", termIn{Term: termPast}, old, old + courseYear - day, true},
		{"current: default end plus a day", termIn{Term: termCurrent}, old, old + courseYear + day, false},
		{"current: own end", termIn{Term: termCurrent}, old, old + courseYear + 2*day, true},
	} {
		keep, _, err := c.term.filter(now, termCurrent, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if got := keep(moodle.Course{ID: 1, StartDate: c.start, EndDate: c.end}); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

// The problems of an answer stop at 20 texts and one "more reads failed".
func TestProblemsCap(t *testing.T) {
	t.Parallel()
	var p problems
	for range 25 {
		p.note("x")
	}
	if len(p) != maxProblems+1 || p[maxProblems-1] != "x" || p[maxProblems] != "more reads failed" {
		t.Errorf("%d problems, last %q", len(p), p[len(p)-1])
	}
}

// A text of exactly the cap is whole, one rune more is cut.
func TestClipTextEdge(t *testing.T) {
	t.Parallel()
	if s, cut := clipText("abcde", 5); s != "abcde" || cut {
		t.Errorf("exactly 5: %q %v", s, cut)
	}
	if _, cut := clipText("abcdef", 5); !cut {
		t.Error("6 runes not cut at 5")
	}
}

// A role answer missing for a course leaves its role unknown.
func TestRolesWithFewerAnswers(t *testing.T) {
	t.Parallel()
	c := &call{}
	got := c.roles([]moodle.Course{{ID: 4}}, nil, nil)
	if got[4] != moodle.RoleUnknown {
		t.Errorf("role %q", got[4])
	}
}

// Warning codes are cut to letters, digits and _; an answer without
// warnings has no warnings key, and one without ids or status no answer.
func TestWriteAnswerCodes(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{`Bad{x}é~`: "Badx", `err 42"/x` + "\n": "err42x", "zAZ09_ok": "zAZ09_ok", "[a]^`|": "a"} {
		raw, _ := json.Marshal(map[string]any{"warnings": []any{map[string]any{"warningcode": code}}})
		w, _ := writeAnswer("f", "s", raw)["moodleWarnings"].([]string)
		if len(w) != 1 || w[0] != want {
			t.Errorf("%q: %v, want %q", code, w, want)
		}
	}
	out := writeAnswer("f", "s", json.RawMessage(`{"warnings":[]}`))
	if _, ok := out["moodleWarnings"]; ok {
		t.Errorf("warnings key without warnings: %v", out)
	}
	if _, ok := out["answer"]; ok {
		t.Errorf("answer key without ids: %v", out)
	}
	if out["accepted"] != true {
		t.Errorf("not accepted: %v", out)
	}
}

// Absent arguments of a write call read as an empty object.
func TestSplitConfirmEmptyArgs(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "  ", "null"} {
		args, confirm, err := splitConfirm(json.RawMessage(raw))
		if err != nil || confirm != "" || string(args) != "{}" {
			t.Errorf("%q: %s %q %v", raw, args, confirm, err)
		}
	}
}

// status decodes a submission status answer.
func status(t *testing.T, raw string) *moodle.StatusWithSummary {
	t.Helper()
	var st moodle.StatusWithSummary
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatal(err)
	}
	return &st
}

// An assignment's state at the edges of its deadline and cut-off: due or
// cut off exactly now is not yet past; no cut-off never closes it; an
// extension of 0 is none.
func TestAssignStateEdges(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	n := now.Unix()
	notSub := `{"lastattempt":{"submission":{"status":"new"},"extensionduedate":0}}`
	for _, c := range []struct {
		what        string
		a           moodle.Assignment
		status      string
		overdue     bool
		needsAction bool
	}{
		{"overdue, no cut-off", moodle.Assignment{DueDate: n - 86400}, "not_submitted", true, true},
		{"due now", moodle.Assignment{DueDate: n}, "not_submitted", false, true},
		{"cut off now", moodle.Assignment{DueDate: n - 86400, CutoffDate: n}, "not_submitted", true, true},
		{"cut off before", moodle.Assignment{DueDate: n - 86400, CutoffDate: n - 1}, "closed", false, false},
	} {
		it := dueItem{}
		assignState(&it, status(t, notSub), c.a, now, time.UTC)
		if it.Status != c.status || it.Overdue != c.overdue || it.NeedsAction != c.needsAction || it.Extension != nil {
			t.Errorf("%s: %s overdue %v needs %v extension %v", c.what, it.Status, it.Overdue, it.NeedsAction, it.Extension)
		}
	}
}

// A quiz's state at its dates: due next week and not attempted is not
// overdue; closing or due exactly now is not yet past.
func TestQuizStateEdges(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	n := now.Unix()
	for _, c := range []struct {
		what    string
		qz      moodle.Activity
		atts    []moodle.QuizAttempt
		overdue bool
		needs   bool
	}{
		{"due next week", moodle.Activity{DueDate: n + 7*86400}, nil, false, true},
		{"closes next week", moodle.Activity{TimeClose: n + 7*86400}, nil, false, true},
		{"closes now", moodle.Activity{TimeClose: n}, nil, false, true},
		{"due now", moodle.Activity{DueDate: n}, nil, false, true},
		{"due before", moodle.Activity{DueDate: n - 1}, nil, true, true},
		{"finished, closes next week", moodle.Activity{TimeClose: n + 7*86400}, []moodle.QuizAttempt{{State: "finished"}}, false, false},
	} {
		it := dueItem{}
		quizState(&it, c.atts, c.qz, now)
		if it.Overdue != c.overdue || it.NeedsAction != c.needs {
			t.Errorf("%s: overdue %v needs %v", c.what, it.Overdue, it.NeedsAction)
		}
	}
}

// distance is the same before and after now; no time is farthest.
func TestDistance(t *testing.T) {
	t.Parallel()
	if a, b := distance(95, 100), distance(105, 100); a != 5 || b != 5 {
		t.Errorf("distance %d %d", a, b)
	}
	if distance(0, 100) <= distance(1, 1<<40) {
		t.Error("no time is not the farthest")
	}
}

// A submission status without a last attempt shows only the submission.
func TestStatusOfWithoutLastAttempt(t *testing.T) {
	t.Parallel()
	var st moodle.SubmissionStatus
	if err := json.Unmarshal([]byte(`{"warnings":[]}`), &st); err != nil {
		t.Fatal(err)
	}
	out := statusOf(&st, time.UTC)
	if out["submission"] != "none" || out["grading"] != nil || out["locked"] != nil {
		t.Errorf("status %v", out)
	}
}

// Attachments of exactly the cap in all are sent; one byte more is not.
func TestAttachmentsAtTheCap(t *testing.T) {
	t.Parallel()
	half := make([]byte, MaxAttachmentBytes/2)
	if _, err := attachments([]Attachment{{Data: half}, {Data: make([]byte, MaxAttachmentBytes-len(half))}}, "tok"); err != nil {
		t.Errorf("exactly the cap: %v", err)
	}
	if _, err := attachments([]Attachment{{Data: half}, {Data: make([]byte, MaxAttachmentBytes-len(half)+1)}}, "tok"); !errors.Is(err, errAttachmentTooLarge) {
		t.Errorf("one byte over: %v", err)
	}
}

// The texts of schema errors: an empty list names nothing, the function
// name pattern names its form and another pattern none.
func TestSchemaErrorTexts(t *testing.T) {
	t.Parallel()
	for _, v := range []any{[]string{}, []any{}} {
		if s, ok := listText(v); ok || s != "" {
			t.Errorf("%#v: %q %v", v, s, ok)
		}
	}
	if s, ok := listText([]any{"a", 2}); !ok || s != "a, 2" {
		t.Errorf("list: %q %v", s, ok)
	}
	if f := patternForm(map[string]any{"pattern": `^[a-z0-9_]{3,100}$`}); f != "lower-case letters, digits and _" {
		t.Errorf("function name form %q", f)
	}
	if f := patternForm(map[string]any{"pattern": "p"}); f != "" {
		t.Errorf("other pattern form %q", f)
	}
}

// The rate limit tells the wait in whole seconds, rounded up.
func TestRateLimitWaitText(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_000_000, 0)
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	p := &StaticPolicy{Limit: l}
	for range 2 {
		if err := p.BeforeCall(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(15500 * time.Millisecond)
	err := p.BeforeCall(t.Context(), nil)
	if err == nil || !strings.Contains(err.Error(), "try again in 45 seconds") {
		t.Errorf("third call: %v", err)
	}
}

// since reaches back exactly 90 days, not a second more.
func TestSinceNinetyDays(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 11, 12, 0, 0, 0, time.UTC)
	edge := now.Add(-90 * 24 * time.Hour)
	if _, _, err := sinceOf(edge.Format(time.RFC3339), 0, now); err != nil {
		t.Errorf("exactly 90 days: %v", err)
	}
	if _, _, err := sinceOf(edge.Add(-time.Second).Format(time.RFC3339), 0, now); err == nil {
		t.Error("90 days and a second accepted")
	}
}
