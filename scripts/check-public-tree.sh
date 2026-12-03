#!/usr/bin/env bash
# Fails if tracked files contain internal references or non-English text outside the allowed files.
# aidf is a global service: code, comments, messages and docs are English; only README.<lang>.md is localized.
#
# Usage: scripts/check-public-tree.sh [<tree-ish>]   (default: the index, i.e. what would be committed)
set -euo pipefail

# "pattern<TAB>allowed paths (space separated, or -)"
LEAK_RULES=(
    $'dev\\.synap\\.co\\.kr\tinternal/cli/update.go internal/cli/update_test.go'
    $'its\\.synap|repo\\.synap|synapsoft\\.co\\.kr\t-'
    $'ADF-[0-9]+|stack/ADF\t-'
    $'prod-public\t-'
    $'/home/(?!me/|claude/)[a-z0-9_-]+/\t-'
)
# Files that may contain Korean. Tests and testdata are fixtures (server data, Unicode cases).
KOREAN_ALLOW=(README.ko.md README.md docs/cli.md docs/mcp.md packaging/install.md
    plugins/aidf/skills/aidf/references/flows.md internal/cli/cli.go internal/cli/testrun.go
    internal/ops/testrun.go internal/tools/testrun.go)

tree="${1:-$(git write-tree)}"
fail=0
for rule in "${LEAK_RULES[@]}"; do
    pattern="${rule%%$'\t'*}" allow="${rule#*$'\t'}"
    while IFS= read -r hit; do
        [[ -n "$hit" ]] || continue
        hit="${hit#*:}"
        file="${hit%%:*}"
        [[ "$file" == scripts/check-public-tree.sh ]] && continue # its own pattern list
        if [[ "$allow" != - && " $allow " == *" $file "* ]]; then continue; fi
        printf 'internal reference: %s\n' "${hit:0:160}" >&2
        fail=1
    done < <(git grep -nIP "$pattern" "$tree" -- . 2>/dev/null || true)
done
while IFS= read -r file; do
    [[ -n "$file" ]] || continue
    file="${file#*:}"
    case "$file" in *_test.go|*/testdata/*) continue ;; esac
    if [[ " ${KOREAN_ALLOW[*]} " == *" $file "* ]]; then continue; fi
    echo "non-English text (write it in English or add a README.<lang>.md): $file" >&2
    fail=1
done < <(git grep -lIP '[\x{AC00}-\x{D7A3}]' "$tree" -- . 2>/dev/null || true)
if ((fail)); then
    echo "public tree check failed" >&2
    exit 1
fi
echo "public tree check passed ($(git ls-tree -r --name-only "$tree" | wc -l) files)"
