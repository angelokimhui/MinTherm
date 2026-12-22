<!-- v4.28: app-list mode removed; history sections below still mention it. -->
# Minimal Thermal Tweak

Reduces thermal throttling on Xiaomi / Snapdragon devices (developed on a Xiaomi 15, SM8750, HyperOS 4) and applies a set of
low-power kernel, I/O, VM, network and property tweaks. Everything is applied at runtime and undone by revert or reboot.

Only BCL zones are switched off (zones with a critical trip and low-voltage levels are never touched). Since v4.26 nothing is bind mounted and no ROM file is replaced, so a ROM update needs no rebuild; no daemon or HAL is stopped except the optional logger services below.

## Use
- Install in KernelSU / Magisk. Install copies files only; nothing is applied.
- **Action:** 1st press runs a dry-run scan and applies immediately. **Next press:** reverts.
- From a root shell:
  - `sh /data/adb/modules/minthermal/mtt.sh scan` (`scan -v` lists all zones)
  - `sh /data/adb/modules/minthermal/mtt.sh apply`
  - `sh /data/adb/modules/minthermal/mtt.sh revert`
  - `sh /data/adb/modules/minthermal/mtt.sh status` / `log [N]`
  - `sh /data/adb/modules/minthermal/mtt.sh call` (read-only: shows what the phone-call check sees; run it during a call and once without)
  - `sh /data/adb/modules/minthermal/mtt.sh screen 40` (read-only: for 40 s it watches `screen_state` while you switch the screen off and on with the power button, and says whether the value, inotify and Android agree; the result is also saved in `state/screentest.log`)
- Rebooting undoes everything. Press Action (revert) before removing the module.

## Settings
- Edit `/data/adb/minthermal/config.conf`. It is created at install and is never overwritten by updates or removal.
- `config.sh` in the module folder holds the shipped defaults and is replaced on update. It is read first, then
  `config.conf` on top, so options added by an update fall back to their default until you add them.
- Switches added by an update are appended to your `config.conf` (with their description and default value) at install or at the next apply; existing values are never changed.
- A `config.conf` with a syntax error is ignored (the scan and log say so).
- Every option in `config.sh` has a one-line description. After editing: press Action to revert, then Action again to apply.
- Boot-apply runs only after one manual apply. An empty `disable_auto` file in the module folder, or `AUTO_APPLY=0`, switches it off.

