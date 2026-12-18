// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"testing"
	"time"
)

// The cache keeps at most its entries and bytes, the least recently
// used going first, and forgets an entry after its time.
func TestLRUBoundsAndExpiry(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	c := newLRU[int](2, 100, time.Minute, func() time.Time { return now })
	c.put("a", 1, 10)
	c.put("b", 2, 10)
	if _, ok := c.get("a"); !ok {
		t.Fatal("a")
	}
	c.put("c", 3, 10) // b is the least recently used
	if _, ok := c.get("b"); ok {
		t.Error("b kept past the entry limit")
	}
	c.put("d", 4, 95) // over the bytes: a and c go
	if _, ok := c.get("a"); ok {
		t.Error("a kept past the byte limit")
	}
	if v, ok := c.get("d"); !ok || v != 4 || c.used != 95 {
		t.Errorf("d %v %v used %d", v, ok, c.used)
	}
	c.put("big", 5, 101)
	if _, ok := c.get("big"); ok {
		t.Error("an entry larger than the cache is kept")
	}
	c.put("d", 6, 20)
	now = now.Add(time.Minute)
	if _, ok := c.get("d"); ok || c.used != 0 {
		t.Errorf("expired entry answered, used %d", c.used)
	}
	var none *lru[int]
	none.put("x", 1, 1)
	if _, ok := none.get("x"); ok {
		t.Error("nil cache")
	}
}
