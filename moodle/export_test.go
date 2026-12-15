// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

// Declared hands the declared answer fields (declared_test.go) to the
// tests of package moodle_test.
func Declared(function string) ([]string, bool) {
	d, ok := declared[function]
	return d, ok
}

// RaceOn tells the tests of package moodle_test whether the race
// detector is on.
const RaceOn = raceOn
