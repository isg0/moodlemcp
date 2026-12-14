// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"reflect"
	"slices"
	"strings"
	"time"

	// The zone database in the binary: Windows and minimal systems have
	// none of their own, and a user's zone must resolve everywhere.
	_ "time/tzdata"

	"github.com/isg0/moodlemcp/moodle"
)

// Times are in the user's Moodle time zone, the zone Moodle itself shows
// the user's dates in (core_date::get_user_timezone): the site's forced
// zone, else the profile's zone, else for "99" (the default) the site's
// zone. moodlemcp reads them with the tool's first requests (no extra
// round trip; moodle.ZoneReqs) unless the host names the zone
// (ZoneSession). A zone that cannot be read or is no zone name falls back
// as Moodle does, down to UTC, and the answer says so (timezoneNote).

// ZoneSession is an optional extension of a Session: a host that knows
// the user's time zone (an IANA name such as "Europe/Berlin") returns it,
// and moodlemcp then reads none from Moodle. An empty or unknown name
// leaves it to the Moodle profile.
type ZoneSession interface {
	TimeZone() string
}

// zoned is embedded in every answer that carries times: the zone they
// are in, and why it is not the user's own when it could not be read.
type zoned struct {
	Timezone     string `json:"timezone,omitempty"`
	TimezoneNote string `json:"timezoneNote,omitempty"`
}

// Fixed notes of a zone that is not the profile's.
const (
	zoneNoteHidden  = "Moodle did not show the user's time zone; times are in the site's time zone."
	zoneNoteInvalid = "The user's Moodle time zone is not a zone name moodlemcp knows; times are in the site's time zone."
	zoneNoteUTC     = "Neither the user's nor the site's Moodle time zone could be read; times are in UTC."
)

// zoneState is the zone of one call, once known.
type zoneState struct {
	loc  *time.Location
	name string
	note string
	done bool
}

// zoneOf loads an IANA zone name; Moodle's "99" (the default), an empty
// value, "Local" (the server's zone, never the user's) and anything that
// is no zone name are not zones.
func zoneOf(name string) (*time.Location, bool) {
	if name == "" || name == moodle.ZoneDefault || name == "Local" || len(name) > 64 ||
		strings.ContainsFunc(name, notZoneRune) {
		return nil, false
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, false
	}
	return loc, true
}

// notZoneRune tells a rune that no IANA zone name holds.
func notZoneRune(r rune) bool {
	letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
	return !letter && (r < '0' || r > '9') && !strings.ContainsRune("/_+-", r)
}

// resolveZone works the zone out as Moodle does from what was read: the
// site's settings (siteOK: read) and the profile's zone (userOK: read
// and shown).
func resolveZone(site moodle.SiteZones, siteOK bool, user string, userOK bool) zoneState {
	pick := func(name, note string) zoneState {
		loc, _ := zoneOf(name)
		return zoneState{loc: loc, name: name, note: note, done: true}
	}
	if _, ok := zoneOf(site.Force); siteOK && ok {
		return pick(site.Force, "")
	}
	note := ""
	switch {
	case !userOK || user == "":
		note = zoneNoteHidden
	case user == moodle.ZoneDefault:
	default:
		if _, ok := zoneOf(user); ok {
			return pick(user, "")
		}
		note = zoneNoteInvalid
	}
	if _, ok := zoneOf(site.Timezone); siteOK && ok {
		return pick(site.Timezone, note)
	}
	return zoneState{loc: time.UTC, name: "UTC", note: zoneNoteUTC, done: true}
}

// hostZone takes the zone the host names (extension: Policy chain, then
// Session chain): a ZoneContextSession first, then a ZoneSession. An
// error, an empty or an unknown name leaves the zone to Moodle.
func (c *call) hostZone() {
	name := ""
	if zs, ok := extension[ZoneContextSession](c.p, c.s); ok {
		if n, err := zs.TimeZoneContext(c.ctx); err == nil {
			name = n
		}
	} else if zs, ok := extension[ZoneSession](c.p, c.s); ok {
		name = zs.TimeZone()
	}
	if loc, ok := zoneOf(strings.TrimSpace(name)); ok {
		c.zone = zoneState{loc: loc, name: loc.String(), done: true}
	}
}

// zoneReqs are the requests that read the zone, while the call wants one
// and has none yet: those of moodle.ZoneReqs the site offers. When it
// offers none, the zone is settled at once (UTC with a note).
func (c *call) zoneReqs() []moodle.Req {
	if !c.wantZone || c.zone.done {
		return nil
	}
	var out []moodle.Req
	for _, r := range moodle.ZoneReqs(c.ws.Info.UserID) {
		if c.ws.Has(r.Function) {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		c.zone = resolveZone(moodle.SiteZones{}, false, "", false)
	}
	return out
}

// takeZone settles the zone from the answers of zoneReqs (by function).
func (c *call) takeZone(res []moodle.Res) {
	var site moodle.SiteZones
	var user string
	siteOK, userOK := false, false
	for _, r := range res {
		switch r.Function {
		case moodle.FnMobileConfig:
			s, err := moodle.SiteZonesOf(r)
			site, siteOK = s, err == nil
		case moodle.FnUserByField:
			u, err := moodle.UserZoneOf(r, c.ws.Info.UserID)
			user, userOK = u, err == nil
		}
	}
	c.zone = resolveZone(site, siteOK, user, userOK)
}

// send runs requests through the session; the first run of a call that
// wants a zone carries the zone requests along (last in the batch).
func (c *call) send(reqs []moodle.Req) ([]moodle.Res, error) {
	z := c.zoneReqs()
	if len(z) == 0 {
		return c.ws.Run(c.ctx, reqs)
	}
	res, err := c.ws.Run(c.ctx, append(slices.Clip(reqs), z...))
	if len(res) != len(reqs)+len(z) {
		c.zone = resolveZone(moodle.SiteZones{}, false, "", false)
		return res, err
	}
	c.takeZone(res[len(reqs):])
	return res[:len(reqs)], err
}

// location is the call's zone, read now when no request carried it (UTC
// for a call that wants none).
func (c *call) location() *time.Location {
	if !c.zone.done {
		if !c.wantZone {
			return time.UTC
		}
		if z := c.zoneReqs(); len(z) > 0 {
			res, _ := c.ws.Run(c.ctx, z)
			c.takeZone(res)
		}
	}
	return c.zone.loc
}

// at is a Unix time in the call's zone, to the minute; nil for none.
func (c *call) at(sec int64) *stamp { return minuteAt(sec, c.location()) }

// in is a time in the call's zone.
func (c *call) in(t time.Time) stamp { return stamp(t.In(c.location())) }

// startOfDay is the start of t's calendar day in t's zone (DST-safe: a
// day may have 23 or 25 hours).
func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// withZone names the call's zone in an answer that has the zoned fields.
func (c *call) withZone(v any) any {
	if !c.zone.done {
		return v
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Struct {
		return v
	}
	if _, ok := rv.Type().FieldByName("zoned"); !ok {
		return v
	}
	cp := reflect.New(rv.Type()).Elem()
	cp.Set(rv)
	cp.FieldByName("Timezone").SetString(c.zone.name)
	cp.FieldByName("TimezoneNote").SetString(c.zone.note)
	return cp.Interface()
}

// hasZone tells whether an output schema names the zone.
func hasZone(schema map[string]any) bool {
	props, _ := schema["properties"].(map[string]any)
	_, ok := props["timezone"]
	return ok
}
