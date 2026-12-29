// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package drift_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/drift"
)

// record is the saved record, as far as these tests read it.
type record struct {
	Sites map[string][]struct {
		Version, Last string
		Shapes        map[string]struct {
			Answers int
			Fields  map[string]drift.Field
		}
	}
}

func (d *disk) record(t *testing.T) record {
	t.Helper()
	var r record
	if err := json.Unmarshal(d.raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// one gives the watch n answers with a single item each.
func one(w *drift.Watch, version, item string, n int) {
	w.Site(site, version, version, offered)
	for range n {
		w.Saw(site, fn, []byte(`{"items":[`+item+`]}`))
	}
}

// TestLeastEvidence: five objects on each side are enough.
func TestLeastEvidence(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		after string
		want  drift.Change
	}{
		"gone":    {`{}`, drift.Change{Function: fn, Field: "items.name", Was: "text"}},
		"retyped": {`{"name":1}`, drift.Change{Function: fn, Field: "items.name", Was: "text", Now: "a number"}},
	} {
		w := newDisk().watch()
		one(w, "4.5", `{"name":"a"}`, 5)
		one(w, "5.3", c.after, 5)
		if got := changes(t, w); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: changes = %+v, want %+v", name, got, c.want)
		}
	}
}

// TestEmptyListIsNoType: PHP sends an empty object as an empty list.
func TestEmptyListIsNoType(t *testing.T) {
	t.Parallel()
	w := newDisk().watch()
	one(w, "4.5", `{"sub":{"url":"u"}}`, 5)
	one(w, "5.3", `{"sub":[]}`, 5)
	if got := changes(t, w); got != nil {
		t.Errorf("changes = %+v", got)
	}
}

// TestSettled: a function is read until each field has enough evidence,
// and at most 200 times.
func TestSettled(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		nested, want int
	}{
		"enough for every field": {5, 12},
		"a field never met":      {0, 200},
	} {
		d := newDisk()
		w := d.watch()
		one(w, "4.5", `{"sub":[{"url":"u"}]}`, c.nested)
		one(w, "4.5", `{}`, 250)
		w.Flush()
		if got := d.record(t).Sites[site][0].Shapes[fn].Answers; got != c.want {
			t.Errorf("%s: %d answers read, want %d", name, got, c.want)
		}
	}
}

// TestDepth: what is nested more than 16 deep is not read, whether in
// lists, in lists with gaps or in objects.
func TestDepth(t *testing.T) {
	t.Parallel()
	path := strings.TrimSuffix(strings.Repeat("a.", 20), ".")
	paths := make([]string, 20)
	for i := range paths {
		paths[i] = path[:2*i+1]
	}
	nest := func(open, end string, n int) string {
		return strings.Repeat(open, n) + `{"a":1}` + strings.Repeat(end, n)
	}
	for name, c := range map[string]struct {
		answer string
		want   int // fields met
	}{
		"lists":              {nest(`[`, `]`, 16), 1},
		"lists too deep":     {nest(`[`, `]`, 17), 0},
		"with gaps":          {nest(`{"3":`, `}`, 16), 1},
		"with gaps too deep": {nest(`{"3":`, `}`, 17), 0},
		"objects":            {nest(`{"a":`, `}`, 19), 17},
	} {
		d := newDisk()
		w := drift.New(drift.Options{
			Fields: func(string) []string { return paths },
			Save:   func(raw []byte) error { d.raw = raw; return nil },
		})
		w.Site(site, "4.5", "4.5", nil)
		w.Saw(site, fn, []byte(c.answer))
		w.Flush()
		if got := len(d.record(t).Sites[site][0].Shapes[fn].Fields); got != c.want {
			t.Errorf("%s: %d fields met, want %d", name, got, c.want)
		}
	}
}

// TestSeenAgain: the same version on the same day is nothing to save; on
// another day its last day moves.
func TestSeenAgain(t *testing.T) {
	t.Parallel()
	d := newDisk()
	w := d.watch()
	one(w, "4.5", "", 0)
	n := d.saves
	one(w, "4.5", "", 0)
	w.Flush()
	if d.saves != n {
		t.Error("saved without a change")
	}
	d.now = d.now.AddDate(0, 0, 1)
	one(w, "4.5", "", 0)
	w.Flush()
	if got := d.record(t).Sites[site][0].Last; got != "2026-12-02" {
		t.Errorf("last seen %s", got)
	}
}

// TestForgetsOneSite: of sites last seen on the same day the first by name
// goes, and one without versions before all others.
func TestForgetsOneSite(t *testing.T) {
	t.Parallel()
	name := func(i int) string { return fmt.Sprintf("https://m%02d.example.org", i) }
	w := newDisk().watch()
	for i := range 21 {
		w.Site(name(i), "4.5", "4.5", nil)
	}
	for i := range 21 {
		if _, ok := w.Report(name(i)); ok != (i != 0) {
			t.Errorf("site %d kept: %v", i, ok)
		}
	}
	d := newDisk()
	d.raw = []byte(`{"sites":{"https://z.example.org":[]}}`)
	w = d.watch()
	for i := range 20 {
		w.Site(name(i), "4.5", "4.5", nil)
	}
	if _, ok := w.Report(name(0)); !ok {
		t.Error("a site was dropped for one without versions")
	}
}

// TestRicherEvidenceStays: two runs that saw the same version keep it
// once, with the evidence of the one that saw more, whoever saves last.
func TestRicherEvidenceStays(t *testing.T) {
	t.Parallel()
	for _, few := range []int{0, 1} {
		d := newDisk()
		a, b := d.watch(), d.watch()
		one(a, "4.5", `{"name":"a"}`, 3)
		one(b, "4.5", `{}`, few)
		a.Flush()
		check := func(when string) {
			vs := d.record(t).Sites[site]
			if len(vs) != 1 || vs[0].Shapes[fn].Answers != 3 || vs[0].Shapes[fn].Fields["items.name"].Held != 3 {
				t.Errorf("%d answers, %s: %+v", few, when, vs)
			}
		}
		check("the richer run saved last")
		d.now = d.now.AddDate(0, 0, 1)
		b.Site(site, "4.5", "4.5", offered)
		check("the poorer run saved last")
	}
	// The record on the disk is the poorer one.
	d := newDisk()
	a, b := d.watch(), d.watch()
	one(a, "4.5", `{"name":"a"}`, 0)
	one(b, "4.5", `{}`, 1)
	b.Flush()
	for range 3 {
		a.Saw(site, fn, []byte(`{"items":[{"name":"a"}]}`))
	}
	a.Flush()
	if got := d.record(t).Sites[site][0].Shapes[fn].Answers; got != 3 {
		t.Errorf("%d answers after the richer run saved over the poorer", got)
	}
}
