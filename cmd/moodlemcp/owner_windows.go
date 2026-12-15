// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"io/fs"
	"os"
	"syscall"
	"unsafe"
)

// tokenOpenFlags open the token file (Windows has no FIFOs to wait on).
const tokenOpenFlags = os.O_RDONLY

// ownedByMe is not checked on Windows (newApp warns about it).
func ownedByMe(fs.FileInfo) bool { return true }

// onlyMine tells whether dir's access list admits no one but the user,
// the system and the administrators (sddlOnlyMine). The handoff directory
// under %LocalAppData% inherits such a list; one that lets others in is
// refused, and the link is pasted instead.
func onlyMine(dir string, _ fs.FileInfo) bool {
	sddl, ok := dirDACL(dir)
	if !ok {
		return false
	}
	return sddlOnlyMine(sddl, mySID())
}

// mySID is the SID of the user this process runs as; "" when unknown.
func mySID() string {
	tok, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return ""
	}
	defer func() { _ = tok.Close() }()
	u, err := tok.GetTokenUser()
	if err != nil {
		return ""
	}
	s, err := u.User.Sid.String()
	if err != nil {
		return ""
	}
	return s
}

// Arguments of the Windows security calls (winnt.h, accctrl.h, sddl.h).
const (
	seFileObject      = 1 // SE_FILE_OBJECT
	daclSecurityInfo  = 4 // DACL_SECURITY_INFORMATION
	sddlRevision1     = 1 // SDDL_REVISION_1
	errorSuccessValue = 0 // ERROR_SUCCESS
)

// dirDACL is the access list of dir in SDDL; ok is false when Windows
// does not give it.
func dirDACL(dir string) (string, bool) {
	name, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return "", false
	}
	adv := syscall.NewLazyDLL("advapi32.dll")
	get := adv.NewProc("GetNamedSecurityInfoW")
	conv := adv.NewProc("ConvertSecurityDescriptorToStringSecurityDescriptorW")
	if get.Find() != nil || conv.Find() != nil {
		return "", false
	}
	var sd uintptr
	// The Windows calls take pointers as uintptr: the name and the out
	// values are alive Go values for the whole call.
	r, _, _ := get.Call(uintptr(unsafe.Pointer(name)), seFileObject, daclSecurityInfo, 0, 0, 0, 0, uintptr(unsafe.Pointer(&sd))) //nolint:gosec // see above
	if r != errorSuccessValue || sd == 0 {
		return "", false
	}
	defer func() { _, _ = syscall.LocalFree(syscall.Handle(sd)) }()
	var str *uint16
	var n uint32
	r, _, _ = conv.Call(sd, sddlRevision1, daclSecurityInfo, uintptr(unsafe.Pointer(&str)), uintptr(unsafe.Pointer(&n))) //nolint:gosec // as above
	if r == 0 || str == nil {
		return "", false
	}
	defer func() { _, _ = syscall.LocalFree(syscall.Handle(unsafe.Pointer(str))) }() //nolint:gosec // Windows' own buffer, freed as it says
	return syscall.UTF16ToString(unsafe.Slice(str, n)), true                         //nolint:gosec // n characters, as Windows says
}
