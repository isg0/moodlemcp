#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Starts moodlemcp for the Claude Code plugin (and anyone else who wants
# it), then hands over with exec. stdout is the MCP channel: this script
# writes nothing there; its messages go to stderr. It never reads or
# prints the Moodle token; the binary takes it from the environment, and
# only the binary: the helpers it runs (curl, minisign, go) get none of
# the token variables.
#
# Where the binary comes from, first match wins:
#   1. MOODLEMCP_BIN: a binary you name yourself.
#   2. A prebuilt binary for this OS and CPU in the plugin's dist/
#      directory, checked against dist/SHA256SUMS, and used only when its
#      "version" is the wanted one (the one of step 3); otherwise a note
#      on stderr and the next step.
#   3. A released binary: MOODLEMCP_VERSION, else the plugin's own version
#      (the "version" of .claude-plugin/plugin.json). Cached under
#      CLAUDE_PLUGIN_DATA or PLUGIN_DATA (else the user cache dir) with the digest it was
#      checked against, and checked again before every start. Downloaded
#      from the project's GitHub Releases (tag v<version>, https only, also
#      across the redirect to GitHub's download host) and checked against
#      the SHA256SUMS of that release; when the plugin holds a signing key
#      (scripts/minisign.pub) and minisign can read it (2.0 or later for
#      an SLH-DSA key), SHA256SUMS must also carry a valid minisign
#      signature (SHA256SUMS.minisig) whose trusted comment names this
#      release ("moodlemcp <version> SHA256SUMS"); without such a minisign
#      a note says so and SHA256SUMS alone is checked. The project is public,
#      so no token is needed. A fork sets MOODLEMCP_GITHUB_REPO=owner/name;
#      a private fork also MOODLEMCP_GITHUB_TOKEN, which goes only to the
#      GitHub API (MOODLEMCP_GITHUB_API_URL) for that repository, never
#      for the project's own, and never across a redirect: the request a
#      redirect points to goes without it. GitHub Enterprise sets
#      MOODLEMCP_GITHUB_URL and MOODLEMCP_GITHUB_API_URL. The generic
#      GITHUB_TOKEN is never used. MOODLEMCP_VERSION=source skips the
#      download. Only X.Y.Z versions are published: a pre-release version
#      (1.2.0-rc1) finds no download and builds from source.
#   4. A build from the plugin's own source with a local Go toolchain
#      (Go 1.27.4 or later), cached under a digest of the source.
set -eu

