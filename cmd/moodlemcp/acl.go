// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import "strings"

// aclTrusted tells whether sid (an SDDL alias or a SID string) is one a
// private directory on Windows may admit besides the user: the local
// system, the administrators, and the owner and creator-owner entries,
// which stand for the user who owns or makes a file there. These are the
// entries %LocalAppData% has by default.
func aclTrusted(sid string) bool {
	switch strings.ToUpper(sid) {
	case "SY", "S-1-5-18", // LocalSystem
		"BA", "S-1-5-32-544", // Administrators
		"OW", "S-1-3-4", // Owner Rights
		"CO", "S-1-3-0": // Creator Owner
		return true
	}
	return false
}

// sddlOnlyMine tells whether the DACL in sddl (Security Descriptor String
// Format, as ConvertSecurityDescriptorToStringSecurityDescriptor gives it)
// lets no one but user (a SID string) and the trusted SIDs in. Deny
// entries are fine; an allow entry for anyone else, a missing or null
// DACL, a conditional entry or anything this does not parse is not.
func sddlOnlyMine(sddl, user string) bool {
	_, dacl, ok := strings.Cut(sddl, "D:")
	if !ok || user == "" {
		return false
	}
	if i := strings.Index(dacl, "S:"); i >= 0 {
		dacl = dacl[:i]
	}
	flags, aces, _ := strings.Cut(dacl, "(")
	if strings.Contains(flags, "NO_ACCESS_CONTROL") {
		return false
	}
	if aces == "" {
		return strings.TrimSpace(dacl) == flags // no entries: no one gets in
	}
	for ace := range strings.SplitSeq("("+aces, ")") {
		if ace == "" {
			continue
		}
		body, ok := strings.CutPrefix(ace, "(")
		if !ok || strings.ContainsAny(body, "()") {
			return false
		}
		f := strings.Split(body, ";")
		if len(f) != 6 {
			return false
		}
		switch f[0] {
		case "D", "OD":
			continue
		case "A", "OA":
			if !strings.EqualFold(f[5], user) && !aclTrusted(f[5]) {
				return false
			}
		default:
			return false
		}
	}
	return strings.HasSuffix(strings.TrimSpace(dacl), ")")
}
