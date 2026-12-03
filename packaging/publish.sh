#!/usr/bin/env bash
# Stage release artifacts in the synapfoundry.ai/static/mcp/ mirror layout.
#
# Usage:
#   packaging/publish.sh <version>             # e.g. packaging/publish.sh 0.2.1
#   ASSET_DIR=dist packaging/publish.sh 0.2.1  # reuse an already downloaded artifact directory
#
# Artifact source: if $ASSET_DIR is set, use aidf_<version>_* + checksums.txt in it;
# otherwise download them from GitHub Releases with gh (gh must be authenticated).
#
# Result (staging directory, default ./publish-staging/):
#   install.md            ← packaging/install.md
#   latest.json           ← version, assets, and sha256 manifest
#   v<version>/            ← the six aidf assets + checksums.txt
#
# Upload (public bucket): with S3_BUCKET set, publish under the mcp/ prefix.
#   e.g. S3_BUCKET=<public bucket> packaging/publish.sh 0.2.2
# synapfoundry.ai/static/* is already proxied to the bucket path, so uploading is all that is needed.
# For channels other than S3, set any upload command in the PUBLISH_CMD environment variable.
set -euo pipefail

VERSION="${1:?usage: publish.sh <version>  (e.g. 0.2.1, without the 'v' prefix)}"
VERSION="${VERSION#v}"
REPO="Synapsoft/ai-data-foundry-cli"
BASE_URL="https://synapfoundry.ai/static/mcp"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STAGING="${STAGING:-$ROOT/publish-staging}"
ASSET_DIR="${ASSET_DIR:-}"

# So that retrying an older tag never moves the mirror backwards, stop before uploading if this version is lower than the mirror's.
# The same version is treated as a retry and allowed.
if [[ -n "${S3_BUCKET:-}${PUBLISH_CMD:-}" ]]; then
    current="$(curl -fsSL "${LATEST_URL:-$BASE_URL/latest.json}" | grep -o '"version": *"[^"]*"' | head -n1 | cut -d'"' -f4)"
    [[ -n "$current" ]] || { echo "error: could not read the version from the mirror's latest.json" >&2; exit 1; }
    if [[ "$(printf '%s\n%s\n' "$current" "$VERSION" | sort -V | tail -n1)" != "$VERSION" ]]; then
        echo "error: the mirror already has a newer release v$current; not publishing v$VERSION" >&2
        exit 1
    fi
fi

workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT

# 1) Collect assets
if [[ -n "$ASSET_DIR" ]]; then
    cp "$ASSET_DIR"/aidf_"${VERSION}"_*.{tar.gz,zip} "$workdir"/ 2>/dev/null || true
    cp "$ASSET_DIR"/checksums.txt "$workdir"/
else
    gh release download "v${VERSION}" -R "$REPO" -D "$workdir"
fi

cd "$workdir"
shopt -s nullglob
assets=(aidf_"${VERSION}"_*)
shopt -u nullglob
[[ -f checksums.txt ]] || { echo "error: checksums.txt is missing" >&2; exit 1; }
# Do not publish a release that has the right count but is missing a platform.
platforms=(darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz windows_amd64.zip windows_arm64.zip)
[[ ${#assets[@]} -eq 6 ]] || { echo "error: ${#assets[@]} aidf assets (expected exactly 6)" >&2; exit 1; }
for platform in "${platforms[@]}"; do
    name="aidf_${VERSION}_${platform}"
    [[ -f "$name" ]] || { echo "error: missing platform asset: $name" >&2; exit 1; }
done

# 2) Every asset to publish must have exactly one checksum line.
# --ignore-missing alone could miss checksums missing for some assets.
: > verified-checksums.txt
for name in "${assets[@]}"; do
    awk -v name="$name" '$2 == name {print; n++} END {if (n != 1) exit 1}' checksums.txt >> verified-checksums.txt || {
        echo "error: checksum line missing or duplicated: $name" >&2; exit 1;
    }
done
sha256sum -c verified-checksums.txt

# 3) Create the staging layout
rm -rf "$STAGING"
mkdir -p "$STAGING/v${VERSION}"
cp "${assets[@]}" checksums.txt "$STAGING/v${VERSION}/"
cp "$ROOT/packaging/install.md" "$STAGING/install.md"

# 4) Generate latest.json (from checksums.txt)
{
    printf '{\n  "version": "%s",\n  "baseUrl": "%s/v%s/",\n  "assets": [\n' "$VERSION" "$BASE_URL" "$VERSION"
    first=1
    while read -r sha name; do
        [[ $first -eq 1 ]] || printf ',\n'
        first=0
        printf '    {"name": "%s", "sha256": "%s"}' "$name" "$sha"
    done < verified-checksums.txt
    printf '\n  ]\n}\n'
} > "$STAGING/latest.json"

echo "staged: $STAGING"
find "$STAGING" -type f | sort

# 5) Upload
# install.md and latest.json are uploaded separately with an explicit Content-Type and no-cache
# (S3 guesses octet-stream for .md, and both files must take effect immediately. Versioned assets are immutable, so default caching is fine).
if [[ -n "${S3_BUCKET:-}" ]]; then
    prefix="s3://${S3_BUCKET}/mcp"
    aws s3 sync "$STAGING/" "$prefix/" --exclude install.md --exclude latest.json
    aws s3 cp "$STAGING/install.md" "$prefix/install.md" \
        --content-type "text/markdown; charset=utf-8" --cache-control "no-cache"
    aws s3 cp "$STAGING/latest.json" "$prefix/latest.json" \
        --content-type "application/json" --cache-control "no-cache"
    echo "uploaded: $prefix/ → check serving with: curl -fsSL ${BASE_URL}/latest.json"
elif [[ -n "${PUBLISH_CMD:-}" ]]; then
    echo "running upload: $PUBLISH_CMD"
    eval "$PUBLISH_CMD"
else
    echo "S3_BUCKET/PUBLISH_CMD not set — upload manually (target: ${BASE_URL}/)"
fi
