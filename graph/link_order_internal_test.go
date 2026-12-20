// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import "testing"

// TestCompareLinksNeedsBothPositions pins compareLinks when only one of
// two links has a position (a heading with a page beside a node without
// one): positions compare only when both have one, else the labels
// decide, so "Alpha" comes before "Zeta" whichever has the page. The
// comparator is tested directly: through Neighbors the result would hang
// on the row order SQLite returns.
func TestCompareLinksNeedsBothPositions(t *testing.T) {
	t.Parallel()
	row := func(id, label string, pos int) edgeRow {
		return edgeRow{link: Link{Dir: "out", Kind: EdgeContains, Node: Item{ID: id}}, nodeKind: KindHeading, label: label, pos: pos}
	}
	zeta, alpha := row("heading:f#1", "Zeta", 0), row("heading:f#2", "Alpha", 3)
	if c := compareLinks(zeta, alpha); c <= 0 {
		t.Errorf("compareLinks(Zeta without a page, Alpha on page 3) = %d, want > 0", c)
	}
	if c := compareLinks(alpha, zeta); c >= 0 {
		t.Errorf("compareLinks(Alpha on page 3, Zeta without a page) = %d, want < 0", c)
	}
}

// TestNaturalCompareLetterAndDigit pins that a digit run compares as a
// number only against another digit run: "x" against "2" compares the
// characters, so a label sorts after a number in both argument orders.
func TestNaturalCompareLetterAndDigit(t *testing.T) {
	t.Parallel()
	if c := naturalCompare("x", "2"); c != 1 {
		t.Errorf(`naturalCompare("x", "2") = %d, want 1`, c)
	}
	if c := naturalCompare("2", "x"); c != -1 {
		t.Errorf(`naturalCompare("2", "x") = %d, want -1`, c)
	}
}
