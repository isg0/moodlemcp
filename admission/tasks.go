// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"regexp"
	"strconv"
	"strings"
)

// Many courses make each task of a sheet its own assignment ("Blatt 3,
// Aufgabe 2", "Aufgabe 3.2"). The caller groups those into one sheet with
// the points of its tasks (Sheet.Tasks); a sheet some of whose tasks are
// graded is partly graded (Sheet.Partial) and keeps the maximum of its
// ungraded tasks open (Sheet.Pending).

var (
	// reSheetTask: "Blatt 3 Aufgabe 1", "Abgabe Blatt 4, Aufgabe 4 (a) und (b)".
	reSheetTask = regexp.MustCompile(`(?i)(?:übungs|uebungs|haus)?(?:blatt|zettel|serie|sheet)\s*(?:nr\.?\s*)?(\d{1,3})\s*[,:;.\-–]?\s*(?:teil)?\s*(?:aufgabe|aufg\.?|task|exercise|problem)n?\s*(\d{1,3}.*)$`)
	// reDottedTask: "Aufgabe 3.2", "Abgabe Aufgabe 4.1 (b)".
	reDottedTask = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:aufgabe|aufg\.?|task|exercise|problem)\s*(\d{1,3})\.(\d{1,3})(\s*\([a-z]\).*)?(?:[^\d.]|$)`)
	// reTaskLetter: a part of a task, "(a)".
	reTaskLetter = regexp.MustCompile(`\(([a-zA-Z])\)`)
	reLeadNumber = regexp.MustCompile(`^\s*(\d{1,3})`)
)

// SheetTask reads the sheet number and the task label of a title that
// names one task of a sheet ("Blatt 3, Aufgabe 2" is 3 and "2", "Aufgabe
// 4.1 (b)" is 4 and "1b"); ok is false for any other title.
func SheetTask(title string) (sheet int, label string, ok bool) {
	if m := reSheetTask.FindStringSubmatch(title); m != nil {
		return atoi(m[1]), labelOf(m[2]), atoi(m[1]) > 0
	}
	if m := reDottedTask.FindStringSubmatch(title); m != nil {
		return atoi(m[1]), labelOf(m[2] + m[3]), atoi(m[1]) > 0
	}
	return 0, "", false
}

// labelOf makes a task label of the text after the task word: its number
// and the letters of its parts ("4 (b) und (c)" is "4bc").
func labelOf(rest string) string {
	m := reLeadNumber.FindStringSubmatch(rest)
	if m == nil {
		return ""
	}
	var label strings.Builder
	label.WriteString(strconv.Itoa(atoi(m[1])))
	for _, l := range reTaskLetter.FindAllStringSubmatch(rest, 8) {
		label.WriteString(strings.ToLower(l[1]))
	}
	return label.String()
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// Task is one task of a sheet with its points; Achieved set means graded.
type Task struct {
	Label    string   `json:"label"`
	Title    string   `json:"title,omitempty"`
	Max      *float64 `json:"max"`
	Achieved *float64 `json:"achieved"`
}

// partialResult judges a partly graded sheet: it passes once the points
// so far reach the per-sheet minimum and fails only when its open tasks
// can no longer reach it; until then it is open.
func partialResult(s *SheetStatus, per *Min, failsCounted bool) string {
	got := *s.Achieved
	var req *float64
	switch {
	case per != nil && s.Required != nil && (!s.Estimated || per.Unit != Percent):
		req = s.Required
	case per != nil && per.Unit == Points:
		req = &per.Value
	case per == nil && failsCounted && got > 0:
		// Without a minimum only a sheet with no points fails.
		return ResultPass
	}
	if req != nil {
		if got+eps >= *req {
			return ResultPass
		}
		if got+s.Open+eps < *req {
			return ResultFail
		}
	}
	return ResultOpen
}
