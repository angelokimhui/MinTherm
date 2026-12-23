#!/bin/sh
# release_lite.sh - build the LITE module from this source tree (same bin/mttd, marker file "lite" switches it to sconfig-only).
#   sh release_lite.sh <version> <out dir>      -> <out>/mintherm_lite_<version>.zip   (no profiles, no conf/, no source)
# The matching source package is the normal one from release.sh (it contains lite/ and this script).
set -e
V=${1:?version, e.g. v4.22}; OUT=${2:?out dir}
HERE=$(cd "$(dirname "$0")" && pwd); W=$(mktemp -d); mkdir -p "$OUT"; OUT=$(cd "$OUT" && pwd)
[ -f "$HERE/bin/mttd" ] || { echo "bin/mttd is missing: run  sh src/build.sh  first"; exit 1; }
case $V in v*) N=${V#v}; N=$(echo "$N" | tr -d .);; *) echo "version must look like v4.22"; exit 1;; esac
M="$W/m"; mkdir -p "$M/bin" "$M/META-INF"
cp -R "$HERE/META-INF/." "$M/META-INF/"
cp "$HERE/bin/mttd" "$M/bin/mttd"
for f in mtt.sh service.sh action.sh uninstall.sh; do cp "$HERE/$f" "$M/$f"; done
cp "$HERE/lite/config.sh" "$HERE/lite/customize.sh" "$HERE/lite/README.md" "$M/"
sed "s/^version=.*/version=$V/;s/^versionCode=.*/versionCode=$N/" "$HERE/lite/module.prop" > "$M/module.prop"
: > "$M/lite"
for f in mtt.sh service.sh customize.sh uninstall.sh action.sh; do
  awk 'NR==1 && /^#!/ {print; next} /^[ \t]*#/ {next} /^[ \t]*$/ {next} {print}' "$M/$f" > "$M/$f.t" && mv "$M/$f.t" "$M/$f"
  sh -n "$M/$f"
done
rm -f "$OUT/mintherm_lite_$V.zip"; ( cd "$M" && zip -qr "$OUT/mintherm_lite_$V.zip" . )
unzip -tq "$OUT/mintherm_lite_$V.zip"; rm -rf "$W"; ls -l "$OUT/mintherm_lite_$V.zip"
