#!/usr/bin/env bash
set -euo pipefail

tag="${1:?a release tag is required}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
version="${tag#v}"
mirror="${MIRROR:-https://synapfoundry.ai/static/mcp}"

# If a newer release was published meanwhile, this job yields to it instead of retrying.
manifest="$(curl -fsSL "$mirror/latest.json")"
if ! grep -Fq "\"version\": \"$version\"" <<< "$manifest"; then
    echo "the mirror's latest release differs from $tag."
    exit 1
fi

checksums="$(curl -fsSL "$mirror/$tag/checksums.txt")"
for platform in darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz windows_amd64.zip windows_arm64.zip; do
    asset="aidf_${version}_${platform}"
    grep -Fq "  $asset" <<< "$checksums"
    grep -Fq "\"name\": \"$asset\"" <<< "$manifest"
    curl -fsSL --head "$mirror/$tag/$asset" >/dev/null
done

# An annotated tag points to a tag object that cannot be pushed as a branch, so push the commit it points to.
# Only fast-forwards are allowed. Retrying the same tag converges to the already published state.
git push origin "refs/tags/$tag^{commit}:refs/heads/releases"
