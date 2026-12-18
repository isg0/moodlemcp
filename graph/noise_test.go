// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// Slide structure names no topic: tables of contents, slide-number
// placeholders, continuation slides and bare task or example labels, in
// German and English.
func TestTopicKeysSkipSlideStructure(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, noise := range []string{
		"Table of Content", "Table of Contents", "Tables of Contents", "TOC", "Inhaltsverzeichnis", "Inhaltsübersicht",
		"Foliennummer 1", "Foliennummer", "Slide number 12", "Slide 3", "Folie 4",
		"Example continued", "Example (continued)", "Fortsetzung", "Beispiel (Fortsetzung)", "Continued", "(cont.)",
		"Task 1", "Task", "Task 2a", "Übungsaufgabe", "Übungsaufgabe 3", "Übungsaufgaben", "Hausaufgabe 2", "Zusatzaufgabe",
		"Exercise 4.1", "Aufgabe 2b", "Example 2", "Beispiel 3", "Illustration", "Remarks", "Bemerkungen",
		"&", "und", "Task 1 &", "Task\u00a01", "Foliennummer\u00a01", "Slide\u202f7",
	} {
		if key, label, ok := s.TopicKey(ctx, noise); ok {
			t.Errorf("TopicKey(%q) = %q (%q), want no topic", noise, key, label)
		}
	}
}

// What hangs on a topic's name is trimmed: a dangling connector, a
// continuation mark, a task label in front.
func TestTopicKeysTrimStructure(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, tc := range []struct{ in, label string }{
		{"Normalverteilung &", "Normalverteilung"},
		{"Normalverteilung und", "Normalverteilung"},
		{"Sorting and", "Sorting"},
		{"Hashing:", "Hashing"},
		{"Hashing -", "Hashing"},
		{"Bäume, Graphen und", "Bäume, Graphen"},
		{"Hashing (continued)", "Hashing"},
		{"Hashing continued", "Hashing"},
		{"Hashing (Fortsetzung)", "Hashing"},
		{"Fortsetzung: Hashing", "Hashing"},
		{"Hashing - Fortsetzung", "Hashing"},
		{"Hashing cont.", "Hashing"},
		{"Hashing [Forts.]", "Hashing"},
		{"Example 2: Binary Search", "Binary Search"},
		{"Übungsaufgabe 3: Induktion", "Induktion"},
		{"Task 3 (Central Limit Theorem)", "Central Limit Theorem"},
		{"Foliennummer 2 Hashing", "Hashing"},
	} {
		if _, label, ok := s.TopicKey(ctx, tc.in); !ok || label != tc.label {
			t.Errorf("TopicKey(%q) = %q %v, want %q", tc.in, label, ok, tc.label)
		}
	}
}

// Real topics survive the noise filter as they are.
func TestTopicKeysKeepRealTopics(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, name := range []string{
		"Normalverteilung", "Zentraler Grenzwertsatz", "Central Limit Theorem", "Binäre Suchbäume", "Hashing",
		"Relationale Algebra", "Gradient Descent", "Lineare Regression", "Eigenwerte und Eigenvektoren", "Rock and Roll Theory",
		"Grundlagen der Wahrscheinlichkeit", "Bayes' Theorem", "Dynamic Programming", "Graphen & Bäume", "Prädikatenlogik",
		"Tables in SQL", "Task Scheduling", "Exception Handling", "Problemlösen durch Suche", "Dictionary", "Intuitionistic Logic",
		"Sample Mean", "Analytische Fortsetzung", "Discontinued Galerkin", "Programming in C++", "Inhaltsanalyse", "Taskparallelität", "Beispielbasiertes Lernen", "Remarkable Graphs",
	} {
		if _, label, ok := s.TopicKey(ctx, name); !ok || label != name {
			t.Errorf("TopicKey(%q) = %q %v, want it kept", name, label, ok)
		}
	}
}

// Task type names go through the same filter: structure is refused, a
// dangling connector trimmed.
func TestTaskTypeNamesSkipSlideStructure(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, name := range []string{"Übungsaufgabe 3", "Example continued", "Task 1", "TOC"} {
		if _, _, err := s.AddTaskType(ctx, name, 1); !errors.Is(err, graph.ErrTaskType) {
			t.Errorf("AddTaskType(%q) = %v, want ErrTaskType", name, err)
		}
	}
	id, _, err := s.AddTaskType(ctx, "Induktionsbeweis &", 1)
	if err != nil {
		t.Fatal(err)
	}
	if it, err := s.Get(ctx, id); err != nil || it.Label != "Induktionsbeweis" {
		t.Errorf("task type %q = %+v %v, want label Induktionsbeweis", id, it, err)
	}
}
