// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package confirmtest

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/tools"
)

// recorder is a testing.TB that records failures; Fatalf ends the
// check's goroutine as testing.T does.
type recorder struct {
	testing.TB
	ctx    context.Context
	failed atomic.Bool
}

func (r *recorder) Helper()                  {}
func (r *recorder) Context() context.Context { return r.ctx }
func (r *recorder) Errorf(string, ...any)    { r.failed.Store(true) }
func (r *recorder) Fatalf(string, ...any)    { r.failed.Store(true); runtime.Goexit() }

// leaky never forgets and never refuses: every token and nonce works
// again and again.
type leaky struct{}

func (leaky) PutToken(context.Context, string, string, time.Time, time.Time) error { return nil }
func (leaky) TakeToken(context.Context, string, time.Time) (string, bool, error) {
	return "other", true, nil
}
func (leaky) ClaimNonce(context.Context, string, time.Time, time.Time) (bool, error) {
	return true, nil
}

// broken fails every operation, PutToken only with putFails (else it
// keeps the token in mem).
type broken struct {
	putFails bool
	mem      tools.ConfirmStore
}

var errDown = errors.New("down")

func (b broken) PutToken(ctx context.Context, k, v string, e, n time.Time) error {
	if b.putFails {
		return errDown
	}
	return b.mem.PutToken(ctx, k, v, e, n)
}
func (broken) TakeToken(context.Context, string, time.Time) (string, bool, error) {
	return "", false, errDown
}
func (broken) ClaimNonce(context.Context, string, time.Time, time.Time) (bool, error) {
	return false, errDown
}

// The suite itself catches broken stores: every check fails for each of
// them.
func TestTheSuiteCatchesBrokenStores(t *testing.T) {
	t.Parallel()
	stores := map[string]func() tools.ConfirmStore{
		"leaky":          func() tools.ConfirmStore { return leaky{} },
		"all errors":     func() tools.ConfirmStore { return broken{putFails: true} },
		"put only works": func() tools.ConfirmStore { return broken{mem: tools.NewMemoryConfirmStore()} },
	}
	for name, newStore := range stores {
		for _, c := range checks {
			r := &recorder{ctx: t.Context()}
			var wg sync.WaitGroup
			wg.Go(func() { c.run(r, newStore(), time.Now()) })
			wg.Wait()
			if !r.failed.Load() {
				t.Errorf("%s store passed %s", name, c.name)
			}
		}
	}
}
