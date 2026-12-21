// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

// An empty DACL right before the SACL ("D:S:...") lets no one in, so the
// handoff directory is private. The SACL's audit entries must not be read
// as access entries: that would call a private directory open (or, with a
// different SACL, an open one private) and turn the click login off for a
// user whose directory is fine.
func TestSDDLEmptyDACLBeforeSACL(t *testing.T) {
	t.Parallel()
	const me = "S-1-5-21-1004336348-1177238915-682003330-1001"
	for _, sddl := range []string{
		"D:S:(AU;SA;FA;;;WD)",
		"O:BAG:SYD:S:(AU;SA;FA;;;WD)",
	} {
		if !sddlOnlyMine(sddl, me) {
			t.Errorf("%s: not private", sddl)
		}
	}
}
