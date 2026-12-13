// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

// Package admission computes where a student stands toward the admission
// to a module exam from exercise points: a rule (a combined minimum, a
// per-sheet minimum, sheets that may fail, the expected number of sheets,
// groups by exercise type) applied to the sheets' achieved and maximum
// points.
//
// The package never invents a rule. A rule comes from the caller (the
// user said it) or from a host that stored the user's confirmed rule; the
// JSON form is the same as the host app's, so a host can pass its stored rule
// through unchanged. Without a rule, Compute returns the points only
// (state no_rule).
package admission

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
)

// Unit says how a minimum is measured.
type Unit string

// Units of a minimum.
const (
	Percent Unit = "percent"
	Points  Unit = "points"
)

// Min is a minimum in percent of the points that can be reached, or in
// points.
type Min struct {
	Value float64 `json:"value"`
	Unit  Unit    `json:"unit"`
}

// Group is a set of sheets of one exercise type (theory, programming)
// with its own minimum. A sheet belongs to the first group with a keyword
// its title contains (case ignored).
type Group struct {
	Name  string   `json:"name"`
	Match []string `json:"match"`
	Min   Min      `json:"min"`
}

// Rule is a module's admission rule. Every part is optional, but a rule
// has at least one condition.
type Rule struct {
	// Combined is the minimum over all counted sheets.
	Combined *Min `json:"combined,omitempty"`
	// PerSheet is the minimum on each sheet.
	PerSheet *Min `json:"perSheet,omitempty"`
	// AllowedFails is how many sheets may miss the per-sheet minimum
	// (without one: may be graded with no points). Nil is none.
	AllowedFails *int `json:"allowedFails,omitempty"`
	// ExpectedSheets is how many sheets the term has; sheets not
	// published yet count as open with an estimated maximum.
	ExpectedSheets *int `json:"expectedSheets,omitempty"`
	// Groups are minimums per exercise type.
	Groups []Group `json:"groups,omitempty"`
}

// Limits of a rule.
const (
	maxGroups       = 6
	maxKeywords     = 8
	maxKeywordLen   = 40
	maxGroupNameLen = 60
	maxPointsValue  = 9999
	// MaxSheets bounds expectedSheets and allowedFails.
	MaxSheets = 60
)

func (m Min) validate(what string) error {
	if m.Unit != Percent && m.Unit != Points {
		return fmt.Errorf("%s: unit must be percent or points", what)
	}
	if math.IsNaN(m.Value) || m.Value <= 0 {
		return fmt.Errorf("%s: the minimum must be above 0", what)
	}
	if m.Unit == Percent && m.Value > 100 {
		return fmt.Errorf("%s: a percentage must be at most 100", what)
	}
	if m.Unit == Points && m.Value > maxPointsValue {
		return fmt.Errorf("%s: at most %d points", what, maxPointsValue)
	}
	return nil
}

func cleanText(s string, maxLen int) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > maxLen {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// Normalize checks a rule and returns it with trimmed names and keywords.
func (r Rule) Normalize() (Rule, error) {
	out := Rule{Combined: r.Combined, PerSheet: r.PerSheet, AllowedFails: r.AllowedFails, ExpectedSheets: r.ExpectedSheets}
	if r.Combined != nil {
		if err := r.Combined.validate("combined"); err != nil {
			return Rule{}, err
		}
	}
	if r.PerSheet != nil {
		if err := r.PerSheet.validate("per sheet"); err != nil {
			return Rule{}, err
		}
	}
	if r.AllowedFails != nil && (*r.AllowedFails < 0 || *r.AllowedFails > MaxSheets) {
		return Rule{}, fmt.Errorf("allowed fails: 0 to %d", MaxSheets)
	}
	if r.ExpectedSheets != nil && (*r.ExpectedSheets < 1 || *r.ExpectedSheets > MaxSheets) {
		return Rule{}, fmt.Errorf("expected sheets: 1 to %d", MaxSheets)
	}
	if len(r.Groups) > maxGroups {
		return Rule{}, fmt.Errorf("at most %d groups", maxGroups)
	}
	seen := map[string]bool{}
	for i, g := range r.Groups {
		name, ok := cleanText(g.Name, maxGroupNameLen)
		if !ok {
			return Rule{}, fmt.Errorf("group %d: a name of 1 to %d characters", i+1, maxGroupNameLen)
		}
		if seen[strings.ToLower(name)] {
			return Rule{}, fmt.Errorf("group %q: names must differ", name)
		}
		seen[strings.ToLower(name)] = true
		if len(g.Match) == 0 || len(g.Match) > maxKeywords {
			return Rule{}, fmt.Errorf("group %q: 1 to %d keywords", name, maxKeywords)
		}
		ng := Group{Name: name, Min: g.Min}
		for _, k := range g.Match {
			kw, ok := cleanText(k, maxKeywordLen)
			if !ok {
				return Rule{}, fmt.Errorf("group %q: keywords of 1 to %d characters", name, maxKeywordLen)
			}
			ng.Match = append(ng.Match, kw)
		}
		if err := g.Min.validate("group " + name); err != nil {
			return Rule{}, err
		}
		out.Groups = append(out.Groups, ng)
	}
	if out.Combined == nil && out.PerSheet == nil && out.AllowedFails == nil && len(out.Groups) == 0 {
		return Rule{}, errors.New("a rule needs at least one minimum")
	}
	return out, nil
}

// Parse reads a stored rule (the host app's JSON form); a broken one reads as
// an error.
func Parse(raw []byte) (Rule, error) {
	var r Rule
	if err := json.Unmarshal(raw, &r); err != nil {
		return Rule{}, err
	}
	return r.Normalize()
}
