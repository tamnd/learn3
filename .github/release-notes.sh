#!/bin/sh
# release-notes.sh <version>: print the part of CHANGELOG.md for one version, and fail when there is none
set -eu
awk -v v="$1" '
  /^## / { on = ($2 == v || $2 == "[" v "]"); next }
  on     { if ($0 != "" || n) { print; n++ } }
  END    { exit !n }
' CHANGELOG.md
