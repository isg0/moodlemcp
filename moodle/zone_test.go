// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// The zone requests read the site's zone settings and the user's own
// profile zone in one batch, last in it.
func TestZoneReqsReadTheSiteAndTheProfile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		zone     testmoodle.Zone
		user     string
		site     moodle.SiteZones
		batchEnd bool
	}{
		{"default", testmoodle.Zone{User: "99", Site: "Europe/Berlin", Force: "99"}, "99", moodle.SiteZones{Timezone: "Europe/Berlin", Force: "99"}, true},
		{"own zone", testmoodle.Zone{User: "Asia/Tokyo", Site: "Europe/Berlin", Force: "99"}, "Asia/Tokyo", moodle.SiteZones{Timezone: "Europe/Berlin", Force: "99"}, true},
		{"hidden field", testmoodle.Zone{User: "Asia/Tokyo", UserHidden: true, Site: "UTC", Force: "America/New_York"}, "", moodle.SiteZones{Timezone: "UTC", Force: "America/New_York"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := testmoodle.New(t)
			f.Lock(func() { f.Zone = c.zone })
			ws := open(t, f)
			reqs := append([]moodle.Req{moodle.UsersCoursesReq(testmoodle.UserID)}, moodle.ZoneReqs(testmoodle.UserID)...)
			res, err := ws.Run(t.Context(), reqs)
			if err != nil {
				t.Fatal(err)
			}
			site, err := moodle.SiteZonesOf(res[1])
			if err != nil || site != c.site {
				t.Errorf("site zones %+v %v, want %+v", site, err, c.site)
			}
			user, err := moodle.UserZoneOf(res[2], testmoodle.UserID)
			if err != nil || user != c.user {
				t.Errorf("user zone %q %v, want %q", user, err, c.user)
			}
			if got := f.Params[moodle.FnMobileConfig].Get("section"); got != "locationsettings" {
				t.Errorf("section %q", got)
			}
		})
	}
}

// A zone of a profile that is not the user's is not the user's zone; a
// number (an old "99") still reads.
func TestUserZoneOfReadsOnlyTheUser(t *testing.T) {
	t.Parallel()
	res := moodle.Res{Function: moodle.FnUserByField, Raw: json.RawMessage(`[{"id":7,"timezone":"Asia/Tokyo"}]`)}
	if got, err := moodle.UserZoneOf(res, testmoodle.UserID); err != nil || got != "" {
		t.Errorf("another user's zone: %q %v", got, err)
	}
	res.Raw = json.RawMessage(`[{"id":` + strconv.FormatInt(testmoodle.UserID, 10) + `,"timezone":99}]`)
	if got, err := moodle.UserZoneOf(res, testmoodle.UserID); err != nil || got != "99" {
		t.Errorf("numeric 99: %q %v", got, err)
	}
	cfg := moodle.Res{Function: moodle.FnMobileConfig, Raw: json.RawMessage(`{"settings":[{"name":"timezone","value":" Europe/Berlin "},{"name":"other","value":"x"}]}`)}
	if got, err := moodle.SiteZonesOf(cfg); err != nil || got != (moodle.SiteZones{Timezone: "Europe/Berlin"}) {
		t.Errorf("site zones %+v %v", got, err)
	}
}
