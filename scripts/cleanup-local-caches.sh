#!/usr/bin/env bash
set -euo pipefail

rm -rf "$HOME/Library/Caches/Google/"*
rm -rf "$HOME/Library/Caches/com.spotify.client/"*
rm -rf "$HOME/Library/Caches/com.microsoft.VSCode.ShipIt/"*

go clean -cache -testcache -modcache

df -h /
