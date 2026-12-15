// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

// A question time, a review or a session about the exam is no exam; a
// final, a resit and a retake are.
func TestExamNameExclusions(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"Fragestunde vor Klausur":   "",
		"Klausurbesprechung":        "",
		"Repetitorium zur Klausur":  "",
		"Tutorium Klausur":          "",
		"Sprechstunde Prüfung":      "",
		"Klausur Protokoll":         "",
		"Q&A exam":                  "",
		"Exam questions":            "",
		"Exam review":               "",
		"Fragen zur Klausur":        "",
		"Final":                     RoleExam,
		"Final exam":                RoleExam,
		"Resit":                     RoleExam,
		"Retake 2027":               RoleExam,
		"Written examination":       RoleExam,
		"Klausur":                   RoleExam,
		"Nachklausur":               RoleExam,
		"Finale Abgabe":             "",
		"Exam registration":         "",
	} {
		if got := GradeItemRole(name); got != want {
			t.Errorf("GradeItemRole(%q) = %q, want %q", name, got, want)
		}
	}
}
