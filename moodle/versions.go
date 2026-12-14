// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"regexp"
	"strings"
)

// Line is a Moodle line moodlemcp supports: Name is its major.minor
// ("4.5"), Kind why it is supported, Tested the release whose source the
// answer shapes were checked against and the fake Moodle models.
type Line struct {
	Name   string
	Kind   string
	Tested string
}

// supportedLines are the supported lines, newest last; docs/moodle-versions.md
// lists the same (a test keeps them in step). When Moodle releases a new
// LTS or a new stable line, the lines move with it.
var supportedLines = []Line{
	{Name: "4.5", Kind: "LTS 4.5", Tested: "4.5.17"},
	{Name: "5.3", Kind: "newest 5.x", Tested: "5.3.2"},
}

// SupportedLines returns the supported lines (a copy).
func SupportedLines() []Line { return append([]Line(nil), supportedLines...) }

// The verdicts of Support.
const (
	SupportDevelopment = "not supported (development version)"
	SupportNotTested   = "not tested"
)

var reRelease = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.(\d+))?(\S*)`)

// Support tells how moodlemcp supports a site's Moodle release (the site
// info's release, such as "4.5.2+ (Build: 20250221)"): "supported (LTS
// 4.5)", "supported (newest 5.x)", "not supported (development
// version)" for a dev, alpha, beta or release candidate build, or "not
// tested" for any other line (and a release it cannot read). It looks
// nothing up: the lines are those of this build.
func Support(release string) string {
	m := reRelease.FindStringSubmatch(strings.TrimSpace(release))
	if m == nil {
		return SupportNotTested
	}
	suffix := strings.ToLower(m[4])
	for _, dev := range []string{"dev", "alpha", "beta", "rc"} {
		if strings.Contains(suffix, dev) {
			return SupportDevelopment
		}
	}
	for _, l := range supportedLines {
		if m[1]+"."+m[2] == l.Name {
			return "supported (" + l.Kind + ")"
		}
	}
	return SupportNotTested
}

// IsSupported tells whether a release is of a supported line (not a
// development build).
func IsSupported(release string) bool { return strings.HasPrefix(Support(release), "supported (") }

// SupportText is Support as a sentence for people: "Moodle 4.5.17:
// supported (LTS 4.5)", the release without its build.
func SupportText(release string) string {
	short, _, _ := strings.Cut(strings.TrimSpace(release), " (")
	short = Clip(short, 40)
	if short == "" {
		short = "(release unknown)"
	}
	return "Moodle " + short + ": " + Support(release)
}
