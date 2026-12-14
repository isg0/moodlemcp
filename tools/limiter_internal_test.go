// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"fmt"
	"testing"
	"time"
)

func TestLimiterForgetsQuietKeys(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_000_000, 0)
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	for i := range 100 {
		l.Allow(fmt.Sprint("caller ", i))
	}
	now = now.Add(2 * time.Minute)
	l.Allow("caller 0")
	if n := len(l.hits); n != 1 {
		t.Errorf("%d keys kept after their window ended", n)
	}
}

func TestNewLimiterAllowsAtLeastOneCall(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, -5} {
		l := NewLimiter(n, time.Minute)
		if ok, _ := l.Allow("k"); !ok {
			t.Errorf("NewLimiter(%d) refused the first call", n)
		}
		if ok, wait := l.Allow("k"); ok || wait <= 0 {
			t.Errorf("NewLimiter(%d) allowed a second call", n)
		}
	}
}
