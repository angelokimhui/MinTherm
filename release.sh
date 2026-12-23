#!/bin/sh
# release.sh - build the two deliverables from this source tree.
#   sh release.sh <version> <out dir>
# -> <out>/mintherm_<version>.zip      flashable module: no source, comment-free scripts
# -> <out>/mintherm_<version>_src.zip  full source tree (this folder), commented
set -e
V=${1:?version, e.g. v4.9}; OUT=${2:?out dir}
HERE=$(cd "$(dirname "$0")" && pwd); W=$(mktemp -d); mkdir -p "$OUT"; OUT=$(cd "$OUT" && pwd)
[ -f "$HERE/bin/mttd" ] || { echo "bin/mttd is missing: run  sh src/build.sh  first"; exit 1; }
case $V in v*) N=${V#v}; N=$(echo "$N" | tr -d .);; *) echo "version must look like v4.9"; exit 1;; esac
sed -i "s/^version=.*/version=$V/;s/^versionCode=.*/versionCode=$N/" "$HERE/module.prop"
find "$HERE" -name __pycache__ -prune -exec rm -rf {} +
# source package
( cd "$HERE/.." && rm -f "$OUT/mintherm_${V}_src.zip" && zip -qr "$OUT/mintherm_${V}_src.zip" "$(basename "$HERE")" \
    -x '*/state/*' '*/mtt.log' '*/.git/*' '*/.github/*' '*/dist/*' '*/out/*' '*.zip' )
# module package
M="$W/m"; mkdir -p "$M"
( cd "$HERE" && tar cf - --exclude=./src --exclude=./release.sh --exclude=./README.md --exclude=./DEV.md --exclude=./README.short --exclude=./lite --exclude=./release_lite.sh \
    --exclude=./state --exclude=./mtt.log --exclude=./.git --exclude=./.github --exclude=./.gitignore --exclude=./dist --exclude=./out --exclude='*.zip' --exclude='*.py' . ) | ( cd "$M" && tar xf - )
for f in mtt.sh service.sh post-fs-data.sh customize.sh uninstall.sh action.sh; do
  [ -f "$M/$f" ] || continue
  awk 'NR==1 && /^#!/ {print; next} /^[ \t]*#/ {next} /^[ \t]*$/ {next} {print}' "$M/$f" > "$M/$f.t" && mv "$M/$f.t" "$M/$f"
  sh -n "$M/$f"
done
cp "$HERE/README.short" "$M/README.md" 2>/dev/null || true
rm -f "$OUT/mintherm_$V.zip"; ( cd "$M" && zip -qr "$OUT/mintherm_$V.zip" . )
unzip -tq "$OUT/mintherm_$V.zip" && unzip -tq "$OUT/mintherm_${V}_src.zip"
rm -rf "$W"; ls -l "$OUT"/mintherm_${V}*.zip
