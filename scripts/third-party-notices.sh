#!/usr/bin/env bash
# Writes the license texts of the Go standard library and of every module linked into aidf to one file,
# which the release archives ship next to the binary (.goreleaser.yaml). Needs only the Go toolchain.
# Usage: scripts/third-party-notices.sh <output file>
set -euo pipefail

out=${1:?usage: scripts/third-party-notices.sh <output file>}
mkdir -p "$(dirname "$out")"
cd "$(dirname "$0")/.."

section() { # <title> <license files…>
  printf '\n================================================================\n%s\n================================================================\n' "$1"
  shift
  for f in "$@"; do
    printf '\n--- %s ---\n\n' "$(basename "$f")"
    cat "$f"
  done
}

{
  echo "aidf is licensed under the Apache License 2.0 (LICENSE)."
  echo "Release binaries include the following third-party software, under the licenses reproduced below."
  section "Go standard library $(go env GOVERSION)" "$(go env GOROOT)/LICENSE"
  # Release binaries are built for every goos/goarch pair in .goreleaser.yaml, and some modules are linked on only
  # some of them (the Windows keyring, terminal detection), so the module list is the union over all targets.
  # scripts/check-third-party-notices.sh checks the output against the targets in .goreleaser.yaml.
  for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
    CGO_ENABLED=0 GOOS=${target%/*} GOARCH=${target#*/} go list -mod=readonly -deps \
      -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}' ./cmd/aidf
  done |
    sort -u |
    while read -r path version; do
      dir=$(go list -mod=readonly -m -f '{{if .Replace}}{{.Replace.Dir}}{{else}}{{.Dir}}{{end}}' "$path")
      mapfile -t files < <(find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'LICENCE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) | sort)
      if [ "${#files[@]}" -eq 0 ]; then
        echo "third-party-notices: no license file in $path $version ($dir)" >&2
        exit 1
      fi
      section "$path $version" "${files[@]}"
    done
} >"$out.tmp"
mv "$out.tmp" "$out"
