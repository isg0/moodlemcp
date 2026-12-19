#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# The last check before a release is uploaded, run by the user or job that
# uploads: every file in dist/ is readable and not empty, SHA256SUMS lists
# exactly the other files and matches them, and SHA256SUMS.minisig is the
# signature for this version. A published release cannot be changed, and
# GitHub keeps its tag name reserved even after a failed attempt, so all
# that can be checked is checked before anything is sent.
# Usage: scripts/publish-check.sh <version>
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
fail() { echo "publish check: $*" >&2; exit 1; }
version=${1:-}
[ -n "$version" ] || { echo "usage: scripts/publish-check.sh <version>" >&2; exit 2; }
[ -d dist ] || fail "no dist/"
for f in SHA256SUMS SHA256SUMS.minisig; do
	[ -f "dist/$f" ] || fail "dist/$f is missing"
done
n=0
for f in dist/*; do
	[ -f "$f" ] || fail "$f is not a file"
	[ -r "$f" ] || fail "$f is not readable here (owner or mode), so it cannot be uploaded"
	[ -s "$f" ] || fail "$f is empty"
	case ${f#dist/} in
	SHA256SUMS | SHA256SUMS.minisig) ;;
	*)
		n=$((n + 1))
		grep -Eq "^[0-9a-f]{64}  \*?${f#dist/}\$" dist/SHA256SUMS || fail "${f#dist/} is not in SHA256SUMS"
		;;
	esac
done
[ "$n" -gt 0 ] || fail "dist/ holds no release files"
[ "$(grep -c . dist/SHA256SUMS)" -eq "$n" ] || fail "SHA256SUMS lists files that are not in dist/"
if command -v sha256sum >/dev/null 2>&1; then
	(cd dist && sha256sum -c SHA256SUMS >/dev/null) || fail "a file does not match SHA256SUMS"
else
	(cd dist && shasum -a 256 -c SHA256SUMS >/dev/null) || fail "a file does not match SHA256SUMS"
fi
grep -qx "trusted comment: moodlemcp $version SHA256SUMS" dist/SHA256SUMS.minisig ||
	fail "SHA256SUMS.minisig is not the signature of release $version"
echo "publish check: dist/ holds $n files for release $version, all readable, listed and signed"
