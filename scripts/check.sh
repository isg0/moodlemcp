#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# The quality gate, the same steps as CI (CI runs this script): format,
# lint, tests with the race detector and the coverage floor (and the
# tests again against the fake Moodle's 5.3 line),
# vulnerabilities, secrets and misconfigurations (gitleaks over every
# commit, trivy), licenses and the release-age policy.
# Usage: scripts/check.sh [fmt|lint|test|vuln|secrets|licenses|age|deps]...
# (default: all; deps is licenses and age)
# GOLANGCI_LINT names a golangci-lint binary to use instead of the pinned
# devtools module (CI: the golangci-lint image of the same version).
# GO_RACE=off runs the tests without the race detector; by default they
# run with it where it works (it needs cgo) and say so where it does not.
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
golangci=${GOLANGCI_LINT:-"go tool -modfile=$root/devtools/golangci/go.mod golangci-lint"}
tools="go tool -modfile=$root/devtools/go.mod"
cov="$root/.cache/coverage"
# Coverage floor: raise it when coverage rises, never lower it.
GO_COVERAGE_MIN=${GO_COVERAGE_MIN:-$(cat "$root/scripts/go-coverage-min")}
step() { printf '\n== %s\n' "$*"; }

run_fmt() {
	step "fmt: gofmt and goimports"
	diff=$($golangci fmt --diff ./...)
	# golangci-lint fmt runs gofmt and goimports (.golangci.yml).
	[ -z "$diff" ] || { printf '%s\n' "$diff"; echo "run: $golangci fmt ./..."; return 1; }
	sh -n scripts/launch.sh scripts/check.sh scripts/release.sh scripts/release-check.sh scripts/sign.sh
}

run_lint() {
	step "lint: go vet, golangci-lint"
	go vet ./...
	$golangci run ./...
}

run_test() {
	race=
	if [ "${GO_RACE:-on}" != off ]; then
		if CGO_ENABLED=1 go test -race -count=1 -run '^$' ./netguard >/dev/null 2>&1; then
			race=-race
		else
			echo "the race detector does not work here (it needs cgo and a C compiler); testing without it"
		fi
	fi
	step "test: go test ${race:+with the race detector }with coverage (floor ${GO_COVERAGE_MIN}%)"
	mkdir -p "$cov"
	# The one coverpkg list (CI runs this step too).
	[ -z "$race" ] || export CGO_ENABLED=1
	go test $race -count=1 \
		-coverpkg=./admission/...,./cmd/...,./mcpserver/...,./moodle/...,./netguard/...,./tools/... \
		-coverprofile="$cov/go.out" ./...
	total=$(go tool cover -func="$cov/go.out" | awk '/^total:/ {sub("%", "", $3); print $3}')
	echo "Go coverage: ${total}%"
	awk -v t="$total" -v m="$GO_COVERAGE_MIN" 'BEGIN { exit !(t + 0 >= m + 0) }' ||
		{ echo "coverage ${total}% is below the floor ${GO_COVERAGE_MIN}%"; return 1; }
	# The run above uses the fake Moodle 4.5 (the LTS line); the packages
	# that talk to the fake run once more against 5.3, the newest 5.x
	# line (docs/moodle-versions.md).
	step "test: again against the fake Moodle 5.3"
	MOODLEMCP_TEST_MOODLE=5.3 go test $race -count=1 ./cmd/... ./mcpserver/... ./moodle/... ./tools/...
}

run_vuln() {
	step "security: govulncheck, osv-scanner"
	$tools govulncheck ./...
	$tools osv-scanner scan source --lockfile go.mod --lockfile devtools/go.mod --lockfile devtools/golangci/go.mod
}

# secrets: gitleaks over every commit (known fakes are listed by
# fingerprint in .gitleaksignore) and trivy over the working tree. CI runs
# GitLab's secret detection and a trivy job instead of this step.
run_secrets() {
	step "security: gitleaks, trivy"
	for t in gitleaks trivy; do
		command -v "$t" >/dev/null 2>&1 || {
			echo "ERROR: $t is not installed, so the secrets step cannot run (CONTRIBUTING.md, Development setup)." >&2
			return 1
		}
	done
	gitleaks git . --redact --no-banner
	trivy fs --quiet --exit-code 1 --scanners secret,misconfig --severity MEDIUM,HIGH,CRITICAL \
		--skip-dirs .claude --skip-dirs .cache --skip-dirs dist .
}

# licenses: every module's license is on the allowlist.
run_licenses() {
	step "deps: licenses"
	# segmentio/asm is MIT-0 ("MIT No Attribution", checked by hand), which
	# go-licenses cannot classify; it comes in through the MCP Go SDK.
	# Its stderr names the module that fails, so it stays; only the known
	# warning about non-Go files (assembly in golang.org/x/sys) and the
	# file lines under it are dropped.
	mkdir -p "$cov"
	status=0
	$tools go-licenses check ./... --ignore github.com/isg0/moodlemcp --ignore github.com/segmentio/asm \
		--allowed_licenses=MIT,ISC,BSD-2-Clause,BSD-3-Clause,Apache-2.0 2>"$cov/licenses.err" || status=$?
	awk '/^W[0-9]+ .* contains non-Go code that can.t be inspected/ { skip = 1; next }
		skip && /^\/.*\.[A-Za-z]+$/ { next }
		{ skip = 0; print }' "$cov/licenses.err" >&2
	[ "$status" -eq 0 ] || return "$status"
	echo "licenses: ok"
}

# age: every Go module at least 14 days old (supply-chain hardening). The
# time is the one `go list -m` reports: when the module proxy first saw the
# version. Accepted early upgrades are in scripts/release-age-exceptions.txt.
# Go has no built-in cooldown yet (golang/go#76485); once the module proxy
# offers one through GOPROXY, this step can go.
run_age() {
	step "deps: release age (14 days)"
	now=$(date -u +%s)
	then=$((now - 14 * 86400))
	fmt=%Y-%m-%dT%H:%M:%SZ
	# GNU and busybox date take -d @seconds, BSD and macOS date take -r.
	cutoff=$(date -u -d "@$then" +$fmt 2>/dev/null || date -u -r "$then" +$fmt)
	today=$(date -u +%Y-%m-%d)
	status=0
	for d in . devtools devtools/golangci; do
		(cd "$d" && go list -m -f '{{if and (not .Main) .Time}}{{.Path}}@{{.Version}} {{.Time.UTC.Format "2006-01-02T15:04:05Z"}}{{end}}' all) |
			awk -v cutoff="$cutoff" -v today="$today" -v dir="$d" '
				FNR == NR { if ($0 !~ /^#/ && NF >= 2 && today <= $2) ok[$1] = 1; next }
				NF == 2 && $2 > cutoff && !($1 in ok) {
					print "too new: " $1 " published " substr($2, 1, 10) " (" dir ")"; bad = 1
				}
				END { exit bad }' scripts/release-age-exceptions.txt - || status=1
	done
	[ "$status" -eq 0 ] || { echo "Go modules must be at least 14 days old (or listed in scripts/release-age-exceptions.txt)" >&2; return 1; }
	echo "release age: every Go module is at least 14 days old"
}

run_deps() {
	run_licenses
	run_age
}

steps=${*:-fmt lint test vuln secrets deps}
for s in $steps; do
	case $s in
	fmt | lint | test | vuln | secrets | licenses | age | deps) "run_$s" ;;
	*) echo "unknown step $s" >&2; exit 2 ;;
	esac
done
echo
echo "all checks passed: $steps"
