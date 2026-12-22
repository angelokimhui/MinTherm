# Minimal Thermal Tweak - shipped defaults. Replaced on every update: do not edit.
# Your settings are in /data/adb/minthermal/config.conf (created at install, never overwritten).
# Settings missing from that file fall back to the values below.
# After editing: press Action to revert, then Action again to apply.
# Dry run: su -c 'sh /data/adb/modules/minthermal/mtt.sh scan'
# All switches: 1 = on, 0 = off.

# ---- Node lock
# 1 = every sysfs / cgroup node this module changes is set to chmod 444 after the write, so non-root writers (system uid) are refused; the original mode is put back on revert.
# Root daemons with CAP_DAC_OVERRIDE (for example a root HAL) are NOT stopped by file modes; for those use the watchdog. /proc/sys files cannot be chmod'ed by the kernel, so they are left alone.
LOCK_NODES=1

# ---- BCL zones (battery current limit)
# Disable BCL thermal zones. Zones with a critical trip are never touched.
BCL_ENABLE=1
# Zone type fragments (case-insensitive) treated as BCL zones.
BCL_PATTERNS="bcl ibat"

# ---- CPU split
# Keeps everything that is not the top app off the prime cores (cpu6-7). Applied once and undone on revert (the watchdog keeps it in place if enabled).
# The top-app group keeps all cores. Empty = leave that group alone.
CPUSET_SPLIT=1
CPUSET_FOREGROUND="0-5"
CPUSET_BACKGROUND="0-1"
CPUSET_SYSTEM_BACKGROUND="0-2"
# Ceiling in percent for the CPU frequency that background / foreground tasks ask for (uclamp.max). 0 = leave alone.
UCLAMP_BACKGROUND_MAX=50
UCLAMP_FOREGROUND_MAX=100

# ---- Watchdog
# While applied, the native service re-sets the GPU / UFS / sconfig extras below if something puts them back (off by default).
# Does not affect the balance_mode -> sconfig watcher below, which runs on its own.
WATCHDOG=0
# The watchdog reacts at once when something writes one of its nodes (inotify, user-space writes only) and also checks on a timer, in case the kernel changed a node itself.
# It is paused while the screen is off (screen_state=0) and checks once when the screen comes back. 1 = keep watching with the screen off too.
WATCH_SCREEN_OFF=0
# Seconds between the timer checks.
WATCH_INTERVAL=10
# Upper limit for the check interval. While nothing drifts the interval doubles from WATCH_INTERVAL up to this, and resets on any drift. Set equal to WATCH_INTERVAL for a fixed interval.
WATCH_MAX_INTERVAL=60

# ---- Boot apply
# Apply automatically after boot. Armed after one manual apply; an empty file "disable_auto" in the module folder also switches it off.
AUTO_APPLY=1
# Seconds to wait after boot completes before applying.
BOOT_DELAY=15

# ---- Extras (GPU / UFS / thermal profile)
# GPU throttling := 0 (needs /sys/class/kgsl/kgsl-3d0, absent on some kernels).
GPU_THROTTLING_OFF=1
# UFS clock gating off: slightly lower storage latency, a little more power.
UFS_CLKGATE_OFF=1
# Fallback thermal profile index for /sys/class/thermal/thermal_message/sconfig, used only when thermal_message/balance_mode does not exist.
# While balance_mode exists, a built-in watcher (no switch, independent of WATCHDOG) keeps sconfig in step with it: balance_mode 1 -> sconfig 6, 2 -> 6, 3 -> 1 (BALANCE_MAP below). It reacts to file-write events (inotify, in the native service bin/mttd). The two overrides below take priority over this map.
# In this ROM's thermal-map: 0 normal, 1 huanji, 5 phone, 6 nolimits, 10 navigation, 12 demo, 11 video, 19 mgame, 27 charge, 50 per-normal, 500 hp-normal, 501 hp-mgame; 2 (abnormal) has no shipped profile file. -1 = leave alone.
THERMAL_SCONFIG=6
# balance_mode -> sconfig, "mode:sconfig" pairs separated by commas. 1 = performance, 2 = balanced, 3 = power saving (as the HyperOS toggle reports them). A pair with a mode missing from the list leaves sconfig alone for that mode. Applied at the next apply.
BALANCE_MAP="1:6,2:6,3:1"
# chmod 444 the sconfig node after writing it so a non-root daemon cannot change it back (the watchdog also re-writes it). Unlocked on revert.
THERMAL_SCONFIG_LOCK=1

