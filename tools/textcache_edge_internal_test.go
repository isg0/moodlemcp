// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"testing"
	"time"
)

// An entry exactly as large as the whole cache is kept, and entries
// that fill the cache to the byte all stay: only going over drops one.
func TestLRUKeepsWhatFitsExactly(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	c := newLRU[int](4, 100, time.Minute, func() time.Time { return now })
	c.put("whole", 1, 100)
	if _, ok := c.get("whole"); !ok {
		t.Error("an entry the size of the cache is not kept")
	}
	c.put("a", 2, 60)
	c.put("b", 3, 40)
	for _, k := range []string{"a", "b"} {
		if _, ok := c.get(k); !ok {
			t.Errorf("%s dropped though the cache is just full", k)
		}
	}
	if c.used != 100 {
		t.Errorf("used %d", c.used)
	}
}