## What it changes
| What | How | Undone by |
|---|---|---|
| BCL zones (`BCL_ENABLE=1`) | `thermal_zoneN/mode` = disabled | revert or reboot |
| phone-call override (`CALL_MODE=1`) | `sconfig` = `CALL_SCONFIG` (5) while a call is active (`dumpsys telephony.registry`, every `CALL_POLL` s), screen on or off | revert or reboot |
| balance mode sync (built in, no switch: `balance_mode` 1/2/3 -> `sconfig` 6/6/1 (`BALANCE_MAP`), i.e. nolimits / nolimits / huanji; `inotifyd` events, 1 s polling if missing; runs independently of `WATCHDOG`) | `/sys/class/thermal/thermal_message/sconfig` | revert or reboot |
| screen-off override (`SCREEN_OFF_SCONFIG=1`) | `sconfig` = 1 (huanji) while `screen_state` is 0, any `balance_mode` | revert or reboot |
| thermal profile (`THERMAL_SCONFIG=6`, `THERMAL_SCONFIG_LOCK=1`) | `sconfig` written and chmod-locked; only used when the device has no `balance_mode` node | revert or reboot |
| per-app refresh rate (`REFRESH_OVERRIDE=1`, `REFRESH_POLL=15`) | sends `com.xiaomi.joyose.OVERRIDE_GAME_FRESHRATE` broadcast to `com.miui.powerkeeper` (same method as [Hyper120](https://github.com/Rohan-Reyes/Hyper120)) for apps in `/data/adb/minthermal/refresh_rates.conf` | revert (resets to 60Hz) or reboot |
| GPU throttling off, UFS clock gating off (`GPU_THROTTLING_OFF`, `UFS_CLKGATE_OFF`) | kgsl / ufshc sysfs nodes | revert or reboot |
| runtime tweaks (`TWEAKS`, see below) | sysfs / procfs writes, `resetprop` (never persisted), `ctl.stop` of logger services, Android settings (backed up) | revert or reboot (settings: revert) |
| its own state | `state/`, `mtt.log` in the module folder | uninstall |

Every changed value is saved under `state/` and written back on revert.

## Order of operations (`apply`)
BCL zones -> runtime tweaks -> extras (GPU, UFS, sconfig fallback) -> watchdog (if enabled) -> balance mode sync (with the call and screen-off overrides).
The watchdog (`WATCHDOG`, off by default; set `WATCHDOG=1` to enable) keeps the extras from being undone. It reacts at once when something writes one of the nodes the module set (inotify; user-space writes only) and writes back any that drifted. A timer check also runs, in case the kernel changed a node itself: it starts at `WATCH_INTERVAL`, doubles while nothing drifts up to `WATCH_MAX_INTERVAL`, and resets on any drift. While the screen is off (`screen_state` = 0) it is paused (no timer, events ignored) and it checks once when the screen comes back; `WATCH_SCREEN_OFF=1` keeps it running with the screen off. The other runtime tweaks are applied once.

## Balance-mode overrides
The built-in watcher decides `sconfig` from, in this order:
0. **Phone call** (`CALL_MODE=1`): a call is active, so `sconfig` = `CALL_SCONFIG` (default 5 = the phone profile). Beats everything below, even with the screen off (earpiece position).
1. **Screen off** (`/sys/class/thermal/thermal_message/screen_state` is 0, `SCREEN_OFF_SCONFIG`, default 1 = huanji; -1 turns it off). Wins over everything except a call.
2. **balance_mode map**: 1 -> 6, 2 -> 6, 3 -> 1 (`BALANCE_MAP`). Net default: sconfig 6 (nolimits) except during a call (5) and with the screen off (1).

When an override ends, `sconfig` goes back to the map value for the current `balance_mode`; for a `balance_mode` the map does not know, it goes back to the value it had before the override. Changing `balance_mode` or `sconfig` while an override is active changes nothing until the override ends.

**How it reacts:** `balance_mode`, `sconfig` and `screen_state` are watched with inotify (events); the call check runs every `CALL_POLL` seconds. A missing `screen_state` node skips the screen-off override; scan says so.

## Runtime tweaks
Each group has its own switch in `config.conf`. Nodes that do not exist on the device are skipped; scan lists exactly what
would change.

| Switch | Default | Effect |
|---|---|---|
| `TW_DEBUG_TOGGLES` | 1 | EDAC `log_ce` / `log_ue`, `bpf_trace_printk` event and `speed_touch_debug` off |
| `TW_IRQ_PRINTK` | 1 | `noirqdebug`=Y, `printk_ratelimit` (`TW_PRINTK_RATELIMIT`) |
| `TW_XIAOMI` | 1 | `migt` / `metis` package monitor, boost and link switches off |
| `TW_IO` | 1 | block queue: `add_random` 0, `iostats` 0, `rq_affinity`, `nomerges` |
| `TW_VM` | 1 | `stat_interval`, `dirty_ratio`, `dirty_expire_centisecs` (`TW_VM_*`) |
| `TW_CPU_LATENCY` | 1 | top-cluster `core_ctl/min_cpus` (`TW_CORE_CTL_PRIME_MIN`) |
| `TW_INPUT_BOOST` | 1 | WALT `input_boost_freq` / `input_boost_ms` (`TW_INPUT_BOOST_FREQ`, `TW_INPUT_BOOST_MS`) |
| `TW_NET_BBR` | 1 | `tcp_congestion_control` bbr, only if the kernel lists it |
| `TW_SETTINGS` | 1 | Android settings: background Wi-Fi/BLE scanning off (`TW_SETTINGS_SCAN_OFF`), `force_enable_pss_profiling`, `activity_starts_logging_enabled` and `network_recommendations_enabled` off (`TW_SETTINGS_TRIM`), `cached_apps_freezer` enabled (`TW_SETTINGS_FREEZER`), plus your own list (`TW_SETTINGS_CUSTOM`). Settings survive reboots, so originals are saved to `/data/adb/minthermal/settings.backup` before the first change and restored by revert, uninstall, or switching the group off and applying. |
| `TW_LOG_TAGS` | 1 | every `log.tag.*` property at `D` set to `I` |
| `TW_PROPS_EXTRA` | 1 | MIUI stability monitors (fd, thread, rss, slab, dmabuf, window, f2fs), damon, qseelogd, ART/metrics reporting off (only props the ROM has; leak-abort kills untouched) |
| `TW_KERNEL_EXTRA` | 1 | `transparent_hugepage/enabled` madvise, WALT `sched_boost_on_input` (`TW_SCHED_BOOST_ON_INPUT`) |
| `TW_NETWORK` | 1 | `tcp_slow_start_after_idle` 0, `ip_forward` 0 (an active hotspot stops until re-enabled) |
| `TW_STOP_LOGGERS` | 1 | stops `TW_STOP_SERVICES` (default `charger_logger`), started again on revert |
| `TW_PROPS` | 1 | looper stats off, hwui / SurfaceFlinger trace and debug properties, ROM logging properties (only those the ROM already has) |
| `TW_PERFORMANCE` | 1 | kgsl `force_*_on` 0, `rcu_expedited` 0, `down_rate_limit_us`, qcom_lpm idle states on, WALT asymcap and cpufreq boosts 0 (`sched_boost` is left to the system) |
| `TW_AGGRESSIVE_DIAG` | 1 | schedstats, f2fs iostat, OOM / ramdump / crash dump generation, vidc / mmrm debug masks, `misight` stopped |
| `TW_EXPERIMENTAL` | 1 | extra scheduler / preload / scout / log properties, `dirty_background_ratio` |
| `TW_VULKAN` | 1 | Skia Vulkan renderer properties |

Properties set at apply time reach only processes started afterwards. Properties are changed in memory only, so a reboot
restores them.
Property tweaks need `resetprop`; without it they are skipped. Settings-provider changes (`TW_SETTINGS`) survive reboots, so originals are saved to `/data/adb/minthermal/settings.backup` and restored on revert, uninstall, or when `TW_SETTINGS=0`.

## Per-app refresh rates (`REFRESH_OVERRIDE=1`)
Uses Xiaomi PowerKeeper's Joyose broadcast (`com.xiaomi.joyose.OVERRIDE_GAME_FRESHRATE` → `com.miui.powerkeeper`, based on [Hyper120](https://github.com/Rohan-Reyes/Hyper120)) so PowerKeeper stays enabled while listed apps get their target refresh rate.

Edit `/data/adb/minthermal/refresh_rates.conf` (created automatically at install/apply, never overwritten):
```
com.google.android.youtube 120
com.google.android.apps.maps 30
```
- One `<package_name> <hz>` pair per line (`1`–`240`). Blank lines and `#` comments are ignored.
- YouTube (`com.google.android.youtube 120`) is seeded by default.
- Entries are cached in memory and watched with native `inotify` (handles both direct writes and atomic saves), so editing `refresh_rates.conf` reloads and re-sends automatically with zero disk reads between edits.
- Re-sent from cache every `REFRESH_POLL` seconds (default `15`) while the screen is on (`0` = send on apply, file edit, or reload only).
- Manual reload if needed: `sh /data/adb/modules/minthermal/mtt.sh reload`.
- Revert sends `60` Hz for each previously applied package; PowerKeeper clears overrides on restart or reboot.

## Edited phone / hp-normal profiles (removed in v4.26)
The bind-mounted edited profiles (`PHONE_PROFILE`, `HPN_PROFILE`, `PHONE_TARGET_DIR`, `PHONE_RESTART*`) are gone. The generators and the last generated files are kept in `legacy/bindmount/` of the source package. `sconfig` 5, 1, 50, 6 and 19 now load the ROM's own stock profiles.

## Native service (`NATIVE_WATCHER=1`)
The balance_mode / sconfig logic (call and screen-off overrides), the call detection, the drift watchdog and the `call` / `screen` diagnostics run in a static arm64 binary, `bin/mttd`. It uses `inotify` directly, so there are no forks and no wakeups while nothing changes; the only timers are the call check (`CALL_POLL`) and the watchdog (`WATCH_INTERVAL`, backing off to `WATCH_MAX_INTERVAL`). `mtt.sh` only writes `state/mttd.conf`, starts and stops the service and records the original `sconfig` for revert.

If `bin/mttd` will not run, the log and the apply output say so and the balance_mode sync and the watchdog stay off (there is no shell fallback any more).

Source and notes for rebuilding: `src/main.go`, `src/README.md`, `src/build.sh`. The old shell implementation is kept for reference only in `legacy/watcher.sh.ref`.

## Changed in v4.7
Screen off now forces `sconfig` 5 (the phone / power-saving profile) by default (`SCREEN_OFF_SCONFIG=5`, was 27). An existing `config.conf` keeps its old value: edit that line to 5.

## Changed in v4.6
The watchdog is now driven by inotify events on its nodes (the timer is only a safety net) and is paused while the screen is off. New `WATCH_SCREEN_OFF` switch. New command `sh mtt.sh screen [seconds]` tests how `screen_state` follows the screen (see below). The performance cores of the phone profile are capped at 1555200 / 1555200 / 1363200 kHz (v4.5).

## Changed in v4.4
The shell watcher, app/call detection, diagnostics and watchdog were moved out of `mtt.sh` into `legacy/watcher.sh.ref` (reference only). The binary now also runs the watchdog and the `app` / `call` diagnostics. `WATCH_FULL_INTERVAL` is gone.

## Changed in v4.3
The native watcher caches the app list and reloads it on save or `mtt.sh reload` instead of re-reading it on every check.

## Changed in v4.2
Native watcher binary (`bin/mttd`, `NATIVE_WATCHER`). Everything else as v4.1.

## Changed in v4.1
Added the power-saving phone profile (bind mount, three files, `mi_thermald` restart), the phone-call override (`CALL_MODE`, `CALL_SCONFIG`, `CALL_POLL`, command `mtt.sh call`) and the `PHONE_*` switches. The balance_mode map, screen-off override and app override are unchanged.

## Changed in v4.0
Game-specific wording was renamed to app: `GAME_*` switches are now `APP_*`, `game_packages.list` is now `app_packages.list`, and the command is `mtt.sh app`. An existing `config.conf` and package list are migrated automatically at install or next apply.

App detection uses less CPU: one `grep` over `/proc/*/cmdline` replaces the per-process shell loop, node reads and the balance_mode lookup no longer fork, and the watcher skips its 1 s pause after its own app timer ticks.

## Changed in v3.9
Added the screen-off and app overrides above, the `app_packages.list` file, the `app` command, and the new `APP_*` / `SCREEN_OFF_SCONFIG` switches (appended to your `config.conf` at install or next apply). The balance_mode map and everything else are unchanged.

## Removed in v3.8
Everything that was off in the shipped defaults: stopping thermal daemons / HALs, edited mi_thermald profiles (bind mounts, `conf/`), perf HAL boost trim, thermal zones off, cooling-device reset, trip points, CPU/GPU max-frequency lock, WALT scheduler profile and prime-core limit, GPU no-nap / preemption / pwrlevel pin, deep-idle off, MGLRU, touch-boost off, preload and the apply notification. Use v3.7 or older for those.

## Not done on purpose
Hiding thermal zone files with chmod / chattr, disabling battery zones and trips, bind-mounting over the thermal HAL, dummy-binary respawn protection, empty logcat / logd / tombstoned stubs, MediaTek-specific parts.

## v4.8 - scheduler / perf HAL configs (yolo build)

Three ROM perf configs are edited (conf/perf/gen_perf.py, see MANIFEST) and bind mounted (sha256 checked against the stock hash; skipped if the ROM file differs). Then perf2-hal and miperf2 are restarted so they read them. If a restarted service does not stay up, everything is unmounted and restarted again (auto rollback).

| Switch | File | Effect |
|---|---|---|
| PERF_CPUSET_LOCK=1 | commonresourceconfigs.xml, miperf_contable.xml | cpuset nodes and top-app/background cpu.shares point to /dev/null: the HAL can no longer rewrite them on app launch |
| PERF_PRIME_BOOST_OFF=1 | perfboostsconfig.xml (sun) | removes prime min-freq and prime up/down-migrate boosts, sets prime lock_min_cores 0 |
| CPUSET_SPLIT=1 | CPUSET_FOREGROUND/BACKGROUND/SYSTEM_BACKGROUND, UCLAMP_* | foreground 0-5, background and system-background 1-4, uclamp caps |
| PERF_RESTART=1 | PERF_RESTART_PROCS | restart services after mounting |

Revert (or reboot) undoes everything. Unverified on device: /dev/null node paths in the HAL, camera with frozen shares, app launch speed. Existing config.conf gets the new keys appended; set SCREEN_OFF_SCONFIG=5 by hand.

## v4.14 - perf HAL mounts removed, error and check
The perf HAL config bind mounts (cpuset lock, prime boost removal) and the restarts of the perf services are gone; CPU split stays. New commands: `mttd error` (errors only, `-a` adds warnings) and `mttd check` (re-reads every change and lists what another daemon overrode).

## v4.16 - IRQ spread (optional)
`TW_IRQ_SPREAD=1` (default) moves the busiest interrupts (modem/glink, GPU hfi, touch, ...) from cpu0 onto cpus 1-5 while the screen is on and puts them back to their original masks when it turns off. Event based (screen_state), reverted by revert, checked by `mttd check`. List: `IRQ_SPREAD_LIST`.
`TW_SCHED_MIGRATE=1` (default, v4.19) lowers the WALT up/down migration thresholds (80/65 instead of 95/85) so heavy threads such as a game main thread reach and stay on the prime cores. More performance, slightly more heat/battery.
`HPN_PROFILE=1` (default, v4.20): sconfig 500 (hp-normal) no longer caps the CPU below 42 C (stages of 501 above that) and uses GPU level 1. Charging tables are the shipped ones.

## v4.26 - bind mounts removed
No bind mounts, no `mi_thermald` restart, no `conf/` in the module. The sconfig logic is unchanged (v4.25 defaults: call 5, screen off 1, power saving 1, balanced 50, performance 6, game list 19). Reboot after installing: it drops the mounts an older version made. Old `PHONE_*` / `HPN_PROFILE` lines in config.conf are ignored.
