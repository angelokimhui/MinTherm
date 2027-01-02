MTT_VER=$(sed -n 's/^version=//p' "$MODPATH/module.prop" 2>/dev/null)
ui_print "- Minimal Thermal Tweak ${MTT_VER:-}"
ui_print "- Install copies files only; nothing is applied or changed."
ui_print "- Changes happen only when you press Action (scan + apply; press again to revert)."
ui_print "- It uses: BCL thermal-zone 'mode', GPU/UFS/thermal_message sysfs nodes, WALT input boost,"
ui_print "  kernel/vm/io/net tunables, in-memory properties, a few Android settings (backed up)."
ui_print "- Perf HAL CPU max (PERF_MAX_FREQ=1): patched runtime copies of the Perf HAL XML configs are"
ui_print "  bind-mounted from the module state dir; no ROM partition is written. Revert unmounts them."
ui_print "- Reboot after installing: it also drops the bind mounts an older version of this module made."
ui_print "- Undo: press Action again, or reboot."

# Settings file and app list are created / extended by the native binary.
[ -f "$MODPATH/bin/mttd" ] && chmod 0755 "$MODPATH/bin/mttd"
if [ -x "$MODPATH/bin/mttd" ]; then
  "$MODPATH/bin/mttd" seed | while IFS= read -r l; do ui_print "$l"; done
else
  ui_print "- bin/mttd missing: the module will not work"
fi

set_perm_recursive "$MODPATH" 0 0 0755 0644
for f in mtt.sh service.sh action.sh uninstall.sh; do
  set_perm "$MODPATH/$f" 0 0 0755
done
[ -f "$MODPATH/bin/mttd" ] && set_perm "$MODPATH/bin/mttd" 0 0 0755
