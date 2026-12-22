#!/system/bin/sh
# Action button: test, then apply immediately; press again to revert.
SELF=$0
case $SELF in /*) ;; *) SELF="$(pwd)/$SELF" ;; esac
MODDIR=${SELF%/*}
B="$MODDIR/bin/mttd"
[ -x "$B" ] || { echo "[ERROR] bin/mttd is missing: the module needs its native binary"; exit 1; }
exec "$B" run
