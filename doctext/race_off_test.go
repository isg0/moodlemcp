// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package doctext

// raceSlowdown widens the time budgets of the tests under the race
// detector; without it they hold as stated.
const raceSlowdown = 1

// raceAlloc widens the allocation budgets under the race detector.
const raceAlloc = 1
