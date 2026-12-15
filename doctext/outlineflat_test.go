// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"testing"
	"unicode/utf8"
)

// A flat outline (one entry per page) gives consecutive pages with the
// same title one entry over their range, and clips long first lines.
func TestFlatOutlineMergesPagesAndClipsTitles(t *testing.T) {
	t.Parallel()
	body := func(n int) string { return fmt.Sprintf("Body text %d on the page.", n*7) }
	long := "This first line is much longer than a title in an outline should ever be, really"
	pages := []string{
		textOps("Introduction", body(1)),
		textOps("Shortest paths", body(2)), textOps("Shortest paths", body(3)), textOps("Shortest paths", body(4)),
		textOps("Trees", body(5)),
		textOps("Shortest paths", body(6)),
		// Two titles that differ only after the clip stay two entries.
		textOps(long+" one", body(7)), textOps(long+" two", body(8)),
		textOps("Heaps", body(9)), textOps("Hashing", body(10)), textOps("Sorting", body(11)), textOps("Summary", body(12)),
	}
	secs, cut := extract(t, buildPDF(t, nil, helv, false, pages...)).Outline(0)
	type entry struct {
		title    string
		from, to int
	}
	var got []entry
	for _, s := range secs {
		got = append(got, entry{s.Title, s.From, s.To})
	}
	want := []entry{
		{"Introduction", 1, 1}, {"Shortest paths", 2, 4}, {"Trees", 5, 5}, {"Shortest paths", 6, 6},
		{"This first line is much longer than a title in an outline s…", 7, 7},
		{"This first line is much longer than a title in an outline s…", 8, 8},
		{"Heaps", 9, 9}, {"Hashing", 10, 10}, {"Sorting", 11, 11}, {"Summary", 12, 12},
	}
	if cut || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("outline %v (cut %v), want %v", got, cut, want)
	}
	if n := utf8.RuneCountInString(got[4].title); n != flatTitle {
		t.Errorf("clipped title has %d runes", n)
	}
}

// OutlinePart reaches every entry of a long flat outline: the first part
// names the index to go on from, and a page range picks the entries of
// those pages.
func TestOutlinePartGoesOnAndTakesPages(t *testing.T) {
	t.Parallel()
	pages := make([]string, 150)
	for i := range pages {
		pages[i] = textOps(fmt.Sprintf("Topic %c%c", 'a'+i/26, 'a'+i%26), fmt.Sprintf("Body text %d of the slide.", i*7))
	}
	d := extract(t, buildPDF(t, nil, helv, false, pages...))
	first, cut, next := d.OutlinePart(OutlineSelection{}, 120)
	if len(first) != 120 || !cut || next != 121 || first[119].Title != "Topic ep" {
		t.Fatalf("first part: %d entries, cut %v, next %d", len(first), cut, next)
	}
	rest, cut, next := d.OutlinePart(OutlineSelection{First: 121}, 120)
	if len(rest) != 30 || cut || next != 0 || rest[0].Title != "Topic eq" || rest[29].Title != "Topic ft" {
		t.Errorf("rest: %d entries, cut %v, next %d", len(rest), cut, next)
	}
	part, cut, next := d.OutlinePart(OutlineSelection{From: 130, To: 132}, 120)
	if len(part) != 3 || cut || next != 0 || part[0].Title != "Topic ez" || part[0].Index != 130 {
		t.Errorf("pages 130-132: %v, cut %v, next %d", part, cut, next)
	}
	if part, _, _ := d.OutlinePart(OutlineSelection{From: 149}, 120); len(part) != 2 {
		t.Errorf("pages 149-: %v", part)
	}
	if secs, cut := d.Outline(120); len(secs) != 120 || !cut {
		t.Errorf("Outline: %d entries, cut %v", len(secs), cut)
	}
}
