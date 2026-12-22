# Minimal Thermal Tweak Lite

Only switches the thermal profile index `/sys/class/thermal/thermal_message/sconfig`. Nothing is mounted, no ROM file is replaced, no service is restarted,
no other kernel node, property or Android setting is changed. Revert or reboot undoes it.

What it follows (native service bin/mttd, event driven):
- balance_mode: 1 = sconfig 6, 2 = 6, 3 = 1
- phone call = 5, screen off = 1; priority: call, screen off, balance_mode

The profiles behind those numbers are the ROM's own stock files.

Use: install, press Action (1st = dry-run scan, 2nd = apply, then revert/apply), or from a root shell:
`sh /data/adb/modules/minthermal_lite/mtt.sh scan|apply|revert|status|log [N]|call|screen [s]`

Settings: /data/adb/minthermal_lite/config.conf. Boot-apply only runs after one manual apply; `disable_auto` or AUTO_APPLY=0 turns it off.
Do not run it together with the full module: apply refuses while the full module is enabled.
