MTT_VER=$(sed -n 's/^version=//p' "$MODPATH/module.prop" 2>/dev/null)
ui_print "- Minimal Thermal Tweak Lite ${MTT_VER:-}"
ui_print "- Install copies files only; nothing is applied or changed."
ui_print "- It only writes the thermal profile index (thermal_message/sconfig). No bind mounts, no tweaks."
ui_print "- Changes happen only when you press Action (scan + apply; press again to revert)."
ui_print "- Undo: press Action again, or reboot."
if [ -d /data/adb/modules/minthermal ] && [ ! -e /data/adb/modules/minthermal/disable ]; then
  ui_print "- NOTE: the full Minimal Thermal Tweak module is enabled. Lite refuses to apply while it is, disable one of them."
fi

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
