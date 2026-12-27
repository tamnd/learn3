#!/bin/sh
# Makes libertinus-math.woff2 from the OTF file of a Libertinus release. Needs curl, unzip, and pyftsubset with brotli (pip install fonttools brotli).
# The WOFF2 file of the release cannot be used, because it has no MATH table and no GSUB table.
set -eu
version=7.051
sum=4d9be29b5cb380c35af8ba967abcc752ad1e07be1f738a9789c33e0dd7478c92
dir=$(mktemp -d)
trap 'rm -r "$dir"' EXIT
curl -sSfL -o "$dir/font.zip" "https://github.com/alerque/libertinus/releases/download/v$version/Libertinus-$version.zip"
echo "$sum  $dir/font.zip" | shasum -a 256 -c -
unzip -qj "$dir/font.zip" "Libertinus-$version/static/OTF/LibertinusMath-Regular.otf" -d "$dir"
pyftsubset "$dir/LibertinusMath-Regular.otf" --unicodes='*' --layout-features=ssty,mark,mkmk,ccmp,locl,rtlm --no-hinting --desubroutinize --flavor=woff2 --output-file=libertinus-math.woff2
