// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// A tool that names no functions reaches none; only the generic call
// opens without a limit, and says so.
func TestOpenWithoutFunctionsReachesNone(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	k := &kit{client: mc, now: time.Now, reg: &Registry{}}
	sess := &StaticSession{SiteURL: site, TokenValue: testmoodle.Token}
	pol := &StaticPolicy{}
	req := moodle.UserGroupsReq(testmoodle.CourseAlgo, testmoodle.UserID)

	c, err := k.open(t.Context(), sess, pol)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.one(req); !errors.Is(err, moodle.ErrNotForTool) {
		t.Errorf("a tool without functions reached %s: %v", req.Function, err)
	}
	c, err = k.openUnrestricted(t.Context(), sess, pol)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.one(req); err != nil {
		t.Errorf("the unrestricted open refused %s: %v", req.Function, err)
	}
	if !wantsFull("full") || wantsFull("") || wantsFull("concise") {
		t.Error("wantsFull")
	}
}
