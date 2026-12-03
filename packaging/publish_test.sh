#!/usr/bin/env bash
# Run the publish checks without network or S3.
# Usage: bash packaging/publish_test.sh [packaging/publish.sh]
set -euo pipefail
SCRIPT="$(realpath "${1:-packaging/publish.sh}")"
ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT
V=9.9.9
platforms=(darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz windows_amd64.zip windows_arm64.zip)

mk() {
    local dir=$1 count=$2 n=0 p
    mkdir -p "$dir"
    for p in "${platforms[@]}"; do
        if (( n >= count )); then break; fi
        echo cli > "$dir/aidf_${V}_$p"
        n=$((n + 1))
    done
    (cd "$dir" && sha256sum aidf_* > checksums.txt)
}

run() {
    local name=$1 expected=$2 count=${3:-0} code=0
    ASSET_DIR="$ROOT/$name" STAGING="$ROOT/$name-stage" S3_BUCKET= PUBLISH_CMD= \
        bash "$SCRIPT" "$V" > "$ROOT/$name.log" 2>&1 || code=$?
    if [[ "$expected" == fail ]]; then
        if [[ $code -eq 0 || -e "$ROOT/$name-stage/latest.json" ]]; then
            echo "FAIL: $name accepted invalid release" >&2; exit 1
        fi
    else
        if [[ $code -ne 0 ]]; then cat "$ROOT/$name.log"; exit 1; fi
        python3 - "$ROOT/$name-stage" "$count" <<'PY'
import hashlib, json, pathlib, sys
root = pathlib.Path(sys.argv[1])
m = json.loads((root / 'latest.json').read_text())
assert m['version'] == '9.9.9'
assert m['baseUrl'] == 'https://synapfoundry.ai/static/mcp/v9.9.9/'
assert len(m['assets']) == int(sys.argv[2])
assert len({a['name'] for a in m['assets']}) == len(m['assets'])
for a in m['assets']:
    assert hashlib.sha256((root / 'v9.9.9' / a['name']).read_bytes()).hexdigest() == a['sha256']
assert (root / 'install.md').is_file()
PY
    fi
    echo "PASS: $name"
}

mk "$ROOT/full" 6; run full ok 6
# Do not publish an old aidf-mcp-only release with no aidf assets.
mkdir -p "$ROOT/mcp-only"
for p in "${platforms[@]}"; do echo mcp > "$ROOT/mcp-only/aidf-mcp_${V}_$p"; done
(cd "$ROOT/mcp-only" && sha256sum aidf-mcp_* > checksums.txt)
run mcp-only fail
mk "$ROOT/partial" 3; run partial fail
mk "$ROOT/corrupt" 6
echo broken >> "$ROOT/corrupt/aidf_${V}_linux_amd64.tar.gz"
run corrupt fail
mk "$ROOT/missing-checksum" 6
sed -i '/aidf_.*linux_amd64/d' "$ROOT/missing-checksum/checksums.txt"
run missing-checksum fail
mk "$ROOT/duplicate-checksum" 6
head -1 "$ROOT/duplicate-checksum/checksums.txt" >> "$ROOT/duplicate-checksum/checksums.txt"
run duplicate-checksum fail
mk "$ROOT/wrong-platform" 6
mv "$ROOT/wrong-platform/aidf_${V}_windows_arm64.zip" "$ROOT/wrong-platform/aidf_${V}_freebsd_arm64.zip"
run wrong-platform fail
mk "$ROOT/extra" 6
cp "$ROOT/extra/aidf_${V}_windows_arm64.zip" "$ROOT/extra/aidf_${V}_freebsd_arm64.zip"
run extra fail
mk "$ROOT/absent-asset" 6
# Do not put assets that exist only in checksums into the manifest.
echo '0000000000000000000000000000000000000000000000000000000000000000  aidf_0.0.1_linux_amd64.tar.gz' >> "$ROOT/absent-asset/checksums.txt"
run absent-asset ok 6

# If the mirror has a newer release, retrying an older tag does not roll back latest.json.
guard() {
    local name=$1 current=$2 expected=$3 code=0
    mkdir -p "$ROOT/$name-mirror"
    printf '{\n  "version": "%s",\n  "assets": []\n}\n' "$current" > "$ROOT/$name-mirror/latest.json"
    ASSET_DIR="$ROOT/full" STAGING="$ROOT/$name-stage" S3_BUCKET= PUBLISH_CMD=true \
        LATEST_URL="file://$ROOT/$name-mirror/latest.json" \
        bash "$SCRIPT" "$V" > "$ROOT/$name.log" 2>&1 || code=$?
    if [[ "$expected" == ok && $code -ne 0 ]] || [[ "$expected" == fail && ( $code -eq 0 || -e "$ROOT/$name-stage/latest.json" ) ]]; then
        cat "$ROOT/$name.log"; echo "FAIL: $name" >&2; exit 1
    fi
    echo "PASS: $name"
}
guard older-mirror 9.9.8 ok
guard same-mirror 9.9.9 ok
guard newer-mirror 9.10.0 fail

# Advancing releases: push an annotated tag's commit as a fast-forward only.
MARKET="$(dirname "$SCRIPT")/publish-marketplace.sh"
market() {
    local tag=$1 expected=$2 code=0 version=${1#v} p
    local mirror="$ROOT/market-mirror"
    rm -rf "$mirror"; mkdir -p "$mirror/$tag"
    printf '{\n  "version": "%s",\n  "assets": [\n' "$version" > "$mirror/latest.json"
    for p in "${platforms[@]}"; do
        echo cli > "$mirror/$tag/aidf_${version}_$p"
        printf '    {"name": "%s", "sha256": "x"},\n' "aidf_${version}_$p" >> "$mirror/latest.json"
    done
    printf '  ]\n}\n' >> "$mirror/latest.json"
    (cd "$mirror/$tag" && sha256sum aidf_* > checksums.txt)
    (cd "$ROOT/market-work" && MIRROR="file://$mirror" bash "$MARKET" "$tag") > "$ROOT/market-$tag.log" 2>&1 || code=$?
    if [[ "$expected" == ok ]]; then
        [[ $code -eq 0 && "$(git -C "$ROOT/market.git" rev-parse refs/heads/releases)" == "$(git -C "$ROOT/market-work" rev-parse "$tag^{commit}")" ]] \
            || { cat "$ROOT/market-$tag.log"; echo "FAIL: market $tag" >&2; exit 1; }
    elif [[ $code -eq 0 ]]; then
        echo "FAIL: market $tag accepted non-fast-forward" >&2; exit 1
    fi
    echo "PASS: market $tag $expected"
}
git init -q --bare "$ROOT/market.git"
git clone -q "$ROOT/market.git" "$ROOT/market-work" 2>/dev/null
git -C "$ROOT/market-work" -c user.name=t -c user.email=t@t commit -q --allow-empty -m one
git -C "$ROOT/market-work" -c user.name=t -c user.email=t@t tag -a v1.0.0 -m v1.0.0
git -C "$ROOT/market-work" -c user.name=t -c user.email=t@t commit -q --allow-empty -m two
git -C "$ROOT/market-work" -c user.name=t -c user.email=t@t tag -a v1.0.1 -m v1.0.1
market v1.0.0 ok
market v1.0.0 ok   # retry of the same tag
market v1.0.1 ok
market v1.0.0 fail # never roll back to an older tag
