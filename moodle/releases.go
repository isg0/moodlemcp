// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"github.com/isg0/moodlemcp/netguard"
)

// ReleasesURL lists the release tags of Moodle's public repository.
const ReleasesURL = "https://api.github.com/repos/moodle/moodle/git/matching-refs/tags/v"

var reReleaseTag = regexp.MustCompile(`^refs/tags/v(\d{1,4})\.(\d{1,4})\.(\d{1,4})$`)

// Release is a stable Moodle release.
type Release struct{ Major, Minor, Patch int }

func (r Release) String() string { return fmt.Sprintf("%d.%d.%d", r.Major, r.Minor, r.Patch) }

func (r Release) compare(o Release) int {
	return slices.Compare([]int{r.Major, r.Minor, r.Patch}, []int{o.Major, o.Minor, o.Patch})
}

// FetchReleases reads Moodle's stable releases from target (ReleasesURL),
// oldest first. The request says nothing about the user or the site.
func FetchReleases(ctx context.Context, d Doer, target string) ([]Release, error) {
	// A redirect would leave the host asked: it is not followed.
	req, err := http.NewRequestWithContext(netguard.WithoutRedirects(ctx), http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "moodlemcp")
	resp, err := d.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the list of Moodle releases answered with status %d", resp.StatusCode)
	}
	var refs []struct {
		Ref string `json:"ref"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&refs); err != nil {
		return nil, fmt.Errorf("the list of Moodle releases is unreadable: %w", err)
	}
	var out []Release
	for _, r := range refs {
		if m := reReleaseTag.FindStringSubmatch(r.Ref); m != nil {
			out = append(out, Release{number(m[1]), number(m[2]), number(m[3])})
		}
	}
	slices.SortFunc(out, Release.compare)
	return out, nil
}

// number reads digits a pattern matched ("" is 0).
func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// ReleasesText compares a site's release with the stable releases (oldest
// first): the newest of its line, and the newest of all when that is
// another line. "" when there is nothing to compare.
func ReleasesText(site string, all []Release) string {
	m := reRelease.FindStringSubmatch(site)
	if m == nil || len(all) == 0 {
		return ""
	}
	own := Release{number(m[1]), number(m[2]), number(m[3])}
	newest, text := all[len(all)-1], ""
	for _, r := range slices.Backward(all) {
		if r.Major != own.Major || r.Minor != own.Minor {
			continue
		}
		text = fmt.Sprintf("%s is the newest of %d.%d", r, r.Major, r.Minor)
		if own.compare(r) < 0 {
			text += ", newer than the site's"
		}
		break
	}
	if newest.Major == own.Major && newest.Minor == own.Minor {
		return text
	}
	if text != "" {
		text += "; "
	}
	return text + newest.String() + " is the newest Moodle"
}
