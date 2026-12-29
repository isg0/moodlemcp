// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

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
	// zoneNoteServer: the site keeps the server's zone (99), which Moodle
	// does not show.
	zoneNoteServer = "The site's Moodle time zone is the server's own, which Moodle does not show; times are in UTC."
)

// offsetNote names a legacy numeric offset of the user's profile that
// Moodle maps to no zone.
func offsetNote(off float64) string {
	return "The user's Moodle time zone is the old offset UTC" + signed(off) +
		", which Moodle maps to no zone; times are in the site's time zone."
}

// signed is an offset with its sign ("+5.25", "-13").
func signed(off float64) string {
	s := strconv.FormatFloat(off, 'f', -1, 64)
	if off >= 0 {
		s = "+" + s
	}
	return s
}

// legacyZone maps the numeric offsets of old Moodle profiles ("2",
// "-5.0", "UTC+3", "GMT-1", "5.5") as core_date::normalise_timezone does //nolint:misspell // British on purpose: Moodle function name
// (lib/classes/date.php, 4.5 and 5.3): whole hours -12 to 14 to
// Etc/GMT zones (whose sign is reversed), four half hours to a city, any
// other number rounded toward zero. off is the offset when name is a
// number; ok is false when Moodle maps it to nothing.
func legacyZone(name string) (zone string, off float64, numeric, ok bool) {
	half := map[string]string{"4.5": "Asia/Kabul", "5.5": "Asia/Kolkata", "6.5": "Asia/Yangon", "9.5": "Australia/Darwin"}
	if z, ok := half[name]; ok {
		return z, 0, true, true
	}
	n := name
	for _, p := range []string{"UTC", "GMT"} {
		// A bare "UTC" or "GMT" is a zone name of its own.
		if rest, found := strings.CutPrefix(n, p); found && rest != "" && (rest[0] == '+' || rest[0] == '-') {
			if _, err := strconv.Atoi(rest); err != nil {
				return "", 0, false, false
			}
			n = rest
		}
	}
	v, err := strconv.ParseFloat(n, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return "", 0, false, false
	}
	h := int(v) // toward zero, as PHP's (int)
	if h < -12 || h > 14 {
		return "", v, true, false
	}
	switch {
	case h < 0:
		return "Etc/GMT+" + strconv.Itoa(-h), v, true, true
	case h > 0:
		return "Etc/GMT-" + strconv.Itoa(h), v, true, true
	}
	return "Etc/GMT", v, true, true
}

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
	if z, _, numeric, ok := legacyZone(name); numeric {
		if !ok {
			return nil, false
		}
		name = z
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
	return !letter && (r < '0' || r > '9') && !strings.ContainsRune("/_+-.", r)
}

// resolveZone works the zone out as Moodle does from what was read: the
// site's settings (siteOK: read) and the profile's zone (userOK: read
// and shown).
func resolveZone(site moodle.SiteZones, siteOK bool, user string, userOK bool) zoneState {
	pick := func(name, note string) zoneState {
		loc, _ := zoneOf(name)
		if _, _, numeric, _ := legacyZone(name); numeric {
			name = loc.String() // the zone Moodle maps an old offset to
		}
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
		if _, off, numeric, _ := legacyZone(user); numeric {
			note = offsetNote(off)
		}
	}
	if _, ok := zoneOf(site.Timezone); siteOK && ok {
		return pick(site.Timezone, note)
	}
	if siteOK && site.Timezone == moodle.ZoneDefault {
		return zoneState{loc: time.UTC, name: "UTC", note: zoneNoteServer, done: true}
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
		res, err := c.ws.Run(c.ctx, reqs)
		c.saw(res)
		return res, err
	}
	res, err := c.ws.Run(c.ctx, append(slices.Clip(reqs), z...))
	c.saw(res)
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

// knownZone is the user's zone and whether it is known: false for a call
// that reads none, and for UTC standing in for a zone Moodle did not show.
func (c *call) knownZone() (*time.Location, bool) {
	if !c.wantZone && !c.zone.done {
		return time.UTC, false
	}
	loc := c.location()
	return loc, c.zone.note != zoneNoteUTC && c.zone.note != zoneNoteServer
}

// at is a Unix time in the call's zone, to the minute; nil for none.
func (c *call) at(sec int64) *stamp { return minuteAt(sec, c.location()) }

// in is a time in the call's zone.
func (c *call) in(t time.Time) stamp { return stamp(t.In(c.location())) }

// dayStart is the first instant of a calendar day in loc (d may overflow
// the month, as in time.Date). Where a zone skips midnight (Santiago and
// Havana start summer time at 00:00), time.Date gives 23:00 of the day
// before; the day then starts at the end of the gap, which lies on a
// quarter hour.
func dayStart(y int, m time.Month, d int, loc *time.Location) time.Time {
	noon := time.Date(y, m, d, 12, 0, 0, 0, loc) // the calendar day, clear of any gap
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	for t.Before(noon) && (t.Day() != noon.Day() || t.Month() != noon.Month()) {
		t = t.Add(15 * time.Minute)
	}
	return t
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