root=${CLAUDE_PLUGIN_ROOT:-$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)}
default_repo=isg0/moodlemcp
repo=${MOODLEMCP_GITHUB_REPO:-$default_repo}
web=${MOODLEMCP_GITHUB_URL:-https://github.com}
api=${MOODLEMCP_GITHUB_API_URL:-https://api.github.com}
gohint="install Go 1.27.4 or later (https://go.dev/dl/), set MOODLEMCP_VERSION to a released version, or set MOODLEMCP_BIN"

say() { printf 'moodlemcp launcher: %s\n' "$*" >&2; }
die() { say "$*"; exit 1; }

# bare runs a helper (curl, minisign, a version check) without the token
# variables: only the server this script hands over to gets them.
bare() { (unset MOODLE_TOKEN MOODLEMCP_HTTP_TOKEN MOODLEMCP_GITHUB_TOKEN && exec "$@"); }

# cleanup removes this run's download directory, if any. A removal that
# fails (a sandbox that forbids it) is harmless: the directory is private
# and the system's temp cleaning takes it later.
tmp=
cleanup() {
	if [ -n "$tmp" ]; then
		rm -rf -- "$tmp" 2>/dev/null || :
		tmp=
	fi
}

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

# listed SUMS: the digest SUMS lists for $name.
listed() {
	awk -v n="$name" '{f=$2; sub(/^\*/, "", f)} f == n {print $1; exit}' "$1"
}

# assetids: "name<TAB>id" of each asset in a GitHub release (JSON on
# stdin); ids nested deeper (an uploader's) and outside "assets" are not
# asset ids.
assetids() {
	awk '{ s = s $0 "\n" }
	function scalar(v) { if (d == 3 && curkey[3] == "id") id = v; else if (d == 3 && curkey[3] == "name") nm = v }
	END {
		n = length(s); i = 1; d = 0
		while (i <= n) {
			c = substr(s, i, 1)
			if (c == "\"") {
				j = i + 1
				while (j <= n && (c = substr(s, j, 1)) != "\"") j += (c == "\\") ? 2 : 1
				t = substr(s, i + 1, j - i - 1); i = j + 1
				if (d > 0 && type[d] == "{" && wantkey[d]) { curkey[d] = t; wantkey[d] = 0 } else scalar(t)
			} else if (c == "{" || c == "[") {
				d++; type[d] = c; wantkey[d] = (c == "{"); curkey[d] = ""
				if (d == 3) { id = ""; nm = "" }
				i++
			} else if (c == "}" || c == "]") {
				if (d == 3 && type[1] == "{" && curkey[1] == "assets" && type[2] == "[" && type[3] == "{" && id ~ /^[0-9]+$/ && nm != "")
					printf "%s\t%s\n", nm, id
				d--; i++
			} else if (c == ",") {
				if (d > 0 && type[d] == "{") wantkey[d] = 1
				i++
			} else if (c ~ /[-0-9a-z]/) {
				j = i
				while (j <= n && substr(s, j, 1) ~ /[-+.0-9a-zA-Z]/) j++
				scalar(substr(s, i, j - i)); i = j
			} else i++
		}
	}'
}

# verify FILE SUMS: the file's digest must be the one SUMS lists for $name.
verify() {
	want=$(listed "$2")
	[ -n "$want" ] || return 1
	[ "$(sha256 "$1")" = "$want" ]
}

# The version this start wants: MOODLEMCP_VERSION, else the plugin's own.
version=${MOODLEMCP_VERSION:-}
if [ -z "$version" ] && [ -f "$root/.claude-plugin/plugin.json" ]; then
	version=$(sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$root/.claude-plugin/plugin.json" | head -n 1)
fi
if [ -n "$version" ] && [ "$version" != source ]; then
	# Digits and dots, an optional -suffix; never a path.
	printf '%s\n' "$version" | grep -Eq '^[0-9]+(\.[0-9]+)*(-[0-9A-Za-z.-]+)?$' ||
		die "MOODLEMCP_VERSION (or the plugin version) must be a release such as 1.2.3, or \"source\""
fi

# 2. A prebuilt binary shipped next to the plugin, only when it is the
# wanted version (a tag build says vX.Y.Z): a leftover build of another
# version or commit never stands in for the release or the source.
if [ -f "$root/dist/$name" ]; then
	if [ ! -f "$root/dist/SHA256SUMS" ] || ! verify "$root/dist/$name" "$root/dist/SHA256SUMS"; then
		die "dist/$name does not match dist/SHA256SUMS; refusing to run it"
	fi
	if [ -z "$version" ] || [ "$version" = source ]; then
		say "dist/$name: no release version is named (MOODLEMCP_VERSION=source, or no plugin version); not using it"
	else
		have=$(bare "$root/dist/$name" version </dev/null 2>/dev/null | tr -d '\r') || have=
		if [ "$have" = "moodlemcp $version" ] || [ "$have" = "moodlemcp v$version" ]; then
			exec "$root/dist/$name" "$@"
		fi
		say "dist/$name is not version $version (a leftover build?); not using it"
	fi
fi

if [ -n "${CLAUDE_PLUGIN_DATA:-}" ]; then
	cache=$CLAUDE_PLUGIN_DATA/bin
elif [ -n "${PLUGIN_DATA:-}" ]; then
	# Codex and Copilot CLI (the Agent Plugins format) give this.
	cache=$PLUGIN_DATA/bin
elif [ "$os" = darwin ]; then
	cache=$HOME/Library/Caches/moodlemcp/bin
else
	cache=${XDG_CACHE_HOME:-$HOME/.cache}/moodlemcp/bin
fi
umask 077
mkdir -p "$cache"

# 3. A released binary: MOODLEMCP_VERSION, else the plugin's version.
if [ -n "$version" ] && [ "$version" != source ]; then
	dir=$cache/release-$version
	bin=$dir/$name
	# A cached release runs only while it still has the digest it was
	# checked against when it was downloaded.
	if [ -f "$bin" ] && [ -f "$bin.sha256" ]; then
		if [ "$(sha256 "$bin")" = "$(cat "$bin.sha256")" ]; then
			exec "$bin" "$@"
		fi
		say "the cached $name $version no longer matches its digest; downloading it again"
	fi
	sigkey=$root/scripts/minisign.pub
	# signed: the signature of SHA256SUMS is checked. That needs minisign,
	# 2.0 or later for an SLH-DSA key (its base64 starts with U0w, the
	# bytes "SL"); without it the release is checked against its
	# SHA256SUMS only, as without a key, so a plugin installs without it.
	signed=
	if [ -f "$sigkey" ]; then
		need=0
		sed -n 2p "$sigkey" | grep -q '^U0w' && need=2
		ver=$(bare minisign -v 2>/dev/null | sed -n 's/^minisign \([0-9][0-9]*\(\.[0-9][0-9]*\)*\).*/\1/p' | head -n 1) || ver=
		have=${ver%%.*}
		if [ -z "$have" ]; then
			say "minisign is not installed, so the signature of release $version is not checked$([ "$need" = 2 ] && printf ' (the key is SLH-DSA, a post-quantum signature, which needs minisign 2.0 or later)'); checked against its SHA256SUMS only"
		elif [ "$have" -lt "$need" ]; then
			say "minisign $ver is too old for the plugin's signing key: releases are signed with SLH-DSA, a post-quantum signature that minisign supports from 2.0 on; release $version is checked against its SHA256SUMS only"
		else
			signed=1
		fi
	fi
	token=
	if [ -n "${MOODLEMCP_GITHUB_TOKEN:-}" ]; then
		if [ "$repo" = "$default_repo" ]; then
			say "MOODLEMCP_GITHUB_TOKEN is only sent for a fork in MOODLEMCP_GITHUB_REPO; downloading without it"
		else
			token=$MOODLEMCP_GITHUB_TOKEN
		fi
	fi
	case $web in
	https://*) ;;
	*) die "MOODLEMCP_GITHUB_URL must start with https://" ;;
	esac
	case $api in
	https://*) ;;
	*) die "MOODLEMCP_GITHUB_API_URL must start with https://" ;;
	esac
	# owner/name of letters, digits, - _ and ., neither part . or ..: never
	# a longer path.
	case $repo in
	*/*/* | .*/* | */. | */.. | */ | /*) die "MOODLEMCP_GITHUB_REPO must be owner/name" ;;
	*/*) printf '%s\n' "$repo" | grep -Eq '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$' || die "MOODLEMCP_GITHUB_REPO must be owner/name" ;;
	*) die "MOODLEMCP_GITHUB_REPO must be owner/name" ;;
	esac
	if ! command -v curl >/dev/null 2>&1; then
		say "curl is missing, so release $version cannot be downloaded; building from source instead"
	else
		mkdir -p "$dir"
		# Every run downloads into its own new private directory in the
		# system's temp directory (TMPDIR), which the system cleans; only
		# checked files are moved out of it, so nothing another run or
		# another user left behind is ever used.
		tmp=$(mktemp -d) || die "could not make a download directory in the temp directory"
		# Removed when the run ends, also by die or a signal; exec skips
		# the trap, so the run calls cleanup itself before it.
		trap cleanup EXIT
		trap 'exit 1' HUP INT TERM
		# public URL OUT: a download without a token; it may follow up to 5
		# redirects (GitHub sends release files to another host), https only.
		public() {
			bare curl -fsSL --proto =https --proto-redir =https --max-redirs 5 -o "$2" "$1"
		}
		# private URL OUT ACCEPT: a request to the GitHub API with the token,
		# which goes to curl on stdin, never on its command line. curl
		# follows no redirect; the address a redirect names (GitHub's
		# signed download address) is fetched without the token.
		private() {
			hop=$(printf 'header = "Authorization: Bearer %s"\n' "$token" |
				bare curl -fsS --proto =https --max-redirs 0 -K - -H "Accept: $3" -H "X-GitHub-Api-Version: 2022-11-28" \
					-o "$2" -w '%{http_code} %{redirect_url}' "$1") || return 1
			case $hop in
			200\ *) ;;
			30[1278]\ https://*) public "${hop#* }" "$2" ;;
			*) return 1 ;;
			esac
		}
		# A private fork's files are its release's assets, by id.
		assets=
		release() {
			private "$api/repos/$repo/releases/tags/v$version" "$tmp/release.json" application/vnd.github+json || return 1
			assets=$(assetids <"$tmp/release.json")
		}
		# get FILE OUT: one file of release $version.
		get() {
			if [ -n "$token" ]; then
				id=$(printf '%s\n' "$assets" | awk -F '\t' -v n="$1" '$1 == n {print $2; exit}')
				[ -n "$id" ] || return 1
				private "$api/repos/$repo/releases/assets/$id" "$2" application/octet-stream
			else
				public "$web/$repo/releases/download/v$version/$1" "$2"
			fi
		}
		sums=$tmp/SHA256SUMS
		if { [ -z "$token" ] || release; } && get SHA256SUMS "$sums" && get "$name" "$tmp/$name" && { [ -z "$signed" ] || get SHA256SUMS.minisig "$sums.minisig"; }; then
			if [ -n "$signed" ]; then
				# The trusted comment is signed too: it must name this
				# release, so an older signed SHA256SUMS cannot stand in
				# for a newer one (scripts/sign.sh writes exactly this).
				checked=$(bare minisign -V -p "$sigkey" -m "$sums" -x "$sums.minisig" 2>/dev/null) ||
					die "the SHA256SUMS of release $version has no valid signature from the plugin's key; refusing it"
				trusted=$(printf '%s\n' "$checked" | tr -d '\r' | sed -n 's/^Trusted comment: //p' | head -n 1)
				[ "$trusted" = "moodlemcp $version SHA256SUMS" ] ||
					die "the signed SHA256SUMS is not the one of release $version; refusing it"
			elif [ ! -f "$sigkey" ]; then
				say "the plugin has no signing key: release $version is checked against its SHA256SUMS only"
			fi
			if verify "$tmp/$name" "$sums"; then
				chmod 700 "$tmp/$name"
				# Into the cache directory under a name of this run first
				# (a copy when the temp directory is on another file
				# system), then renamed into place.
				mv -f "$tmp/$name" "$dir/.$name.$$"
				listed "$sums" >"$dir/.$name.sha256.$$"
				# The digest first, then the binary: an interrupted update
				# leaves a mismatch, which the next start downloads again.
				mv -f "$dir/.$name.sha256.$$" "$bin.sha256"
				mv -f "$dir/.$name.$$" "$bin"
				cleanup
				exec "$bin" "$@"
			fi
			say "the download of $name $version does not match its SHA256SUMS; not using it"
		else
			say "could not download $name $version from GitHub; building from source instead (Go 1.27.4 or later; MOODLEMCP_VERSION names another release)"
		fi
		cleanup
	fi
