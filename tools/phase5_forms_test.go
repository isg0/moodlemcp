// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A wrong date names the form it wants.
func TestPatternErrorsNameTheForm(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.fails(tools.ToolDue, `{"termFrom":"12/01/2026"}`, "termFrom has the wrong form: use YYYY-MM-DD")
	e.fails(tools.ToolWhatsNew, `{"since":"yesterday"}`, "since has the wrong form: use a date YYYY-MM-DD or a date-time")
}

// The confirm property is short and still says when to send it.
func TestConfirmPropertyIsShort(t *testing.T) {
	t.Parallel()
	tl, _ := newEnv(t).reg.Lookup(tools.ToolMarkDone)
	props, _ := tl.InputSchema["properties"].(map[string]any)
	c, _ := props["confirm"].(map[string]any)
	d, _ := c["description"].(string)
	if len(d) > 110 || !strings.Contains(d, "after the user agreed") {
		t.Errorf("confirm description (%d bytes): %s", len(d), d)
	}
}

// A pending write expires in the user's zone as the host names it.
func TestPendingExpiresInTheHostsZone(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	s := &zoneSession{StaticSession: e.sess, zone: "America/New_York"}
	a, err := e.reg.Call(t.Context(), s, e.pol, tools.ToolMarkDone, []byte(`{"cmid":502}`), tools.Confirm{})
	if err != nil || a.Pending == nil {
		t.Fatalf("%v %+v", err, a)
	}
	if loc := a.Pending.Expires.Location().String(); loc != "America/New_York" {
		t.Errorf("expires in %s", loc)
	}
}
