#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

export LOL_SAFE_MODE=1
export GOCACHE="${TMPDIR:-/tmp}/lol-leaderboard-go-build-cache"
export GOMODCACHE="${TMPDIR:-/tmp}/lol-leaderboard-go-mod-cache"

mkdir -p .bin
go build -o .bin/web ./cmd/web

echo "Running in SAFE MODE (background jobs disabled)"
echo "GOCACHE=$GOCACHE"
echo "GOMODCACHE=$GOMODCACHE"

exec ./.bin/web
