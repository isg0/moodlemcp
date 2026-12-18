// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"testing"
)

// A table of contents whose chapter numbers are set in a column of their
// own loses the gap before the title ("10Configuring Simulations 221"):
// on contents lines a number of one to three digits, or a dotted one,
// glued to a capitalized word is a number and a title, so the chapters
// the body sets only as "Chapter N" over their title are found, in any
// language and with or without dot leaders.
func TestPDFContentsGluedChapterNumbers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, word string
		titles     [3]string
		leader     string
	}{
		{"english", "Chapter", [3]string{"Building Programs", "Configuring Simulations", "Running Batches"}, " "},
		{"german with leaders", "Kapitel", [3]string{"Module bauen", "Simulationen einstellen", "Stapel starten"},
			" ........ "},
		{"french spaced leaders", "Chapitre", [3]string{"Construire les modules", "Configurer les simulations",
			"Lancer les lots"}, " . . . . . "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			chapter := func(n int, title string, page int, section string) string {
				return fmt.Sprintf("BT /F1 12 Tf 72 740 Td (%s %d) Tj ET\nBT /F1 12 Tf 72 720 Td (%s) Tj ET\n", tc.word, n, title) +
					headed(bold, section, page, bodyLines(page+2, 5)...)
			}
			toc := []string{
				fmt.Sprintf("9%s%s1", tc.titles[0], tc.leader), fmt.Sprintf("9.1 Modules%s1", tc.leader),
				fmt.Sprintf("10%s%s3", tc.titles[1], tc.leader), fmt.Sprintf("10.1Parameters%s3", tc.leader),
				fmt.Sprintf("11%s%s5", tc.titles[2], tc.leader), fmt.Sprintf("11.1 Scripts%s5", tc.leader),
			}
			pages := []string{
				headed(large, "Simulation Manual", 1, bodyLines(1, 4)...),
				headed(plain, "Contents", 2, toc...),
				chapter(9, tc.titles[0], 1, "9.1 Modules"),
				headed(plain, "More on modules", 2, bodyLines(4, 6)...),
				chapter(10, tc.titles[1], 3, "10.1 Parameters"),
				headed(plain, "More on parameters", 4, bodyLines(6, 6)...),
				chapter(11, tc.titles[2], 5, "11.1 Scripts"),
			}
			got := outlineEntries(extract(t, twoFontPDF(t, pages...)))
			want := []entryLevel{
				{"9 " + tc.titles[0], 1}, {"9.1 Modules", 2}, {"10 " + tc.titles[1], 1}, {"10.1 Parameters", 2},
				{"11 " + tc.titles[2], 1}, {"11.1 Scripts", 2},
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("outline\n got %v\nwant %v", got, want)
			}
		})
	}
}

// Only contents lines are unglued: a number glued to a word elsewhere
// ("10Gbit", "3D") and numbers of four digits stay as they are.
func TestUnglue(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"10Configuring Simulations 221":   "10 Configuring Simulations 221",
		"7Results . . . . . 12":           "7 Results . . . . . 12",
		"123Notes 400":                    "123 Notes 400",
		"11.4.3Using the Shell":           "11.4.3 Using the Shell",
		"A.1Terms 10":                     "A.1 Terms 10",
		"10Configuring Simulations":       "10Configuring Simulations",
		"10Gbit links carry the traffic.": "10Gbit links carry the traffic.",
		"3D Printing 12":                  "3D Printing 12",
		"2FA Setup 4":                     "2FA Setup 4",
		"1234Notes 400":                   "1234Notes 400",
	} {
		if got := unglue(in); got != want {
			t.Errorf("unglue(%q) = %q, want %q", in, got, want)
		}
	}
}
