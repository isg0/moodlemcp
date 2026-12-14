// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/tools"
	"github.com/isg0/moodlemcp/tools/confirmtest"
)

// A host whose Session.ID is the same for several users (the site's
// host) still binds a confirmation to the user: another token cannot
// redeem it.
func TestConfirmationBoundToTheUsersToken(t *testing.T) {
	t.Parallel()
	for _, mode := range []tools.Mode{tools.ModeToken, tools.ModeMRTR} {
		e := writeEnv(t)
		args := `{"cmid":502}`
		p := e.preview(tools.ToolMarkDone, args, tools.Confirm{Mode: mode})
		other := &tools.StaticSession{SiteURL: e.sess.SiteURL, TokenValue: "another-users-token-0123456789"}
		if other.ID() != e.sess.ID() {
			t.Fatal("the sessions differ in ID; the test needs the same")
		}
		c, call := tools.Confirm{Mode: mode}, args
		if mode == tools.ModeMRTR {
			c.State, c.Answered, c.Accepted = p.State, true, true
		} else {
			call = withConfirm(args, p.Token)
		}
		a, err := e.reg.Call(t.Context(), other, e.pol, tools.ToolMarkDone, []byte(call), c)
		if err != nil || !strings.Contains(a.Err, "belongs to another call") || writes(e) != 0 {
			t.Errorf("mode %d: another user's token confirmed: %v %q, %d writes", mode, err, a.Err, writes(e))
		}
	}
}

// A shared ConfirmKey without a shared ConfirmStore would let an MRTR
// state confirm once per replica: New refuses it.
func TestConfirmKeyNeedsAConfirmStore(t *testing.T) {
	t.Parallel()
	if _, err := tools.New(clientFor(), tools.Options{ConfirmKey: []byte(strings.Repeat("k", 32))}); err == nil {
		t.Error("New took a ConfirmKey without a ConfirmStore")
	}
}

// wallClockStore forgets entries by the wall clock, as a cache with
// expiring keys does, besides comparing with the now it is given.
type wallClockStore struct{ tools.ConfirmStore }

func (w wallClockStore) PutToken(ctx context.Context, key, bind string, expires, now time.Time) error {
	if time.Now().After(expires) {
		return nil // the cache drops it at once
	}
	return w.ConfirmStore.PutToken(ctx, key, bind, expires, now)
}

func (w wallClockStore) ClaimNonce(ctx context.Context, nonce string, expires, now time.Time) (bool, error) {
	if time.Now().After(expires) {
		return true, nil // kept for no time at all
	}
	return w.ConfirmStore.ClaimNonce(ctx, nonce, expires, now)
}

// The suite's clock is the wall clock, so a store whose keys expire in
// real time passes it.
func TestConformanceWithAWallClockStore(t *testing.T) {
	t.Parallel()
	confirmtest.Run(t, func(*testing.T) tools.ConfirmStore { return wallClockStore{tools.NewMemoryConfirmStore()} })
}
