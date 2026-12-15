// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

// The handoff directory on Windows admits only the user, the system and
// the administrators.
func TestSDDLOnlyMine(t *testing.T) {
	t.Parallel()
	const me = "S-1-5-21-1004336348-1177238915-682003330-1001"
	const appData = "D:(A;OICIID;FA;;;SY)(A;OICIID;FA;;;BA)(A;OICIID;FA;;;" + me + ")"
	for sddl, want := range map[string]bool{
		appData:                       true,
		"D:P(A;OICI;FA;;;" + me + ")": true,
		"D:PAI(A;OICI;FA;;;s-1-5-21-1004336348-1177238915-682003330-1001)": true,
		appData + "(D;;FA;;;WD)":       true,
		appData + "(A;OICIIO;GA;;;CO)": true,
		"D:P":                          true,
		"O:BAG:SYD:(A;;FA;;;" + me + ")S:(AU;SA;FA;;;WD)":                   true,
		appData + "(A;OICIID;0x1200a9;;;BU)":                                false,
		appData + "(A;;FA;;;WD)":                                            false,
		appData + "(A;OICIIO;FR;;;AU)":                                      false,
		appData + "(A;;FA;;;S-1-5-21-1004336348-1177238915-682003330-1002)": false,
		appData + "(XA;;FX;;;S-1-1-0;(@User.Title==\"PM\"))":                false,
		appData + "(ML;;NW;;;LW)":                                           false,
		"D:NO_ACCESS_CONTROL":                                               false,
		"":                                                                  false,
		"O:BA":                                                              false,
		"D:(A;;FA":                                                          false,
		"D:(A;;FA;;" + me + ")":                                             false,
	} {
		if got := sddlOnlyMine(sddl, me); got != want {
			t.Errorf("%s: %v, want %v", sddl, got, want)
		}
	}
	if sddlOnlyMine(appData, "") {
		t.Error("no user: private")
	}
}