fi

# 4. A build from this checkout, cached under a digest of its source.
[ -f "$root/go.mod" ] || die "no prebuilt binary and no source in $root"
key=$(cd "$root" && find . -path ./dist -prune -o -path ./.git -prune -o -type f \( -name '*.go' -o -name go.mod -o -name go.sum -o -name '*.typ' -o -name '*.tex' \) -print |
	LC_ALL=C sort | while IFS= read -r f; do printf '%s %s\n' "$(sha256 "$f")" "$f"; done | sha256_stdin | cut -c1-16)
bin=$cache/src-$key/$name
if [ ! -x "$bin" ]; then
	command -v go >/dev/null 2>&1 || die "no prebuilt binary for $os/$arch and no Go toolchain to build one: $gohint"
	say "building moodlemcp from source (once per version) into $cache"
	mkdir -p "$cache/src-$key"
	# Each run builds under a name of its own, then renames it into place:
	# two starts at once never write or move the other's file.
	if ! (cd "$root" && unset MOODLE_TOKEN MOODLEMCP_HTTP_TOKEN MOODLEMCP_GITHUB_TOKEN && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=src-$key" -o "$bin.$$" ./cmd/moodlemcp) >&2; then
		rm -f -- "$bin.$$" 2>/dev/null || :
		die "the build failed (it needs Go 1.27.4 or later; or $gohint)"
	fi
	mv -f "$bin.$$" "$bin"
fi
exec "$bin" "$@"
