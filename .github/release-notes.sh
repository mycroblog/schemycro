#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Prints the release notes of the version tag $1: the commits since the previous version tag,
# grouped by their Conventional Commits type, and a link to the full comparison. The commits on
# main are squash merges whose subjects are the pull request titles.
set -euo pipefail

tag=$1
repo=${GITHUB_REPOSITORY:-mycroblog/schemycro}
prev=$(git describe --tags --abbrev=0 --match 'v*' "$tag^" 2>/dev/null || true)
range=${prev:+$prev..}$tag
subjects=$(git log --first-parent --format='%s' "$range")

section() {
  local title=$1 lines
  lines=$(grep -E "$2" <<<"$subjects" | sed 's/^/- /' || true)
  if [[ -n $lines ]]; then
    printf '### %s\n\n%s\n\n' "$title" "$lines"
  fi
}

breaking='^[a-z]+(\([^)]*\))?!:'
section "Breaking changes" "$breaking"
section "Features" '^feat(\([^)]*\))?:'
section "Fixes" '^fix(\([^)]*\))?:'
rest=$(grep -vE "$breaking|^(feat|fix)(\([^)]*\))?:" <<<"$subjects" | sed 's/^/- /' || true)
if [[ -n $rest ]]; then
  printf '### Other changes\n\n%s\n\n' "$rest"
fi
if [[ -n $prev ]]; then
  printf '**Full changes**: https://github.com/%s/compare/%s...%s\n' "$repo" "$prev" "$tag"
else
  printf '**Full changes**: https://github.com/%s/commits/%s\n' "$repo" "$tag"
fi
