// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build race

package moodle

// raceOn: the race detector is on. sync.Pool then drops pooled values at
// random, so the regexp package allocates per match and allocation
// counts say nothing.
const raceOn = true