# ---- Balance-mode overrides (built-in watcher; they apply whatever balance_mode is, and go away when the condition ends)
# Priority: phone call, screen off, then the balance_mode map. Default result: sconfig 6 (nolimits) except during a call (5) and with the screen off (1).
# Run the balance_mode / sconfig watcher, the call detection and the watchdog as the native service bin/mttd. 0 = do not start it: then there is no balance_mode sync and no watchdog.
NATIVE_WATCHER=1
# Phone call override: while a call is active (telephony registry off-hook, any SIM) sconfig is forced to CALL_SCONFIG (5 = the phone profile above), screen off or on, whatever balance_mode is. It wins over the screen-off override.
CALL_MODE=1
# sconfig used while a call is active.
CALL_SCONFIG=5
# Seconds between call checks (one dumpsys telephony.registry per check). Higher saves a little CPU but delays the switch.
CALL_POLL=5
# Screen off (thermal_message/screen_state is 0): sconfig is forced to this value (1 = huanji profile). -1 = off. If your config.conf still has the old value 5, change it to 1.
SCREEN_OFF_SCONFIG=1

# ---- Runtime tweaks (kernel nodes, properties, services; all undone by revert or reboot)
# Master switch for this block.
TWEAKS=1
# EDAC log_ce / log_ue and bpf_trace_printk event off.
TW_DEBUG_TOGGLES=1
# noirqdebug on, printk rate limit (TW_PRINTK_RATELIMIT).
TW_IRQ_PRINTK=1
# Xiaomi migt / metis package monitor and boost switches off.
TW_XIAOMI=1
# Block queue: add_random 0, iostats 0, rq_affinity, nomerges.
TW_IO=1
# VM: stat_interval, dirty_ratio, dirty_expire_centisecs (TW_VM_*).
TW_VM=1
# IRQ spread: nearly all interrupts sit on cpu0 (mask 0-1). With the screen on, each interrupt in IRQ_SPREAD_LIST gets its own cpu;
# with the screen off they go back to their original mask. Format: name@cpu, name#k@cpu (k-th interrupt of that name) or IRQNUM@cpu.
# Names come from /proc/interrupts. The service follows the screen state by event (no timer). On by default.
TW_IRQ_SPREAD=1
IRQ_SPREAD_LIST="ipcc_0@2 hfi@3 gpi_dmaa00000_gpii1@4 msm-vidc@5 xiaomi_tpsynaptics_tcm@1 gsi@3 i2c_geni#4@2 msm_drm@1"
# ---- Per-app refresh rate overrides (Hyper120 / PowerKeeper broadcast)
# Sends com.xiaomi.joyose.OVERRIDE_GAME_FRESHRATE to com.miui.powerkeeper for each app in refresh_rates.conf ("<package> <hz>").
# Default list is created at /data/adb/minthermal/refresh_rates.conf with com.google.android.youtube 120 (never overwritten).
REFRESH_OVERRIDE=1
# Seconds between re-sending refresh-rate overrides while the screen is on (0 = send once on apply/reload only).
REFRESH_POLL=15
# Optional custom path for the refresh-rate list. Empty = /data/adb/minthermal/refresh_rates.conf.
REFRESH_LIST=""
# Keep one core of the top cluster online (core_ctl min_cpus) so bursts do not wait for a core to unpause.
TW_CPU_LATENCY=1
# Replace the WALT touch boost values below (TW_INPUT_BOOST_FREQ, TW_INPUT_BOOST_MS)..
TW_INPUT_BOOST=1
# Use TCP BBR congestion control (only if the kernel offers it).
TW_NET_BBR=1
# Change Android settings (persist across reboots). Originals are saved to /data/adb/minthermal/settings.backup before the first change and put back by revert (Action), by uninstall, or by turning this off and applying.
TW_SETTINGS=1
# Turn off always-on Wi-Fi and Bluetooth background scanning (TW_SETTINGS).
TW_SETTINGS_SCAN_OFF=1
# Turn off forced PSS profiling, activity-start logging and network recommendations (TW_SETTINGS).
TW_SETTINGS_TRIM=1
# Enable the Android cached-apps freezer (cached_apps_freezer=enabled), so cached apps stop using CPU (TW_SETTINGS). Android may only read it after a reboot, and it may overlap with HyperOS app freezing.
TW_SETTINGS_FREEZER=1
# Extra settings as space-separated namespace:key=value (global, secure or system), no spaces in values. Example: "global:app_standby_enabled=0 system:pointer_speed=3"
TW_SETTINGS_CUSTOM=""
# Set every log.tag.* property that is at D (audio framework debug logging) to I.
TW_LOG_TAGS=1
# Turn off MIUI stability monitors (fd, thread, rss, slab, dmabuf, window, f2fs tracking) and metrics reporting. Leak-abort kills are left alone.
TW_PROPS_EXTRA=1
# Transparent hugepage enabled := madvise, and WALT sched_boost_on_input (TW_SCHED_BOOST_ON_INPUT).
TW_KERNEL_EXTRA=1
# Boost type applied on touch input (0 off, 1 full throttle). Used by TW_KERNEL_EXTRA.
TW_SCHED_BOOST_ON_INPUT=1
# tcp_slow_start_after_idle 0 and ip_forward 0. An active hotspot stops until tethering is switched off and on.
TW_NETWORK=1
# Stop the services in TW_STOP_SERVICES (restarted on revert).
TW_STOP_LOGGERS=1
# Looper stats off, hwui / SurfaceFlinger trace props, ROM logging props (only those the ROM already has).
TW_PROPS=1
# Battery-biased GPU / scheduler / idle tuning. Test before keeping.
TW_PERFORMANCE=1
# Less accounting and fewer crash dumps; less troubleshooting data.
TW_AGGRESSIVE_DIAG=1
# Device-dependent extras; disable if idle drain gets worse.
TW_EXPERIMENTAL=1
# Skia Vulkan renderer props. They only reach processes started after apply, and SurfaceFlinger keeps its backend until it restarts.
TW_VULKAN=1

