#!/bin/sh
# Prints one version's section of CHANGELOG.md (without its heading), for the
# GitHub release notes. Fails if the version has no section, so a release
# can't go out without a changelog.
#   scripts/release-notes.sh v0.2.0
set -eu
tag="${1:?usage: release-notes.sh vX.Y.Z}"
file="${2:-CHANGELOG.md}"
out=$(awk -v tag="$tag" '
  /^## / { if (found) exit; split($0, a, " "); if (a[2] == tag) { found = 1; next } }
  found { print }
' "$file")
if [ -z "$(printf '%s' "$out" | tr -d '[:space:]')" ]; then
  echo "release-notes: no section for $tag in $file" >&2
  exit 1
fi
printf '%s\n' "$out"
