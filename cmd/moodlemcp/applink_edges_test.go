// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// A slash a browser adds after the link's padding does not spoil the
// link; a link with a broken %-escape is refused as not the app link,
// never decoded in part.
func TestDecodeAppLinkBrowserMangling(t *testing.T) {
	t.Parallel()
	site, err := moodle.ParseSite("https://moodle.example.org", false)
	if err != nil {
		t.Fatal(err)
	}
	link := appLink("moodlemcp", site.String(), "pass", browserToken, browserPrivate)
	if !strings.HasSuffix(link, "=") {
		t.Fatalf("the test link has no padding: %s", link)
	}
	if tok, err := decodeAppLink(site, "pass", link+"/"); tok != browserToken || err != nil {
		t.Errorf("a slash after the padding: %q %v", tok, err)
	}
	if tok, err := decodeAppLink(site, "pass", link+"%zz"); tok != "" || !errors.Is(err, errBrowserLink) {
		t.Errorf("a broken escape: %q %v", tok, err)
	}
}
