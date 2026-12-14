// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// scripts/check.sh licenses keeps go-licenses' stderr, which names the
// module that fails, and drops only its known warning about non-Go files.
func TestCheckScriptLicensesKeepsErrors(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	const noise = "W1214 20:51:33.477147 1162789 library.go:141] \"golang.org/x/sys/cpu\" contains non-Go code that can't be inspected for further dependencies:\n" +
		"/home/x/go/pkg/mod/golang.org/x/sys@v0.50.0/cpu/cpu_gc_x86.s\n"
	const failure = "E1214 20:51:33.477147 1162789 check.go:71] Forbidden license type WTFPL for library example.com/bad\n"
	for _, tc := range []struct {
		name, stderr string
		code         int
		wantOK       bool
		want         string
	}{
		{"noise only", noise, 0, true, ""},
		{"a failing module", noise + failure, 1, false, "example.com/bad"},
	} {
		// A stand-in go: "go tool ... go-licenses check" writes the
		// stderr of the case and exits with its code.
		fakeGo := "#!/bin/sh\nprintf '%s' \"$FAKE_STDERR\" >&2\nexit " + strconv.Itoa(tc.code) + "\n"
		root := scriptRoot(t, "check.sh")
		env := scriptEnv("PATH="+standIns(t, map[string]string{"go": fakeGo}), "GO_COVERAGE_MIN=0", "FAKE_STDERR="+tc.stderr)
		out, errs, err := runScript(t, root, "check.sh", env, "licenses")
		if tc.wantOK != (err == nil) || tc.wantOK != strings.Contains(out, "licenses: ok") {
			t.Errorf("%s: %v\nstdout %s\nstderr %s", tc.name, err, out, errs)
		}
		if strings.Contains(errs, "non-Go code") || strings.Contains(errs, "cpu_gc_x86.s") {
			t.Errorf("%s: the known warning was not dropped:\n%s", tc.name, errs)
		}
		if tc.want != "" && !strings.Contains(errs, tc.want) {
			t.Errorf("%s: stderr lost %q:\n%s", tc.name, tc.want, errs)
		}
	}
}

// scripts/check.sh age refuses a Go module younger than 14 days unless an
// exception that has not expired lists it, and reports which one.
func TestCheckScriptAgeRefusesYoungModules(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	stamp := func(d time.Duration) string { return time.Now().UTC().Add(d).Format("2006-01-02T15:04:05Z") }
	day := func(d time.Duration) string { return time.Now().UTC().Add(d).Format("2006-01-02") }
	const mod = "example.com/young@v1.2.3"
	for _, tc := range []struct {
		name, list, exceptions string
		wantOK                 bool
	}{
		{"old enough", "example.com/old@v1.0.0 " + stamp(-30*24*time.Hour) + "\n", "", true},
		{"too young", mod + " " + stamp(-3*24*time.Hour) + "\n", "", false},
		{"accepted early", mod + " " + stamp(-3*24*time.Hour) + "\n", mod + " " + day(5*24*time.Hour) + " a reason\n", true},
		{"exception expired", mod + " " + stamp(-3*24*time.Hour) + "\n", mod + " " + day(-24*time.Hour) + " a reason\n", false},
		{"exception for another version", mod + " " + stamp(-3*24*time.Hour) + "\n", "example.com/young@v1.2.2 " + day(5*24*time.Hour) + " a reason\n", false},
	} {
		// A stand-in go: "go list -m ..." prints the module list of the case.
		fakeGo := "#!/bin/sh\nprintf '%s' \"$FAKE_LIST\"\n"
		root := scriptRoot(t, "check.sh")
		for _, d := range []string{"devtools/golangci"} {
			if err := os.MkdirAll(filepath.Join(root, d), 0o750); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(root, "scripts", "release-age-exceptions.txt"), []byte("# header\n"+tc.exceptions), 0o600); err != nil {
			t.Fatal(err)
		}
		env := scriptEnv("PATH="+standIns(t, map[string]string{"go": fakeGo}), "GO_COVERAGE_MIN=0", "FAKE_LIST="+tc.list)
		out, errs, err := runScript(t, root, "check.sh", env, "age")
		if tc.wantOK != (err == nil) {
			t.Errorf("%s: %v\nstdout %s\nstderr %s", tc.name, err, out, errs)
		}
		if !tc.wantOK && !strings.Contains(out, "too new: "+mod) {
			t.Errorf("%s: the young module is not named:\n%s", tc.name, out)
		}
	}
}
