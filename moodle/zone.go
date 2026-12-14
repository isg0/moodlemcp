// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"net/url"
	"strings"
)

// The user's time zone, as Moodle works it out (core_date::get_user_timezone,
// lib/classes/date.php in 4.5 and 5.3): the site's forced zone when the
// admin set one (forcetimezone not "99"), else the zone of the user's
// profile, else for "99" the site's default zone (timezone), else the PHP
// default of the server, which no web service shows. The site info names
// none of them. Two functions of the mobile service do:
//
//   - core_user_get_users_by_field (field id, the user's own id): the
//     profile's "timezone" ("Timezone code such as Australia/Perth, or 99
//     for default", user/externallib.php user_description). Moodle leaves
//     it out when the admin hides the field (hiddenuserfields) from users
//     without moodle/user:viewhiddendetails.
//   - tool_mobile_get_config (section locationsettings): the settings
//     "timezone" and "forcetimezone" (admin/tool/mobile/classes/api.php).
const (
	FnUserByField  = "core_user_get_users_by_field"
	FnMobileConfig = "tool_mobile_get_config"
)

// ZoneDefault is Moodle's value for "the default zone" ("99").
const ZoneDefault = "99"

// ZoneFunctions are the functions ZoneReqs asks.
func ZoneFunctions() []string { return []string{FnMobileConfig, FnUserByField} }

// ZoneReqs read the site's zones and the user's own profile zone. userID
// must be the token's user (WS.Info.UserID): the tools never ask for
// anybody else. They are Risky so they go last in a batch: a refusal
// there never cuts a tool's own requests short.
func ZoneReqs(userID int64) []Req {
	return []Req{
		{Function: FnMobileConfig, Params: url.Values{"section": {"locationsettings"}}, Risky: true},
		{Function: FnUserByField, Params: url.Values{"field": {"id"}, "values[0]": {itoa(userID)}}, Risky: true},
	}
}

// SiteZones are the site's zone settings; empty for a setting the answer
// did not hold.
type SiteZones struct {
	// Timezone is the site's default zone ("99": the server's PHP default).
	Timezone string
	// Force is the zone every user is given ("99": none forced).
	Force string
}

// SiteZonesOf decodes the answer of the first request of ZoneReqs.
func SiteZonesOf(r Res) (SiteZones, error) {
	var out struct {
		Settings []struct {
			Name  string          `json:"name"`
			Value json.RawMessage `json:"value"`
		} `json:"settings"`
	}
	if err := Decode(r, &out); err != nil {
		return SiteZones{}, err
	}
	var z SiteZones
	for _, s := range out.Settings {
		switch s.Name {
		case "timezone":
			z.Timezone = zoneText(s.Value)
		case "forcetimezone":
			z.Force = zoneText(s.Value)
		}
	}
	return z, nil
}

// UserZoneOf decodes the answer of the second request of ZoneReqs: the
// zone of the profile of userID, "" when Moodle does not show it.
func UserZoneOf(r Res, userID int64) (string, error) {
	var users []struct {
		ID       int64           `json:"id"`
		Timezone json.RawMessage `json:"timezone"`
	}
	if err := Decode(r, &users); err != nil {
		return "", err
	}
	for _, u := range users {
		if u.ID == userID {
			return zoneText(u.Timezone), nil
		}
	}
	return "", nil
}

// zoneText reads a zone sent as a string or, for "99", maybe as a number.
func zoneText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}
