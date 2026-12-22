#!/system/bin/sh
# Boot: the native binary waits for boot, honours AUTO_APPLY / disable_auto and applies.
SELF=$0
case $SELF in /*) ;; *) SELF="$(pwd)/$SELF" ;; esac
MODDIR=${SELF%/*}
B="$MODDIR/bin/mttd"
[ -x "$B" ] || { echo "[ERROR] bin/mttd is missing: the module needs its native binary"; exit 1; }
exec "$B" boot
