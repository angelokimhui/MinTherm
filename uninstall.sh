#!/system/bin/sh
# Uninstall: undo everything.
SELF=$0
case $SELF in /*) ;; *) SELF="$(pwd)/$SELF" ;; esac
MODDIR=${SELF%/*}
B="$MODDIR/bin/mttd"
[ -x "$B" ] || { echo "[ERROR] bin/mttd is missing: the module needs its native binary"; exit 1; }
"$B" revert >/dev/null 2>&1
exit 0
