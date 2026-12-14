#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Signs dist/SHA256SUMS with minisign into dist/SHA256SUMS.minisig, which
# the launcher checks when the plugin holds the public key
# (scripts/minisign.pub). The trusted comment is
# "moodlemcp <version> SHA256SUMS"; the launcher accepts a signature only
# when that comment names the release it downloads.
#
# The key is the CI variable MINISIGN_SECRET_KEY: a protected GitLab
# variable of type File holding the minisign secret key. MINISIGN_PASSWORD
# (protected, masked) is its password, if it has one. Neither is ever
# printed. On a tag pipeline (CI_COMMIT_TAG set) a missing key fails the
# release; any other run without a key leaves SHA256SUMS unsigned and says
# so. When the repository holds scripts/minisign.pub, the new signature is
# checked against it, so a release signed with the wrong key fails here
# and not in the launcher.
# Usage: scripts/sign.sh <version>
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
version=${1:-}
[ -n "$version" ] || { echo "usage: scripts/sign.sh <version>" >&2; exit 2; }
if [ -z "${MINISIGN_SECRET_KEY:-}" ]; then
	if [ -n "${CI_COMMIT_TAG:-}" ]; then
		echo "MINISIGN_SECRET_KEY is not set: a tagged release must be signed (CONTRIBUTING.md, Releases)" >&2
		exit 1
	fi
	echo "MINISIGN_SECRET_KEY is not set: SHA256SUMS stays unsigned (not a tagged release)"
	exit 0
fi
[ -f "$MINISIGN_SECRET_KEY" ] || { echo "MINISIGN_SECRET_KEY must be a CI variable of type File" >&2; exit 1; }
[ -f dist/SHA256SUMS ] || { echo "no dist/SHA256SUMS to sign" >&2; exit 1; }
command -v minisign >/dev/null 2>&1 || { echo "minisign is missing" >&2; exit 1; }
comment="moodlemcp $version SHA256SUMS"
printf '%s\n' "${MINISIGN_PASSWORD:-}" |
	minisign -S -s "$MINISIGN_SECRET_KEY" -m dist/SHA256SUMS -x dist/SHA256SUMS.minisig -t "$comment" >/dev/null
if [ -f scripts/minisign.pub ]; then
	minisign -V -p scripts/minisign.pub -m dist/SHA256SUMS -x dist/SHA256SUMS.minisig >/dev/null 2>&1 ||
		{ echo "the new signature does not verify with scripts/minisign.pub: wrong key" >&2; exit 1; }
fi
echo "signed dist/SHA256SUMS ($comment)"
