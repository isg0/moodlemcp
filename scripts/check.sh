#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# The quality gate, the same steps as CI (CI runs this script): format,
# lint, tests with the race detector and the coverage floor (and the
# tests again against the fake Moodle's 5.3 line),
# the scripts (shellcheck, a PowerShell parse check, PSScriptAnalyzer),
# vulnerabilities, secrets and misconfigurations (gitleaks over every
# commit, trivy), licenses and the release-age policy.
# Usage: scripts/check.sh [fmt|lint|test|scripts|vuln|secrets|licenses|age|deps|mutation|doctor]...
# (default: all but mutation and doctor; deps is licenses and age;
# mutation is slow and only measures; doctor lists the programs the steps
# need and never fails)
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
# The PSScriptAnalyzer version the scripts step runs (its rules change
# between versions); CONTRIBUTING.md, Development setup, installs it.
PSSA_VERSION=1.25.0
step() { printf '\n== %s\n' "$*"; }
have() { command -v "$1" >/dev/null 2>&1; }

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
		-coverpkg=./admission/...,./cmd/...,./datadir/...,./doctext/...,./graph/...,./mcpserver/...,./moodle/...,./netguard/...,./tools/... \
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

# scripts: shellcheck on the POSIX scripts; a parse check and
# PSScriptAnalyzer (scripts/PSScriptAnalyzerSettings.psd1) on the
# PowerShell files. A missing tool is skipped with a line, so the step
# runs where only some of them are installed (CI has shellcheck, not
# PowerShell); `scripts/check.sh doctor` says what is missing.
run_scripts() {
	step "scripts: shellcheck, PowerShell parse check, PSScriptAnalyzer $PSSA_VERSION"
	if have shellcheck; then
		shellcheck scripts/*.sh
		echo "shellcheck: ok"
	else
		echo "skipped shellcheck: not installed (CONTRIBUTING.md, Development setup)"
	fi
	if ! have pwsh; then
		echo "skipped the PowerShell parse check and PSScriptAnalyzer: pwsh is not installed (CONTRIBUTING.md, Development setup)"
		return 0
	fi
	# shellcheck disable=SC2016 # PowerShell code: pwsh expands it
	PSSA_VERSION=$PSSA_VERSION pwsh -NoProfile -NonInteractive -Command '
		$ErrorActionPreference = "Stop"
		$files = "scripts/launch.ps1", "scripts/PSScriptAnalyzerSettings.psd1"
		$bad = $false
		foreach ($f in $files) {
			$errs = $null
			$null = [System.Management.Automation.Language.Parser]::ParseFile((Resolve-Path $f).Path, [ref]$null, [ref]$errs)
			foreach ($e in $errs) { "${f}:$($e.Extent.StartLineNumber): $($e.Message)"; $bad = $true }
		}
		if ($bad) { exit 1 }
		"PowerShell parse check: ok"
		$m = Get-Module -ListAvailable PSScriptAnalyzer | Where-Object { "$($_.Version)" -eq $env:PSSA_VERSION } | Select-Object -First 1
		if (-not $m) {
			"skipped PSScriptAnalyzer: version $env:PSSA_VERSION is not installed (CONTRIBUTING.md, Development setup)"
			exit 0
		}
		Import-Module $m.Path
		$found = foreach ($f in $files) { Invoke-ScriptAnalyzer -Path $f -Settings scripts/PSScriptAnalyzerSettings.psd1 }
		if ($found) { $found | Format-Table -AutoSize -Wrap RuleName, Severity, ScriptName, Line, Message | Out-String -Width 160; exit 1 }
		"PSScriptAnalyzer: ok"
	'
}

run_vuln() {
	step "security: govulncheck, osv-scanner"
	$tools govulncheck ./...
	$tools osv-scanner scan source --lockfile go.mod --lockfile devtools/go.mod --lockfile devtools/golangci/go.mod \
		--lockfile devtools/mutation/go.mod
}

# secrets: gitleaks over every commit (the tests' fake tokens are allowed
# by value in .gitleaks.toml) and trivy over the working tree. CI runs
# gitleaks and trivy as jobs of their own instead of this step.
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
	for d in . devtools devtools/golangci devtools/mutation; do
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

# mutation: gremlins (pinned in devtools/mutation/go.mod) changes the code
# of each shipped package one mutant at a time and runs that package's
# tests against it; a mutant the tests miss is LIVED. It only measures:
# the step fails when gremlins fails, never on the score. It is slow (two
# to three hours for all packages), so it is not a default step.
# MUTATION_PACKAGES names the packages (default: all shipped ones),
# MUTATION_WORKERS the mutants tested at once (default 3: each builds and
# runs a test binary, up to about 1 GB of memory). A mutant can make a loop
# allocate without end: a guard kills any test binary (*.test) above
# MUTATION_MAX_RSS_KB of memory (default 1000000), which counts as killed.
# Each mutant also leaves about 10 MB in Go's build cache, several GB for
# all packages: `go clean -cache` frees it. The results, one JSON file and
# one log per package, go to .cache/mutation/.
run_mutation() {
	pkgs=${MUTATION_PACKAGES:-"admission cmd/moodlemcp doctext graph mcpserver moodle netguard templates tools"}
	workers=${MUTATION_WORKERS:-3}
	maxrss=${MUTATION_MAX_RSS_KB:-1000000}
	mut="$root/.cache/mutation"
	step "mutation: gremlins over $pkgs ($workers at once)"
	mkdir -p "$mut"
	(
		while :; do
			ps -u "$(id -u)" -o pid=,rss=,comm= |
				awk -v max="$maxrss" '$3 ~ /\.test$/ && $2 > max { print $1 }' |
				while read -r pid; do kill -9 "$pid" 2>/dev/null || true; done
			sleep 1
		done
	) &
	guard=$!
	status=0
	for p in $pkgs; do
		out="$mut/$(printf '%s' "$p" | tr / -)"
		echo "mutation: $p (log: $out.log)"
		# -p=2: each worker's go test compiles two packages at a time, so
		# the workers do not run out of memory together.
		if ! GOFLAGS="${GOFLAGS:+$GOFLAGS }-p=2" go tool -modfile="$root/devtools/mutation/go.mod" gremlins unleash \
			--workers "$workers" --test-cpu 2 --timeout-min 30s -o "$out.json" "./$p" >"$out.log" 2>&1; then
			tail -n 20 "$out.log"
			echo "gremlins failed on $p" >&2
			status=1
			break
		fi
		grep -E '^(Killed|Timed out|Mutator coverage|Test efficacy)' "$out.log" | sed 's/^/  /'
	done
	kill "$guard" 2>/dev/null || true
	[ "$status" -eq 0 ] || return 1
	echo "mutation: every LIVED mutant is in the logs under $mut/"
}

run_deps() {
	run_licenses
	run_age
}

# doctor: every program a step needs, found or missing, its version and
# how to install it (CONTRIBUTING.md, Development setup). It only reports:
# a missing program fails, or is skipped by, the step that needs it.
row() { # status name version steps [install]
	printf '  %-8s %-26s %-9s %s\n' "$1" "$2" "$3" "$4"
	[ -z "${5:-}" ] || printf '           install: %s\n' "$5"
}
# ver command...: the first version number the command prints, or "".
ver() { "$@" 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+(\.[0-9]+)?' | head -n 1 || true; }
tool() { # name steps install command...
	name=$1 needs=$2 install=$3
	shift 3
	if have "$1"; then
		v=$(ver "$@")
		row found "$name" "${v:-?}" "$needs"
	else
		row MISSING "$name" - "$needs" "$install"
	fi
}
run_doctor() {
	step "doctor: the programs the steps need"
	tool go "every step" "Go 1.27.4 or later from https://go.dev/dl/ or your package manager" go env GOVERSION
	cc=
	for c in "${CC:-}" gcc clang; do
		if [ -n "$c" ] && have "$c"; then cc=$c && break; fi
	done
	tool "${cc:-gcc}" "test: the race detector (else tests run without it)" \
		"Arch: pacman -S gcc; Debian/Ubuntu: apt install gcc; Fedora: dnf install gcc; macOS: xcode-select --install" "${cc:-gcc}" --version
	tool git "the repo, secrets" "your package manager" git --version
	tool curl "test: the launch.sh download tests (skipped without)" "your package manager" curl --version
	tool minisign "test: the signing tests (skipped without); releases" \
		"Arch: pacman -S minisign; Debian/Ubuntu: apt install minisign; macOS: brew install minisign; others: https://jedisct1.github.io/minisign/" minisign -v
	tool gitleaks secrets "Arch: pacman -S gitleaks; macOS: brew install gitleaks; Windows: winget install Gitleaks.Gitleaks; others: https://github.com/gitleaks/gitleaks" gitleaks version
	tool trivy secrets "Arch: pacman -S trivy; macOS: brew install trivy; Windows: winget install AquaSecurity.Trivy; others: https://trivy.dev" trivy --version
	tool shellcheck "scripts (skipped without)" \
		"Arch: pacman -S shellcheck; Debian/Ubuntu: apt install shellcheck; macOS: brew install shellcheck; Windows: winget install koalaman.shellcheck" shellcheck --version
	pwsh_hint="https://learn.microsoft.com/powershell/scripting/install/installing-powershell; macOS: brew install powershell; Windows: winget install Microsoft.PowerShell"
	tool pwsh "scripts, test: the launch.ps1 tests (skipped without)" "$pwsh_hint" pwsh -NoProfile -Version
	pssa_hint="pwsh -Command 'Install-Module PSScriptAnalyzer -RequiredVersion $PSSA_VERSION -Scope CurrentUser'"
	if ! have pwsh; then
		row MISSING "PSScriptAnalyzer $PSSA_VERSION" - "scripts (skipped without)" "pwsh first ($pwsh_hint), then $pssa_hint"
		return 0
	fi
	installed=$(pwsh -NoProfile -NonInteractive -Command '(Get-Module -ListAvailable PSScriptAnalyzer).Version -join " "' 2>/dev/null || true)
	case " $installed " in
	*" $PSSA_VERSION "*) row found "PSScriptAnalyzer" "$PSSA_VERSION" "scripts" ;;
	*) row MISSING "PSScriptAnalyzer $PSSA_VERSION" "${installed:--}" "scripts (skipped without)" "$pssa_hint" ;;
	esac
}

steps=${*:-fmt lint test scripts vuln secrets deps}
for s in $steps; do
	case $s in
	fmt | lint | test | scripts | vuln | secrets | licenses | age | deps | mutation | doctor) "run_$s" ;;
	*) echo "unknown step $s" >&2; exit 2 ;;
	esac
done
echo
echo "all checks passed: $steps"
