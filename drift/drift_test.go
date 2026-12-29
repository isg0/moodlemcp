// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package drift_test

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/drift"
)

const (
	site = "https://moodle.example.org"
	fn   = "core_get_items"
)

var offered = []string{fn, "core_other"}

// disk is a record kept between watches, with a clock.
type disk struct {
	raw   []byte
	saves int
	now   time.Time
	fail  bool
}

func newDisk() *disk { return &disk{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)} }

func (d *disk) watch() *drift.Watch {
	return drift.New(drift.Options{
		Fields: func(f string) []string {
			if f != fn {
				return nil
			}
			return []string{"items", "items.id", "items.name", "items.sub", "items.sub.url"}
		},
		Load: func() ([]byte, error) { return d.raw, nil },
		Save: func(raw []byte) error {
			if d.fail {
				return errors.New("disk full")
			}
			d.raw, d.saves = raw, d.saves+1
			return nil
		},
		Now: func() time.Time { return d.now },
	})
}

// feed gives the watch a version and n answers with two items each.
func feed(w *drift.Watch, version, item string, n int) {
	w.Site(site, version+" (Build: 1)", version, offered)
	for range n {
		w.Saw(site, fn, fmt.Appendf(nil, `{"items":[%s,%s]}`, item, item))
	}
}

func changes(t *testing.T, w *drift.Watch) []drift.Change {
	t.Helper()
	r, ok := w.Report(site)
	if !ok {
		t.Fatal("no report")
	}
	return r.Changes
}

