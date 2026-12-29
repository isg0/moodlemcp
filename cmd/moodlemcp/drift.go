// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/isg0/moodlemcp/drift"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// maxDriftFile caps the drift record's file.
const maxDriftFile = 8 << 20

// driftPath is the drift record's file: config.drift.json next to
// config.json, "" without a config file.
func (c *config) driftPath() string {
	if c.cfgPath == "" {
		return ""
	}
	return strings.TrimSuffix(c.cfgPath, ".json") + ".drift.json"
}

// driftWatch is the run's drift watch. Without a config folder, or when
// something other than a file is at its path, it lives in memory only.
func (c *config) driftWatch() *drift.Watch {
	o := drift.Options{Fields: moodle.ReadFields, Optional: moodle.OptionalField}
	if path := c.driftPath(); path != "" {
		o.Load = func() ([]byte, error) { return readSmallFile(path, maxDriftFile) }
		o.Save = func(raw []byte) error {
			if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() || err != nil && !absent(err) { //nolint:gosec // next to the user's own config file
				return errors.New("not a file")
			}
			if !replaceFile(path, raw, 0o600) {
				return errors.New("cannot write the drift record")
			}
			return nil
		}
	}
	return drift.New(o)
}

// readSmallFile reads a regular file of at most limit bytes.
func readSmallFile(path string, limit int64) ([]byte, error) {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() { //nolint:gosec // next to the user's own config file
		return nil, os.ErrNotExist
	}
	f, err := os.Open(path) //nolint:gosec // next to the user's own config file
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(raw)) > limit {
		err = errors.New("the file is too large")
	}
	return raw, err
}

// printDrift is check's part on updates of the site: the last one seen,
// and what it changed.
func (a *app) printDrift(w io.Writer, info moodle.SiteInfo) {
	site := a.sess.Site().String()
	a.reg.SawSite(site, info)
	rep, _ := a.reg.DriftReport(site)
	if rep.Before == "" {
		return
	}
	clean := func(s string) string { return moodle.RedactString(s, a.sess.token()) }
	_, _ = fmt.Fprintf(w, "Update:    this Moodle version was first seen on %s; before it: %s\n", clean(rep.Since), clean(rep.Before))
	if text := tools.DriftText(rep, nil); text != "" {
		_, _ = fmt.Fprintf(w, "Changed:   %s\n", clean(text))
	}
}

// printReleases is check --releases: the site's release against Moodle's
// own.
func printReleases(ctx context.Context, w io.Writer, d moodle.Doer, target, release string) {
	all, err := moodle.FetchReleases(ctx, d, target)
	text := moodle.ReleasesText(release, all)
	switch {
	case err != nil:
		text = "could not be read from GitHub"
	case text == "":
		text = "the site's release cannot be compared"
	}
	_, _ = fmt.Fprintf(w, "Releases:  %s\n", text)
}
