// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"slices"
	"testing"
	"time"
)

// Every way people write a semester names one: the winter semester by the
// year it starts in, the summer semester by its year; Fall is the winter
// semester starting that year, Spring the summer semester of its year.
func TestParseSemester(t *testing.T) {
	t.Parallel()
	winter26, summer26, summer27 := "WiSe 2026/27", "SoSe 2026", "SoSe 2027"
	for in, want := range map[string]string{
		"WiSe 2026/27": winter26, "wise 2026/2027": winter26, "WS26": winter26, "WS 26/27": winter26, "ws2026": winter26,
		"Wintersemester 2026": winter26, "Wintersemester 2026/27": winter26, "Winter 2026": winter26, "Fall 2026": winter26,
		"WS 2026-27": winter26, "  WiSe   26/27 ": winter26, "Herbst 2026": "",
		"SoSe 2026": summer26, "SS26": summer26, "SS 2026": summer26, "Sommersemester 2026": summer26, "Summer 2026": summer26,
		"Spring 2027": summer27, "sose27": summer27,
		"WS 2026/28": "", "2026": "", "WiSe": "", "current": "", "": "", "WS 1999": "", "SS 2026 extra": "",
	} {
		got, ok := parseSemester(in)
		if want == "" {
			if ok {
				t.Errorf("%q: %v, want refused", in, got)
			}
			continue
		}
		if !ok || got.String() != want {
			t.Errorf("%q: %v (%v), want %s", in, got, ok, want)
		}
	}
}

// A course name may name its semester anywhere and in any form; a name
// without one names none.
func TestSemestersInNames(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][]string{
		"Algorithmen (WiSe 2026/27)":       {"WiSe 2026/27"},
		"ALGO-WS26":                        {"WiSe 2026/27"},
		"ALGO_SS27":                        {"SoSe 2027"},
		"Informatik > Sommersemester 2026": {"SoSe 2026"},
		"Databases WS25/26 and SS26":       {"WiSe 2025/26", "SoSe 2026"},
		"Class 2026":                       nil,
		"Summer school 2026":               nil,
		"Process 2026":                     nil,
		"Algorithms":                       nil,
	} {
		var got []string
		for _, s := range semestersIn(in) {
			got = append(got, s.String())
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

// The date windows: winter October 1 to March 31, summer April 1 to
// September 30, each up to (not including) the next one's first instant.
func TestSemesterWindow(t *testing.T) {
	t.Parallel()
	s, _ := parseSemester("WS26")
	from, to := s.window()
	if from.Add(14*time.Hour).Format(time.DateOnly) != "2026-10-01" || to.Add(14*time.Hour).Format(time.DateOnly) != "2027-04-01" {
		t.Errorf("winter: %s to %s", from, to)
	}
	s, _ = parseSemester("SS27")
	from, to = s.window()
	if from.Add(14*time.Hour).Format(time.DateOnly) != "2027-04-01" || to.Add(14*time.Hour).Format(time.DateOnly) != "2027-10-01" {
		t.Errorf("summer: %s to %s", from, to)
	}
}

// Names match without case, accents written out or not, titles and dots
// aside.
func TestTeacherMatch(t *testing.T) {
	t.Parallel()
	names := []string{"Prof. Dr. Ada Müller", "Grace Hopper"}
	for q, want := range map[string]bool{
		"müller": true, "Mueller": true, "MUELLER": true, "ada muller": true, "Prof Müller": true, "hopper": true,
		"Dr. Ada": true, "Turing": false, " ": false,
	} {
		if got := teacherMatches(names, q); got != want {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
}
