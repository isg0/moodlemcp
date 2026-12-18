// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"container/list"
	"encoding/json"
	"sync"
	"time"

	"github.com/isg0/moodlemcp/doctext"
)

// The caches of moodle_read_file and moodle_search's includeFiles.
const (
	// A few extracted texts (64 MB in all at most) for ten minutes: a
	// long file is read in several calls, a search reads the same
	// files again.
	textCacheEntries = 8
	textCacheBytes   = 64 << 20
	textCacheTTL     = 10 * time.Minute
	// A file's place in its course for a minute: the check fetches the
	// course's contents, most of the time of a read.
	checkCacheEntries = 1024
	checkCacheTTL     = time.Minute
)

// cachedText is an extracted file: the Doc (read-only, safe to share)
// and what the answer says of the file.
type cachedText struct {
	doc   *doctext.Doc
	name  string
	bytes int
}

// fileMeta is what the course's contents say of a file: when it was
// last changed and its size (0 when they do not say, as for a section
// summary's file).
type fileMeta struct {
	modified, size int64
}

// cacheKey is the key of a cache entry: a keyed hash of what names it,
// the site, the connection and the user's token (false without a
// registry or a token).
func (c *call) cacheKey(reg *Registry, what string, parts ...any) (string, bool) {
	if reg == nil {
		return "", false
	}
	tok, err := c.s.Token(c.ctx)
	if err != nil {
		return "", false
	}
	args, err := json.Marshal(append([]any{c.ws.Base.String()}, parts...))
	if err != nil {
		return "", false
	}
	return reg.confirm.binding(what, args, c.s.ID(), tok), true
}

// lru is a small in-memory cache: at most max entries and maxBytes in
// all, each kept for ttl, the least recently used dropped first. It
// lives as long as the registry: nothing is written to disk, so a
// restarted server starts empty. Its keys are keyed hashes of the site,
// the connection and the user's token (Registry.cacheKey), so one user's
// entries never answer another's.
type lru[V any] struct {
	mu       sync.Mutex
	max      int
	maxBytes int64
	ttl      time.Duration
	now      func() time.Time
	order    *list.List
	byKey    map[string]*list.Element
	used     int64
}

type lruItem[V any] struct {
	key   string
	val   V
	size  int64
	until time.Time
}

func newLRU[V any](maxEntries int, maxBytes int64, ttl time.Duration, now func() time.Time) *lru[V] {
	return &lru[V]{max: maxEntries, maxBytes: maxBytes, ttl: ttl, now: now, order: list.New(), byKey: map[string]*list.Element{}}
}

// get returns the value of a key that has not expired.
func (c *lru[V]) get(key string) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byKey[key]
	if !ok {
		return zero, false
	}
	it := e.Value.(*lruItem[V])
	if !c.now().Before(it.until) {
		c.drop(e)
		return zero, false
	}
	c.order.MoveToFront(e)
	return it.val, true
}

// put keeps a value of size bytes; one larger than the whole cache is
// not kept.
func (c *lru[V]) put(key string, val V, size int64) {
	if c == nil || size > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.byKey[key]; ok {
		c.drop(e)
	}
	c.byKey[key] = c.order.PushFront(&lruItem[V]{key: key, val: val, size: size, until: c.now().Add(c.ttl)})
	c.used += size
	for c.order.Len() > c.max || c.used > c.maxBytes {
		c.drop(c.order.Back())
	}
}

func (c *lru[V]) drop(e *list.Element) {
	it := e.Value.(*lruItem[V])
	c.order.Remove(e)
	delete(c.byKey, it.key)
	c.used -= it.size
}
