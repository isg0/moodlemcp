#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Checks a release tag before anything is published: the tag is vX.Y.Z,
# X.Y.Z is the plugin's version (.claude-plugin/plugin.json, which the
# launcher downloads by default), and CHANGELOG.md has a dated heading
# "## [X.Y.Z] - <date>" for it (not "Unreleased"), and the repository holds
# the signing public key scripts/minisign.pub (without it no launcher
# could check the release's signature).
# Usage: scripts/release-check.sh <tag>   (CI: release:publish)
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
fail() { echo "release check: $*" >&2; exit 1; }
tag=${1:-}
printf '%s\n' "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || fail "the tag must be vX.Y.Z"
version=${tag#v}
plugin=$(sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' .claude-plugin/plugin.json | head -n 1)
[ "$plugin" = "$version" ] ||
	fail "the tag names $version, but .claude-plugin/plugin.json has version \"$plugin\"; the launcher would download another release"
pattern=$(printf '%s' "$version" | sed 's/\./\\./g')
heading=$(grep -E "^## \[$pattern\]" CHANGELOG.md | head -n 1) || true
[ -n "$heading" ] || fail "CHANGELOG.md has no heading \"## [$version]\""
printf '%s\n' "$heading" | grep -Eq "^## \[$pattern\] - [0-9]{4}-[0-9]{2}-[0-9]{2}\$" ||
	fail "the CHANGELOG.md heading for $version must be \"## [$version] - YYYY-MM-DD\" (it is \"$heading\")"
[ -f scripts/minisign.pub ] ||
	fail "scripts/minisign.pub is missing: a release is signed, and the launcher needs the public key to check it (CONTRIBUTING.md, Making the signing key)"
echo "release check: $tag matches the plugin version and CHANGELOG.md"
