// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package confirmtest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/tools"
)

// shortNonces forgets a nonce one second after its claim, long before it
// expires.
type shortNonces struct {
	tools.ConfirmStore
	mu      sync.Mutex
	claimed map[string]time.Time
}

func (s *shortNonces) ClaimNonce(_ context.Context, key string, _, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at, ok := s.claimed[key]; ok && now.Sub(at) < time.Second {
		return false, nil
	}
	s.claimed[key] = now
	return true, nil
}

// evicting makes room when full by dropping its oldest token instead of
// refusing.
type evicting struct {
	mu    sync.Mutex
	order []string
	open  map[string]string
	inner tools.ConfirmStore
}

func (s *evicting) PutToken(_ context.Context, key, bind string, _, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) >= tools.MaxPendingConfirmations {
		delete(s.open, s.order[0])
		s.order = s.order[1:]
	}
	s.order = append(s.order, key)
	s.open[key] = bind
	return nil
}

func (s *evicting) TakeToken(_ context.Context, key string, _ time.Time) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.open[key]
	delete(s.open, key)
	return b, ok, nil
}

func (s *evicting) ClaimNonce(ctx context.Context, key string, exp, now time.Time) (bool, error) {
	return s.inner.ClaimNonce(ctx, key, exp, now)
}

// The suite catches a store that forgets nonces before they expire and
// one that evicts its oldest token when full.
func TestTheSuiteCatchesForgetfulStores(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		check string
		store func() tools.ConfirmStore
	}{
		{"Expiry", func() tools.ConfirmStore {
			return &shortNonces{ConfirmStore: tools.NewMemoryConfirmStore(), claimed: map[string]time.Time{}}
		}},
		{"Cap", func() tools.ConfirmStore {
			return &evicting{open: map[string]string{}, inner: tools.NewMemoryConfirmStore()}
		}},
	} {
		for _, ch := range checks {
			if ch.name != c.check {
				continue
			}
			r := &recorder{ctx: t.Context()}
			var wg sync.WaitGroup
			wg.Go(func() { ch.run(r, c.store(), time.Now()) })
			wg.Wait()
			if !r.failed.Load() {
				t.Errorf("the forgetful store passed %s", c.check)
			}
		}
	}
}
