// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// sourceSession is a host session that says where its token came from.
type sourceSession struct {
	*tools.StaticSession
	src string
}

func (s *sourceSession) TokenSource() string { return s.src }

// moodle_list_functions answers the setup too: the user's time zone, the
// write mode, the number of tools offered and, when the host says, where
// the token came from (never the token).
func TestListFunctionsTellsTheSetup(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
	v := e.ok(tools.ToolListFunctions, `{"filter":"site_info"}`)
	setup := obj(v["setup"])
	if setup == nil {
		t.Fatalf("no setup: %v", v)
	}
	if setup["timezone"] != "Asia/Tokyo" || setup["writes"] != "off" || setup["credentialSource"] != nil ||
		setup["tools"] != float64(len(e.reg.Allowed(e.pol))) {
		t.Errorf("setup: %v", setup)
	}
	if e.f.Count(moodle.FnUserByField) != 1 {
		t.Errorf("the profile zone was read %d times", e.f.Count(moodle.FnUserByField))
	}

	// Writes on, a host session that names its token source.
	e.pol.Write = true
	s := &sourceSession{StaticSession: e.sess, src: "the keyring"}
	a, err := e.reg.Call(t.Context(), s, e.pol, tools.ToolListFunctions, json.RawMessage(`{}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("list_functions: %v %v", err, a)
	}
	if strings.Contains(string(a.Value), testmoodle.Token) {
		t.Fatal("the answer holds the token")
	}
	var w map[string]any
	if err := json.Unmarshal(a.Value, &w); err != nil {
		t.Fatal(err)
	}
	setup = obj(w["setup"])
	if setup["writes"] != "on: every write asks for confirmation" || setup["credentialSource"] != "the keyring" ||
		setup["tools"] != float64(len(e.reg.Allowed(e.pol))) {
		t.Errorf("setup with writes: %v", setup)
	}

	// A site without the zone functions: UTC with the note why.
	e.f.Offer(moodle.FnUserByField, false)
	e.f.Offer(moodle.FnMobileConfig, false)
	setup = obj(e.ok(tools.ToolListFunctions, `{}`)["setup"])
	if setup["timezone"] != "UTC" || setup["timezoneNote"] == nil {
		t.Errorf("setup without zone functions: %v", setup)
	}
}
