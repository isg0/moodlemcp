#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Installs minisign 2 for the release jobs: the signing key is SLH-DSA, a
# post-quantum signature minisign reads from 2.0 on, and Alpine's package
# is older. The official static Linux build, pinned by its SHA-256 (the
# archive is also signed by minisign's author with
# RWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3, checked when
# the pin was set). To update: set version and sum from the release's
# minisign-<version>-linux.tar.gz after checking its .minisig with that key.
# Usage: scripts/get-minisign.sh [directory] (default /usr/local/bin)
set -eu
version=2.0.1
sum=a6e6f0eb5affcd13b730fcd04acc0537c9260ef03eee0b510af2c35255c4273d
dest=${1:-/usr/local/bin}
case $(uname -m) in
x86_64 | amd64) arch=x86_64 ;;
aarch64 | arm64) arch=aarch64 ;;
*) echo "no minisign build for $(uname -m)" >&2; exit 1 ;;
esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
url=https://github.com/jedisct1/minisign/releases/download/$version/minisign-$version-linux.tar.gz
if command -v curl >/dev/null 2>&1; then
	curl -fsSL --proto =https --proto-redir =https -o "$tmp/m.tgz" "$url"
else
	wget -q -O "$tmp/m.tgz" "$url"
fi
printf '%s  %s\n' "$sum" "$tmp/m.tgz" | sha256sum -c - >/dev/null ||
	{ echo "minisign-$version-linux.tar.gz does not match its pinned SHA-256" >&2; exit 1; }
tar xzf "$tmp/m.tgz" -C "$tmp" "minisign-linux/$arch/minisign" 2>/dev/null
mkdir -p "$dest"
install -m 755 "$tmp/minisign-linux/$arch/minisign" "$dest/minisign"
echo "minisign $version installed into $dest"
