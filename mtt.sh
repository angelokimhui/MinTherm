#!/system/bin/sh
# mtt.sh - thin wrapper: everything runs in the native binary bin/mttd.
SELF=$0
case $SELF in /*) ;; *) SELF="$(pwd)/$SELF" ;; esac
MODDIR=${SELF%/*}
B="$MODDIR/bin/mttd"
[ -x "$B" ] || { echo "[ERROR] bin/mttd is missing: the module needs its native binary"; exit 1; }
exec "$B" "$@"
