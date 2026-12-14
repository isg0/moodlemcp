#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Signs dist/SHA256SUMS with minisign into dist/SHA256SUMS.minisig, which
# the launcher checks when the plugin holds the public key
# (scripts/minisign.pub). Runs in CI before a release is published, and only
# when the CI variable MINISIGN_SECRET_KEY exists: a GitLab variable of type
# File holding the minisign secret key. MINISIGN_PASSWORD (masked) is its
# password, if it has one. Neither is ever printed.
# Usage: scripts/sign.sh [version]
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
if [ -z "${MINISIGN_SECRET_KEY:-}" ]; then
	echo "MINISIGN_SECRET_KEY is not set: SHA256SUMS stays unsigned"
	exit 0
fi
[ -f "$MINISIGN_SECRET_KEY" ] || { echo "MINISIGN_SECRET_KEY must be a CI variable of type File" >&2; exit 1; }
[ -f dist/SHA256SUMS ] || { echo "no dist/SHA256SUMS to sign" >&2; exit 1; }
command -v minisign >/dev/null 2>&1 || { echo "minisign is missing" >&2; exit 1; }
comment="moodlemcp ${1:-dev} SHA256SUMS"
printf '%s\n' "${MINISIGN_PASSWORD:-}" |
	minisign -S -s "$MINISIGN_SECRET_KEY" -m dist/SHA256SUMS -x dist/SHA256SUMS.minisig -t "$comment" >/dev/null
echo "signed dist/SHA256SUMS"