func TestUpdateChangesFields(t *testing.T) {
	t.Parallel()
	const before = `{"id":1,"name":"a","sub":[{"url":"u"}]}`
	gone := func(field, was string) []drift.Change { return []drift.Change{{Function: fn, Field: field, Was: was}} }
	for name, c := range map[string]struct {
		before, after string
		want          []drift.Change
	}{
		"same":             {before, before, nil},
		"renamed":          {before, `{"id":1,"title":"a","sub":[{"url":"u"}]}`, gone("items.name", "text")},
		"retyped":          {before, `{"id":"1","name":"a","sub":[{"url":"u"}]}`, []drift.Change{{Function: fn, Field: "items.id", Was: "a number", Now: "text"}}},
		"nested gone":      {before, `{"id":1,"name":"a","sub":[{}]}`, gone("items.sub.url", "text")},
		"parent only":      {before, `{"id":1,"name":"a"}`, gone("items.sub", "a list")},
		"null is no type":  {before, `{"id":1,"name":null,"sub":[{"url":"u"}]}`, nil},
		"empty list":       {before, `{"id":1,"name":"a","sub":[]}`, nil},
		"numbered as list": {before, `{"id":1,"name":"a","sub":{"0":{"url":"u"},"2":{"url":"u"}}}`, nil},
		"new field":        {before, `{"id":1,"name":"a","sub":[{"url":"u"}],"extra":1}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newDisk().watch()
			feed(w, "4.5", c.before, 3)
			feed(w, "5.3", c.after, 3)
			got := changes(t, w)
			if name == "numbered as list" {
				// The list itself is an object now; the fields in it are found.
				if len(got) != 1 || got[0].Field != "items.sub" {
					t.Errorf("changes = %+v", got)
				}
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("changes = %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestOptionalField: a field that may be missing is not reported as gone,
// and still as another type.
func TestOptionalField(t *testing.T) {
	t.Parallel()
	w := drift.New(drift.Options{Fields: func(string) []string { return []string{"items", "items.id", "items.name"} },
		Optional: func(_, path string) bool { return path == "items.name" }})
	feed(w, "4.5", `{"id":1,"name":"a"}`, 3)
	feed(w, "5.0", `{"id":1}`, 3)
	if got := changes(t, w); got != nil {
		t.Errorf("an optional field: %+v", got)
	}
	feed(w, "5.3", `{"id":1,"name":2}`, 3)
	if got := changes(t, w); len(got) != 1 || got[0].Now != "a number" {
		t.Errorf("an optional field of another type: %+v", got)
	}
}

// TestNoFalseAlarm: too little evidence, a field that was not always
// there, and a change within one version report nothing.
func TestNoFalseAlarm(t *testing.T) {
	t.Parallel()
	const full, bare = `{"id":1,"name":"a"}`, `{"id":1}`
	for name, run := range map[string]func(w *drift.Watch){
		"few answers after":  func(w *drift.Watch) { feed(w, "4.5", full, 5); feed(w, "5.3", bare, 2) },
		"few answers before": func(w *drift.Watch) { feed(w, "4.5", full, 2); feed(w, "5.3", bare, 5) },
		"few objects": func(w *drift.Watch) {
			feed(w, "4.5", full, 3)
			w.Site(site, "5.3", "5.3", offered)
			for range 4 {
				w.Saw(site, fn, []byte(`{"items":[`+bare+`]}`))
			}
		},
		"sometimes there": func(w *drift.Watch) { feed(w, "4.5", full, 5); feed(w, "4.5", bare, 1); feed(w, "5.3", bare, 5) },
		"same version":    func(w *drift.Watch) { feed(w, "4.5", full, 5); feed(w, "4.5", bare, 5) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newDisk().watch()
			run(w)
			if got := changes(t, w); got != nil {
				t.Errorf("changes = %+v", got)
			}
		})
	}
}

func TestReportNamesTheUpdate(t *testing.T) {
	t.Parallel()
	d := newDisk()
	w := d.watch()
	if _, ok := w.Report(site); ok {
		t.Error("a report without a site")
	}
	feed(w, "4.5", `{}`, 1)
	if r, _ := w.Report(site); r.Before != "" || r.Release != "4.5 (Build: 1)" {
		t.Errorf("first version: %+v", r)
	}
	d.now = d.now.AddDate(0, 0, 3)
	w.Site(site, "5.3 (Build: 1)", "5.3", offered[:1])
	r, _ := w.Report(site)
	want := drift.Report{Release: "5.3 (Build: 1)", Since: "2026-12-04", Before: "4.5 (Build: 1)", Lost: []string{"core_other"}}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("report = %+v, want %+v", r, want)
	}
	// Taken back: the old version runs again, and nothing is lost.
	w.Site(site, "4.5 (Build: 1)", "4.5", offered)
	if r, _ := w.Report(site); r.Before != "5.3 (Build: 1)" || r.Lost != nil || r.Since != "2026-12-01" {
		t.Errorf("after the update was taken back: %+v", r)
	}
}

// TestEvidenceSkipsAVersion: a version in between with no answers does not
// hide a change.
func TestEvidenceSkipsAVersion(t *testing.T) {
	t.Parallel()
	w := newDisk().watch()
	feed(w, "4.5", `{"name":"a"}`, 3)
	feed(w, "5.0", ``, 0)
	feed(w, "5.3", `{}`, 3)
	feed(w, "5.4", `{}`, 3)
	if got := changes(t, w); len(got) != 1 || got[0].Field != "items.name" {
		t.Errorf("changes = %+v", got)
	}
}

func TestRecordKeepsNoValues(t *testing.T) {
	t.Parallel()
	d := newDisk()
	w := d.watch()
	feed(w, "4.5", `{"id":77123,"name":"private text","person@example.org":1,"sub":{"9988":{"url":"https://secret"}}}`, 3)
	w.Flush()
	for _, bad := range []string{"77123", "private", "person", "9988", "secret"} {
		if strings.Contains(string(d.raw), bad) {
			t.Errorf("the record holds %q: %s", bad, d.raw)
		}
	}
	if !strings.Contains(string(d.raw), `"items.name":{"in":6,"held":6,"types":"t"}`) {
		t.Errorf("the record lacks the field: %s", d.raw)
	}
}

func TestRecordOutlivesTheRun(t *testing.T) {
	t.Parallel()
	d := newDisk()
	w := d.watch()
	feed(w, "4.5", `{"name":"a"}`, 3)
	w.Flush()
	w = d.watch()
	feed(w, "5.3", `{}`, 3)
	if got := changes(t, w); len(got) != 1 {
		t.Errorf("changes = %+v", got)
	}
	d.raw = []byte(`{"sites":`)
	if _, ok := d.watch().Report(site); ok {
		t.Error("a broken record was used")
	}
	d.raw = []byte(`{"sites":{"` + site + `":[null,{"version":"1","shapes":{"` + fn + `":null}}]}}`)
	w = d.watch()
	feed(w, "5.3", `{}`, 3)
	if got := changes(t, w); got != nil {
		t.Errorf("changes from a record with nulls = %+v", got)
	}
}

// TestTwoRunsShareTheRecord: a run keeps what another one wrote.
func TestTwoRunsShareTheRecord(t *testing.T) {
	t.Parallel()
	d := newDisk()
	a, b := d.watch(), d.watch()
	feed(a, "4.5", `{"name":"a"}`, 3)
	a.Flush()
	b.Site("https://other.example.org", "4.5", "4.5", nil)
	feed(b, "4.5", `{"name":"a"}`, 1)
	b.Flush()
	c := d.watch()
	feed(c, "5.3", `{}`, 3)
	if got := changes(t, c); len(got) != 1 {
		t.Errorf("the richer evidence was lost: %+v", got)
	}
	if _, ok := c.Report("https://other.example.org"); !ok {
		t.Error("the other site was lost")
	}
}

func TestSavesAreRare(t *testing.T) {
	t.Parallel()
	d := newDisk()
	w := d.watch()
	feed(w, "4.5", `{"name":"a"}`, 10)
	if d.saves != 1 {
		t.Errorf("%d saves within a minute, want 1", d.saves)
	}
	d.now = d.now.Add(time.Minute)
	feed(w, "4.5", `{"name":"a"}`, 1)
	if d.saves != 2 {
		t.Errorf("%d saves after a minute, want 2", d.saves)
	}
	w.Flush()
	n := d.saves
	w.Flush()
	if d.saves != n {
		t.Error("saved without a change")
	}
	d.fail = true
	feed(w, "5.3", `{}`, 1)
	d.fail = false
	w.Flush()
	if d.saves != n+1 {
		t.Error("a failed save was not tried again")
	}
}

func TestBounds(t *testing.T) {
	t.Parallel()
	d := newDisk()
	w := d.watch()
	for i := range 25 {
		d.now = d.now.AddDate(0, 0, 1)
		w.Site(fmt.Sprintf("https://m%d.example.org", i), "4.5", "4.5", nil)
	}
	if _, ok := w.Report("https://m4.example.org"); ok {
		t.Error("the oldest sites are kept")
	}
	if _, ok := w.Report("https://m5.example.org"); !ok {
		t.Error("a newer site was dropped")
	}
	for i := range 10 {
		w.Site(site, strconv.Itoa(i), strconv.Itoa(i), nil)
	}
	w.Flush()
	if n := strings.Count(string(d.raw), `"release":"3"`) + strings.Count(string(d.raw), `"release":"4"`); n != 1 {
		t.Errorf("versions kept: %s", d.raw)
	}
	// A settled function is read no more.
	feed(w, "9", `{"id":1,"name":"a","sub":[{"url":"u"}]}`, 40)
	w.Flush()
	if !strings.Contains(string(d.raw), `"answers":12`) {
		t.Errorf("answers read: %s", d.raw)
	}
}

func TestNilWatchAndOddInput(t *testing.T) {
	t.Parallel()
	var none *drift.Watch
	none.Site(site, "4.5", "4.5", nil)
	none.Saw(site, fn, []byte(`{}`))
	none.Flush()
	if _, ok := none.Report(site); ok {
		t.Error("a nil watch reports")
	}
	d := newDisk()
	w := d.watch()
	w.Saw(site, fn, []byte(`{}`)) // before Site
	w.Site(site, "4.5", "", nil)
	if _, ok := w.Report(site); ok {
		t.Error("a site without a version is kept")
	}
	w.Site(site, "4.5", "4.5", nil)
	w.Saw(site, fn, []byte(`not JSON`))
	w.Saw(site, fn, []byte(`"text"`))
	w.Saw(site, "core_unknown", []byte(`{"a":1}`))
	w.Flush()
	if strings.Contains(string(d.raw), "core_unknown") {
		t.Errorf("a function nothing is read of is kept: %s", d.raw)
	}
}
