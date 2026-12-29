#!/usr/bin/env bash
# Gets the program of the last release of each minor version, for TestUpgrade. The argument is the folder for the programs.
set -euo pipefail

folder=$1
repo=${GITHUB_REPOSITORY:-tamnd/learn3}
system=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in
  x86_64) machine=amd64 ;;
  *) machine=arm64 ;;
esac

versions=$(gh release list --repo "$repo" --limit 500 --exclude-drafts --exclude-pre-releases --json tagName --jq '.[].tagName' |
  grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | awk -F. '{last[$1 "." $2] = $0} END {for (v in last) print last[v]}' | sort -V)
[ -n "$versions" ]

for v in $versions; do
  file="learn3_${v#v}_${system}_${machine}.tar.gz"
  mkdir -p "$folder/$v"
  gh release download "$v" --repo "$repo" --dir "$folder/$v" --clobber --pattern "$file" --pattern checksums.txt
  (
    cd "$folder/$v"
    grep "  $file\$" checksums.txt | sha256sum --check --strict -
    tar xzf "$file" learn3
    rm "$file" checksums.txt
  )
done
