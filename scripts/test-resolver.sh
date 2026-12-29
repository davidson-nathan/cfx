#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
check_version() {
  local tag=$1 dirty=$2 distance=$3 count=$4 expected=$5 numeric=$6
  local full actual_numeric
  full=$(env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT=deadbeefcafe0123456789012345678901234567 \
    CFX_VERSION_DIRTY="$dirty" CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$count" \
    sh "$root/tools/cfx-version.sh" --full)
  actual_numeric=$(env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT=deadbeefcafe0123456789012345678901234567 \
    CFX_VERSION_DIRTY="$dirty" CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$count" \
    sh "$root/tools/cfx-version.sh" --numeric)
  if [[ "$full" != "$expected" || "$actual_numeric" != "$numeric" ]]; then
    printf 'Version mismatch for %s: %s (%s)\n' "$tag" "$full" "$actual_numeric" >&2
    return 1
  fi
}
check_version v0.2.0 0 0 42 0.2.0 0.2.0
check_version v0.2.0-rc.1 0 0 42 0.2.0-rc.1 0.2.0
check_version v0.2.0 0 7 42 0.2.0-dev.7+gdeadbeefcafe 0.2.0
check_version v0.2.0 1 0 42 0.2.0-dev.0+gdeadbeefcafe.dirty 0.2.0
check_version "" 0 0 73 0.0.0-dev.73+gdeadbeefcafe 0.0.0
check_version v0.2.0-01 0 0 71 0.0.0-dev.71+gdeadbeefcafe 0.0.0
printf 'CFX resolver checks passed\n'
