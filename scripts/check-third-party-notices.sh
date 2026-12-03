#!/usr/bin/env bash
# Checks that a THIRD_PARTY_NOTICES file covers every module linked into aidf on every release target.
# The targets are read from .goreleaser.yaml (builds: goos x goarch), independently of third-party-notices.sh,
# so a platform-only dependency (for example a Windows keyring module) cannot be missed silently.
# Usage: scripts/check-third-party-notices.sh <notices file>
set -euo pipefail

notices=$(cd "$(dirname "${1:?usage: scripts/check-third-party-notices.sh <notices file>}")" && pwd)/$(basename "$1")
cd "$(dirname "$0")/.."

targets=$(awk '
  { sub(/\r$/, "") }
  /^[[:space:]]*goos:/   { sec = "os"; next }
  /^[[:space:]]*goarch:/ { sec = "arch"; next }
  /^[[:space:]]*- / && sec != "" { v = $2; if (sec == "os") os[++no] = v; else arch[++na] = v; next }
  { sec = "" }
  END { for (i = 1; i <= no; i++) for (j = 1; j <= na; j++) print os[i] "/" arch[j] }
' .goreleaser.yaml)
if [ -z "$targets" ]; then
  echo "check-third-party-notices: no goos/goarch found in .goreleaser.yaml" >&2
  exit 1
fi

missing=0
for target in $targets; do
  while read -r path version; do
    [ -n "$path" ] || continue
    if ! grep -qxF "$path $version" "$notices"; then
      echo "check-third-party-notices: $target links $path $version, which has no section in $notices" >&2
      missing=1
    fi
  done < <(CGO_ENABLED=0 GOOS=${target%/*} GOARCH=${target#*/} go list -mod=readonly -deps \
    -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}' ./cmd/aidf | sort -u)
done
exit "$missing"
