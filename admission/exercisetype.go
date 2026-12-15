// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"regexp"
	"strings"
)

// Exercise types: a course with two kinds of exercises (theory and
// practice, exercises and lab) often keeps each in a section of its own
// ("Theoretische Aufgaben", "Praktische Aufgaben"), and a rule can give
// each type its own minimum.
const (
	TypeTheory    = "theory"
	TypePractical = "practical"
	TypeLab       = "lab"
)

// wordRx compiles a pattern case-insensitively in which \< and \> stand
// for the start and the end of a word.
func wordRx(p string) *regexp.Regexp {
	p = strings.ReplaceAll(p, `\<`, `(?:^|[^\p{L}\p{N}])`)
	p = strings.ReplaceAll(p, `\>`, `(?:[^\p{L}\p{N}]|$)`)
	return regexp.MustCompile(`(?i)` + p)
}

var exerciseTypes = []struct {
	code string
	re   *regexp.Regexp
}{
	{TypeTheory, wordRx(`\<(?:theoretische\p{L}*\s+(?:aufgaben|übungen|übungsaufgaben|teil)|theorieaufgaben|theorie-?übung\p{L}*|theory\s+(?:exercises|assignments|problems|part)|theoretical\s+(?:exercises|assignments|problems|part))\>`)},
	{TypePractical, wordRx(`\<(?:praktische\p{L}*\s+(?:aufgaben|übungen|teil)|programm(?:ier)(?:aufgaben|übung\p{L}*)|practical\s+(?:exercises|assignments|part)|programming\s+(?:exercises|assignments|tasks))\>`)},
	{TypeLab, wordRx(`\<(?:praktikum\p{L}*|labor\p{L}*|lab|labs|lab\s+(?:exercises|assignments|course))\>`)},
}

// ExerciseTypeOf is the one exercise type a text (a section name) names,
// "" for none or for more than one.
func ExerciseTypeOf(text string) string {
	found := ""
	for _, t := range exerciseTypes {
		if t.re.MatchString(text) {
			if found != "" {
				return ""
			}
			found = t.code
		}
	}
	return found
}
