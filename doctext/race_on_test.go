// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build race

package doctext

// raceSlowdown widens the time budgets of the tests under the race
// detector, which makes the readers several times slower.
const raceSlowdown = 10

// raceAlloc widens the allocation budgets likewise: the race runtime
// allocates about three times as much for the same work.
const raceAlloc = 3
