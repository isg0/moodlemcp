// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"errors"
	"slices"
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

// Labels found in real decks and manuals: stacked prefixes, animation
// step labels, sentence fragments and generic words name no topic; the
// topic behind them is kept. (Table of contents page numbers need the
// file's other headings: TestHeadingTopics.)
func TestTopicKeysSkipDeckNoise(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, noise := range []string{
		"Folie 4: Task 1", "Folie 5: Task 1", "Slide 3: Example 2", "Introduction 1", "Overview 3", "Summary 12",
		"Byte 50 ms", "Byte: Bytes 876 bis 885", "Bits 8 to 15",
		"Legende", "Informationen", "Antworten", "Einordnung", "Intuition", "Properties",
		"Exercise Sessions", "Questions – Online Quiz", "Fragen und Antworten",
		"ein Prädikat add/3, so dass", "Definiere append/3", "Schreiben Sie ein Programm, sodass",
		"a function such that", "the list so that",
		"November 2018 an Board der ISS", "im März 2024 gestartet",
		"die Liste wird sortiert und dann ausgegeben", "sortieren von Listen nach Schlüssel", "Wir zeigen Konvergenz",
	} {
		if key, label, ok := s.TopicKey(ctx, noise); ok {
			t.Errorf("TopicKey(%q) = %q (%q), want no topic", noise, key, label)
		}
	}
	for _, tc := range []struct{ in, label string }{
		{"Folie 7: Task 3 (Central Limit Theorem)", "Central Limit Theorem"},
		{"Slide 2: Exercise: Correlation", "Correlation"},
		{"Folie 9: Exercise: Correlation", "Correlation"},
		{"Task 2 (Artificial Neural Networks )", "Artificial Neural Networks"},
		{"Manipulation arithmetischer Terme 07-01", "Manipulation arithmetischer Terme"},
	} {
		if _, label, ok := s.TopicKey(ctx, tc.in); !ok || label != tc.label {
			t.Errorf("TopicKey(%q) = %q %v, want %q", tc.in, label, ok, tc.label)
		}
	}
	for _, name := range []string{
		"HTTP/2", "HTTP/1.1", "TCP/IP", "Windows 10", "Java 17", "ISO 9001", "Web 2.0", "IEEE 802.11", "IPv6", "5G Networks",
		"k-means", "t-Test", "iPhone Development", "eBPF Tracing", "Complexity", "Dictionary", "Selective Repeat", "Go-Back-N",
		"Round Trip Time", "Byte Order", "Bit Manipulation", "Online Learning", "Exercise Physiology", "Quiz Design",
		"Arithmetik in Prolog", "Listen in Prolog", "Windows Server 2019", "Release 2024 Features", "Unicode 15.1", "Normalverteilung",
	} {
		if _, label, ok := s.TopicKey(ctx, name); !ok || label != name {
			t.Errorf("TopicKey(%q) = %q %v, want it kept", name, label, ok)
		}
	}
}

// Names in several languages: product, standard and version names keep
// their numbers, a name with a measurement stays, and what is only a
// measurement, a number range, a dot-leader page number or a dated
// sentence names no topic.
func TestTopicKeysAcrossLanguages(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	for _, name := range []string{
		"Java SE 17", "Windows 10", "HTTP/2", "IPv6", "ISO 9001", "C++20", "Python 3", "Timeout 200 ms", "MTU 1500 Byte",
		"Industrie 4.0", "Windows Server 2019", "Release 2024 Features", "802.11ac", "SHA-256", "Ubuntu 24.04",
		"Transformée de Fourier", "Théorème central limite", "Réseaux IPv6", "Programación dinámica", "Árboles de decisión",
		"Protocolo HTTP/2", "Introducción a Python 3", "Grafos y árboles", "Zentraler Grenzwertsatz", "Arbres et graphes",
	} {
		if _, label, ok := s.TopicKey(ctx, name); !ok || label != name {
			t.Errorf("TopicKey(%q) = %q %v, want it kept", name, label, ok)
		}
	}
	for _, noise := range []string{
		"20 ms", "0 Byte", "Byte 50 ms", "10 Byte: Bytes 876 bis 885", "1500 Byte", "Bits 8 to 15", "de 10 a 20 ms",
		"10 ms à 20 ms", "100 Mbit/s", "2,5 GHz", "876–885", "Folie 3: 20 ms", "Introduction ........ 3", "Einleitung … 1",
		"November 2018 an Board der ISS", "Novembre 2018 à bord de la station", "Noviembre de 2018 en la estación",
	} {
		if key, label, ok := s.TopicKey(ctx, noise); ok {
			t.Errorf("TopicKey(%q) = %q (%q), want no topic", noise, key, label)
		}
	}
	if _, label, ok := s.TopicKey(ctx, "Hashing ............ 12"); !ok || label != "Hashing" {
		t.Errorf("dot leader: %q %v", label, ok)
	}
}

// The headings of one file show what a single title does not: rising
// numbers after different names are a table of contents' page numbers,
// one word with three or more numbers is a slide or step counter. A
// version keeps its number.
func TestHeadingTopics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		titles []string
		want   []string
	}{
		{"contents en", []string{"Overview", "6 Message Definitions 129", "Building Simulation Programs 213", "Configuring Simulations 221"},
			[]string{"Overview", "6 Message Definitions", "Building Simulation Programs", "Configuring Simulations"}},
		{"contents de", []string{"Grundlagen 3", "Bäume 17", "Graphen 17", "Hashing 40"},
			[]string{"Grundlagen", "Bäume", "Graphen", "Hashing"}},
		{"contents fr", []string{"Introduction 1", "Réseaux locaux 12", "Routage IP 31"},
			[]string{"Introduction", "Réseaux locaux", "Routage IP"}},
		{"slide counter de", []string{"Folie 3", "Folie 4", "Hashing", "Folie 7"}, []string{"", "", "Hashing", ""}},
		{"slide counter es", []string{"Diapositiva 1", "Diapositiva 2", "Diapositiva 3"}, []string{"", "", ""}},
		{"versions", []string{"Java SE 8", "Java SE 11", "Java SE 17"}, []string{"Java SE 8", "Java SE 11", "Java SE 17"}},
		{"one version", []string{"Windows 10", "Treiber"}, []string{"Windows 10", "Treiber"}},
		{"run then version", []string{"Basics 3", "Sorting 17", "Hashing 40", "Java SE 17", "Java SE 21"},
			[]string{"Basics", "Sorting", "Hashing", "Java SE 17", "Java SE 21"}},
		{"falling", []string{"Kapitel Alpha 30", "Kapitel Beta 12", "Kapitel Gamma 40"},
			[]string{"Kapitel Alpha 30", "Kapitel Beta 12", "Kapitel Gamma 40"}},
		{"two only", []string{"Message Definitions 129", "Building Simulation Programs 213"},
			[]string{"Message Definitions 129", "Building Simulation Programs 213"}},
		{"number only", []string{"12", "13", "14"}, []string{"12", "13", "14"}},
		{"spaces", []string{"Folie\u00a01", "Folie 2", "Folie  3"}, []string{"", "", ""}},
	} {
		if got := graph.HeadingTopics(tc.titles); !slices.Equal(got, tc.want) {
			t.Errorf("%s: HeadingTopics = %q, want %q", tc.name, got, tc.want)
		}
	}
}
