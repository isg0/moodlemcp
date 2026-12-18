// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A graph answer that does not reach Moodle shows its times in the
// host's zone when the host names one; without one and before any sync
// has read the user's zone, in UTC with a note that says so.
func TestGraphQueryZoneWithoutSync(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	v := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"Algebra"}`)
	if v["timezone"] != "UTC" || v["timezoneNote"] == nil {
		t.Errorf("before a sync: zone %v, note %v", v["timezone"], v["timezoneNote"])
	}
	a, err := e.reg.Call(t.Context(), &zoneSession{StaticSession: e.sess, zone: "America/New_York"}, e.pol, tools.ToolGraphQuery,
		[]byte(`{"ask":"search","text":"Algebra"}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("host zone: %v %v", err, a)
	}
	v = map[string]any{}
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	if v["timezone"] != "America/New_York" || v["timezoneNote"] != nil {
		t.Errorf("host zone: zone %v, note %v", v["timezone"], v["timezoneNote"])
	}
}
