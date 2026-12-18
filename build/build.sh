#!/usr/bin/env bash
# Reproducible build of the Windows x64 portable binary.
#
# Requirements: a Go toolchain (the repo pins go 1.27 in go.mod). No network is
# needed: both dependencies are bundled under third_party/ and wired in via
# replace directives, so the build is fully offline.
#
# Usage:  build/build.sh [output-dir]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${1:-$ROOT/dist}"
mkdir -p "$OUT"

cd "$ROOT"

# Version string: git description if available, else a date tag.
VERSION="$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || date +%Y%m%d)"

export CGO_ENABLED=0 GOOS=windows GOARCH=amd64 GOFLAGS=-mod=mod GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local

# -H windowsgui: no console window for the GUI.
# -trimpath + fixed buildid: reproducible output independent of build path.
go build -trimpath \
  -ldflags "-s -w -H windowsgui -X main.version=${VERSION} -buildid=" \
  -o "$OUT/csc-manager.exe" ./cmd/csc-manager

echo "Built: $OUT/csc-manager.exe (version ${VERSION})"
( cd "$OUT" && sha256sum csc-manager.exe )
