// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import "testing"

// A site served from the root of its host has pluginfile.php right at
// the start of the path; its file links are files too.
func TestFigureSourceOfASiteAtTheRoot(t *testing.T) {
	t.Parallel()
	const raw = "https://m.example/pluginfile.php/811/mod_resource/content/1/x.pdf"
	if got := figureSource(raw); got != "/811/mod_resource/content/1/x.pdf" {
		t.Errorf("%q", got)
	}
}
