#!/bin/sh
# Copyright 2026 Alexander Butenschön
# SPDX-License-Identifier: Apache-2.0
#
# Cross-compiles moodlemcp for Linux, macOS and Windows on amd64 and arm64
# (pure Go, CGO off) into dist/, with SHA256SUMS.
# Usage: scripts/release.sh [version]   (default: git describe)
set -eu
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
version=${1:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
mkdir -p dist
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
	os=${target%/*}
	arch=${target#*/}
	out=dist/moodlemcp-$os-$arch
	[ "$os" = windows ] && out=$out.exe
	echo "building $out ($version)"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out" ./cmd/moodlemcp
done
cd dist
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum moodlemcp-* >SHA256SUMS
else
	shasum -a 256 moodlemcp-* >SHA256SUMS
fi
cat SHA256SUMS
