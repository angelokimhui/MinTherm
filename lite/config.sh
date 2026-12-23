# Minimal Thermal Tweak LITE - shipped defaults. Replaced on every update: do not edit.
# Your settings are in /data/adb/minthermal_lite/config.conf (created at install, never overwritten).
# Settings missing from that file fall back to the values below.
# After editing: press Action to revert, then Action again to apply.
# Lite does one thing: it switches /sys/class/thermal/thermal_message/sconfig (the thermal profile index). Nothing is mounted, no profile file is
# replaced, no service is restarted, no other node, property or setting is touched. All switches: 1 = on, 0 = off.

# ---- Boot apply
# Apply automatically after boot. Armed after one manual apply; an empty file "disable_auto" in the module folder also switches it off.
AUTO_APPLY=1
# Seconds to wait after boot completes before applying.
BOOT_DELAY=15

# ---- sconfig
# Fallback thermal profile index for /sys/class/thermal/thermal_message/sconfig, used only when thermal_message/balance_mode does not exist.
# While balance_mode exists, a built-in watcher keeps sconfig in step with it: balance_mode 1 -> sconfig 6, 2 -> 6, 3 -> 1 (BALANCE_MAP below). It reacts to file-write events (inotify, in the native service bin/mttd). The overrides below take priority over this map.
# In this ROM's thermal-map: 0 normal, 1 huanji, 5 phone, 6 nolimits, 10 navigation, 12 demo, 11 video, 19 mgame, 27 charge, 50 per-normal, 500 hp-normal, 501 hp-mgame. The profiles are the ROM's own: lite does not edit them.
# -1 = leave alone.
THERMAL_SCONFIG=6
# balance_mode -> sconfig, "mode:sconfig" pairs separated by commas. 1 = performance, 2 = balanced, 3 = power saving (as the HyperOS toggle reports them). A pair with a mode missing from the list leaves sconfig alone for that mode. Applied at the next apply.
BALANCE_MAP="1:6,2:6,3:1"
# chmod 444 the sconfig node after writing it so a non-root daemon cannot change it back. Unlocked on revert.
THERMAL_SCONFIG_LOCK=1

# ---- Overrides (built-in watcher; they apply whatever balance_mode is, and go away when the condition ends)
# Priority: phone call, screen off, then the balance_mode map. Default result: sconfig 6 (nolimits) except during a call (5) and with the screen off (1).
# Run the sconfig watcher (call detection included) as the native service bin/mttd. 0 = do not start it: then nothing follows balance_mode.
NATIVE_WATCHER=1
# Phone call override: while a call is active (telephony registry off-hook, any SIM) sconfig is forced to CALL_SCONFIG (5 = phone profile), screen off or on, whatever balance_mode is. It wins over the screen-off override.
CALL_MODE=1
# sconfig used while a call is active.
CALL_SCONFIG=5
# Seconds between call checks (one dumpsys telephony.registry per check).
CALL_POLL=10
# Screen off (thermal_message/screen_state is 0): sconfig is forced to this value (1 = huanji profile). -1 = off. If your config.conf still has the old value 5, change it to 1.
SCREEN_OFF_SCONFIG=1
