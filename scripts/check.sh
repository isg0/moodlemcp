#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# The quality gate, the same steps as CI: format, lint, tests with the
# coverage floor, vulnerabilities, licenses and the release-age policy.
# Usage: scripts/check.sh [fmt|lint|test|vuln|deps]... (default: all)
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
golangci="go tool -modfile=$root/devtools/golangci/go.mod golangci-lint"
tools="go tool -modfile=$root/devtools/go.mod"
cov="$root/.cache/coverage"
# Coverage floor: raise it when coverage rises, never lower it.
GO_COVERAGE_MIN=${GO_COVERAGE_MIN:-$(cat "$root/scripts/go-coverage-min")}
step() { printf '\n== %s\n' "$*"; }

run_fmt() {
	step "fmt: gofmt and goimports"
	diff=$($golangci fmt --diff ./...)
	[ -z "$diff" ] || { printf '%s\n' "$diff"; echo "run: $golangci fmt ./..."; return 1; }
	sh -n scripts/launch.sh scripts/check.sh scripts/release.sh
}

run_lint() {
	step "lint: go vet, golangci-lint"
	go vet ./...
	$golangci run ./...
}

run_test() {
	step "test: go test with coverage (floor ${GO_COVERAGE_MIN}%)"
	mkdir -p "$cov"
	go test -count=1 -coverpkg=./admission/...,./cmd/...,./mcpserver/...,./moodle/...,./netguard/...,./tools/... -coverprofile="$cov/go.out" ./...
	total=$(go tool cover -func="$cov/go.out" | awk '/^total:/ {sub("%", "", $3); print $3}')
	echo "Go coverage: ${total}%"
	awk -v t="$total" -v m="$GO_COVERAGE_MIN" 'BEGIN { exit !(t + 0 >= m + 0) }' ||
		{ echo "coverage ${total}% is below the floor ${GO_COVERAGE_MIN}%"; return 1; }
}

run_vuln() {
	step "security: govulncheck, osv-scanner"
	$tools govulncheck ./...
	$tools osv-scanner scan source --lockfile go.mod --lockfile devtools/go.mod --lockfile devtools/golangci/go.mod
}

run_deps() {
	step "deps: licenses and release age"
	# segmentio/asm is MIT-0 ("MIT No Attribution", checked by hand), which
	# go-licenses cannot classify; it comes in through the MCP Go SDK.
	$tools go-licenses check ./... --ignore github.com/isg0/moodlemcp --ignore github.com/segmentio/asm \
		--allowed_licenses=MIT,ISC,BSD-2-Clause,BSD-3-Clause,Apache-2.0 2>/dev/null
	echo "licenses: ok"
	if command -v bun >/dev/null; then
		bun scripts/check-go-release-age.ts . devtools devtools/golangci
	else
		echo "bun is not installed: release-age check skipped"
	fi
}

steps=${*:-fmt lint test vuln deps}
for s in $steps; do
	case $s in
	fmt | lint | test | vuln | deps) "run_$s" ;;
	*) echo "unknown step $s" >&2; exit 2 ;;
	esac
done
echo
echo "all checks passed: $steps"
