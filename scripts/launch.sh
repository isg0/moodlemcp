#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Starts moodlemcp for the Claude Code plugin (and anyone else who wants
# it), then hands over with exec. stdout is the MCP channel: this script
# writes nothing there; its messages go to stderr. It never reads or
# prints the Moodle token; the binary takes it from the environment.
#
# Where the binary comes from, first match wins:
#   1. MOODLEMCP_BIN: a binary you name yourself.
#   2. A prebuilt binary for this OS and CPU in the plugin's dist/
#      directory, checked against dist/SHA256SUMS.
#   3. The cache (CLAUDE_PLUGIN_DATA, else the user cache dir), filled by 4 or 5.
#   4. A download from the project's GitLab package registry, only when
#      MOODLEMCP_VERSION names a released version. The project is public, so
#      no token is needed; a GitLab token (MOODLEMCP_GITLAB_TOKEN or
#      GITLAB_TOKEN) is sent only when set, for a private fork. The binary is
#      checked against the SHA256SUMS of that release.
#   5. A build from the plugin's own source with a local Go toolchain.
set -eu

root=${CLAUDE_PLUGIN_ROOT:-$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)}
gitlab=${MOODLEMCP_GITLAB_URL:-https://gitlab.com}
project=${MOODLEMCP_GITLAB_PROJECT:-isg0%2Fmoodlemcp}

say() { printf 'moodlemcp launcher: %s\n' "$*" >&2; }
die() { say "$*"; exit 1; }

if [ -n "${MOODLEMCP_BIN:-}" ]; then
	exec "$MOODLEMCP_BIN" "$@"
fi

case $(uname -s) in
Linux) os=linux ;;
Darwin) os=darwin ;;
MINGW* | MSYS* | CYGWIN*) os=windows ;;
*) die "unsupported system $(uname -s)" ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "unsupported CPU $(uname -m)" ;;
esac
exe=
[ "$os" = windows ] && exe=.exe
name=moodlemcp-$os-$arch$exe

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d' ' -f1
	else
		openssl dgst -sha256 -r "$1" | cut -d' ' -f1
	fi
}

sha256_stdin() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 | cut -d' ' -f1
	else
		openssl dgst -sha256 -r | cut -d' ' -f1
	fi
}

# verify FILE SUMS: the file's digest must be the one SUMS lists for $name.
verify() {
	want=$(awk -v n="$name" '{f=$2; sub(/^\*/, "", f)} f == n {print $1}' "$2")
	[ -n "$want" ] || return 1
	[ "$(sha256 "$1")" = "$want" ]
}

# 2. A prebuilt binary shipped next to the plugin.
if [ -f "$root/dist/$name" ]; then
	if [ -f "$root/dist/SHA256SUMS" ] && verify "$root/dist/$name" "$root/dist/SHA256SUMS"; then
		exec "$root/dist/$name" "$@"
	fi
	die "dist/$name does not match dist/SHA256SUMS; refusing to run it"
fi

if [ -n "${CLAUDE_PLUGIN_DATA:-}" ]; then
	cache=$CLAUDE_PLUGIN_DATA/bin
elif [ "$os" = darwin ]; then
	cache=$HOME/Library/Caches/moodlemcp/bin
else
	cache=${XDG_CACHE_HOME:-$HOME/.cache}/moodlemcp/bin
fi
umask 077
mkdir -p "$cache"

# 4. A released binary from the GitLab package registry.
token=${MOODLEMCP_GITLAB_TOKEN:-${GITLAB_TOKEN:-}}
if [ -n "${MOODLEMCP_VERSION:-}" ]; then
	bin=$cache/release-$MOODLEMCP_VERSION/$name
	if [ -x "$bin" ]; then
		exec "$bin" "$@"
	fi
	if command -v curl >/dev/null 2>&1; then
		dir=$cache/release-$MOODLEMCP_VERSION
		tmp=$cache/download-$MOODLEMCP_VERSION.partial
		mkdir -p "$tmp"
		base=$gitlab/api/v4/projects/$project/packages/generic/moodlemcp/$MOODLEMCP_VERSION
		# A token goes to curl on stdin, never on its command line.
		get() {
			if [ -n "$token" ]; then
				printf 'header = "PRIVATE-TOKEN: %s"\n' "$token" | curl -fsSL --proto =https -K - -o "$2" "$base/$1"
			else
				curl -fsSL --proto =https -o "$2" "$base/$1"
			fi
		}
		if get SHA256SUMS "$tmp/SHA256SUMS" && get "$name" "$tmp/$name"; then
			if verify "$tmp/$name" "$tmp/SHA256SUMS"; then
				chmod 700 "$tmp/$name"
				mv "$tmp" "$dir"
				exec "$dir/$name" "$@"
			fi
			say "the download of $name $MOODLEMCP_VERSION does not match its SHA256SUMS; not using it"
		else
			say "could not download $name $MOODLEMCP_VERSION from GitLab; building from source instead"
		fi
	else
		say "MOODLEMCP_VERSION is set but curl is missing; building from source instead"
	fi
fi

# 3 and 5. A build from this checkout, cached under a digest of its source.
[ -f "$root/go.mod" ] || die "no prebuilt binary and no source in $root"
key=$(cd "$root" && find . -path ./dist -prune -o -path ./.git -prune -o -type f \( -name '*.go' -o -name go.mod -o -name go.sum \) -print |
	LC_ALL=C sort | while IFS= read -r f; do printf '%s %s\n' "$(sha256 "$f")" "$f"; done | sha256_stdin | cut -c1-16)
bin=$cache/src-$key/$name
if [ ! -x "$bin" ]; then
	command -v go >/dev/null 2>&1 || die "no prebuilt binary for $os/$arch and no Go toolchain to build one: install Go (https://go.dev/dl/) or set MOODLEMCP_BIN"
	say "building moodlemcp from source (once per version) into $cache"
	mkdir -p "$cache/src-$key"
	(cd "$root" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=src-$key" -o "$bin.tmp" ./cmd/moodlemcp) >&2 || die "the build failed"
	mv "$bin.tmp" "$bin"
fi
exec "$bin" "$@"
