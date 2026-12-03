#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Succeeds if the commit $1 may be released: it is on main, and a push run of ci.yml on main for
# that commit succeeded with lint, test and history each successful, so that it passed both checks
# of ADR-0023 §2 of mycroblog/my. Otherwise it prints why and fails.
set -euo pipefail

sha=$1
repo=${GITHUB_REPOSITORY:-mycroblog/schemycro}

status=$(gh api "repos/$repo/compare/main...$sha" -q .status)
if [[ $status != identical && $status != behind ]]; then
  echo "::error::$sha is not on main (compared with main: $status)"
  exit 1
fi

runs=$(gh api "repos/$repo/actions/workflows/ci.yml/runs?head_sha=$sha&event=push&branch=main&status=success" -q '.workflow_runs[].id')
for run in $runs; do
  passed=$(gh api "repos/$repo/actions/runs/$run/jobs" \
    -q '[.jobs[] | select((.name == "lint" or .name == "test" or .name == "history") and .conclusion == "success")] | length')
  if [[ $passed == 3 ]]; then
    echo "$sha passed lint, test and history on main: https://github.com/$repo/actions/runs/$run"
    exit 0
  fi
done
echo "::error::No push run of ci.yml on main passed lint, test and history for $sha. Once one does, re-run this workflow."
exit 1
