// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build !unix

package doctext

import "time"

// cpuTime cannot be read here: the budget tests fall back to wall-clock
// time.
func cpuTime() (time.Duration, bool) { return 0, false }