# ---- Scheduler migration thresholds
# WALT sched_upmigrate / sched_downmigrate (percent): a task above the up threshold on a smaller core moves to a bigger one, and a task on a bigger core drops back below the down threshold. Stock here: 95 / 85. Lower values let heavy game threads reach the prime cores sooner and keep them there; they cost some heat and battery. The down value must not exceed the up value.
TW_SCHED_MIGRATE=1
TW_SCHED_UPMIGRATE=80
TW_SCHED_DOWNMIGRATE=65
# core_ctl min_cpus for the top cluster (TW_CPU_LATENCY).
TW_CORE_CTL_PRIME_MIN=1
# WALT input_boost_freq: one value per CPU 0-7, in kHz (TW_INPUT_BOOST).
TW_INPUT_BOOST_FREQ="1363200 0 0 0 0 0 1689600 0"
# WALT input_boost_ms (TW_INPUT_BOOST).
TW_INPUT_BOOST_MS=100
# Kernel printk_ratelimit.
TW_PRINTK_RATELIMIT=5
# vm.stat_interval in seconds.
TW_VM_STAT_INTERVAL=60
# vm.dirty_ratio in percent.
TW_VM_DIRTY_RATIO=14
# vm.dirty_expire_centisecs.
TW_VM_DIRTY_EXPIRE=2000
# vm.dirty_background_ratio in percent (TW_EXPERIMENTAL only).
TW_DIRTY_BG_RATIO=6
# cpufreq down_rate_limit_us (TW_PERFORMANCE only).
TW_DOWN_RATE_LIMIT_US=1000
# Services stopped by TW_STOP_LOGGERS.
TW_STOP_SERVICES="charger_logger"
# Services stopped by TW_AGGRESSIVE_DIAG.
TW_AGGRESSIVE_STOP_SERVICES="misight vendor.mi_misight"
