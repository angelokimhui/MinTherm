# Dev notes
- `sh release.sh vX.Y <outdir>` builds both zips (module is comment-stripped, no src/README).
- Go service: `sh src/build.sh` (Go >= 1.24) rebuilds bin/mttd. It is not committed: build it before running release.sh.
- Sandbox test: MTT_TEST=1 with MTT_SYS, MTT_PROCSYS, MTT_CPUCTL, MTT_CPUSET, MTT_PROC, MTT_BOOTID, MTT_CONF_DIR_TEST, MTT_SVCDIR, MTT_MTTD overrides.
- Full docs: README.md.
- Native engine (src/engine.go): `mttd <state/engine.conf> engine bcl-apply|bcl-revert|bcl-scan[-v]|extras|conflicts`. mtt.sh writes engine.conf (write_engine_conf) and calls it through eng(). Same state files as before (zones.list, tweak.list, targets.list). Stage 1 = BCL zones, GPU/UFS, CPU split, uclamp, conflict check. Next: thermal/perf mounts, tweak groups, ledger revert.
- Log lines carry a level: INFO / WARN / ERROR / FAIL; a failing apply step is logged and the rest goes on (step()).

## v4.12: shell is a stub
- `mtt.sh`, `service.sh`, `action.sh`, `uninstall.sh` only exec `bin/mttd <command>`; `customize.sh` calls `bin/mttd seed`. `loadconf.sh` is gone.
- CLI: `mttd apply [--boot] | revert | status | scan [-v] | run | boot | is-applied | log [N] | app | call | screen [sec] | reload | seed`.
  `run` = Action (scan, then apply at once; pressing it while applied reverts). `<conf> app|call|screen|engine` is the legacy service form (the daemon itself is still started that way).
- Source: cli.go (config.sh + config.conf parsing, seed/sync, apply/revert/status/boot, service start/stop, ledger revert), mounts.go (phone + perf bind mounts, restarts, rollback),
  tweaks.go (all tweak groups, props, settings backup, services, dry run), scan.go, engine.go (BCL, extras, locks), main.go (watcher).
- Test env overrides still work with MTT_TEST=1 (MTT_SYS, MTT_PROCSYS, MTT_CPUCTL, MTT_CPUSET, MTT_PROC, MTT_BOOTID, MTT_CONF_DIR_TEST, MTT_MODDIR, MTT_MTTD).
- Known change: the "cpu latency" tweak line no longer prints a negative node count (old shell counter bug).

## v4.13
- `linkShortcut` (cli.go): apply symlinks `mttd` into /data/adb/ksu/bin, /data/adb/ap/bin or /data/adb/magisk when they exist (test override MTT_LINKDIRS); revert removes them. Nothing under /system is touched.
- `mttd log -e [N]` shows only WARN/ERROR/FAIL; `status` shows the ERROR/FAIL count.

## v4.14
- Perf HAL bind mounts removed (PERF_CPUSET_LOCK / PERF_PRIME_BOOST_OFF and everything that restarted perf services): conf/perf, applyPerf/revertPerf, scan [2b]. CPU split stays.
- `mttd error [-a] [N]`: ERROR/FAIL lines (-a adds WARN). `mttd check`: re-reads zones, phone mounts, watchdog/tweak nodes (targets.list + expect.list), props, settings, stopped services, locks and reports what another daemon changed; exit 1 when something was overridden.
- New ledger state/expect.list: `node|val`, `prop:NAME|val`, `set:ns/key|val`.

## v4.15
- `walt/sched_boost` is no longer written (the system overrides it); asymcap_boost, per-policy boost and sched_boost_on_input are unchanged.

## v4.16
- irq.go: TW_IRQ_SPREAD (default on since v4.17) + IRQ_SPREAD_LIST (name@cpu, name#k@cpu, NUM@cpu). Screen on: each listed interrupt gets one cpu (a wide mask would still land on its first cpu on GICv3); screen off: original masks (state/irq.list). The daemon follows screen_state by inotify; apply sets the first layout, revert restores, `mttd check` verifies for the current screen state, scan shows the plan.
- tweaks.go gMigrate: TW_SCHED_MIGRATE (default on since v4.19) writes /proc/sys/walt sched_downmigrate then sched_upmigrate (kernel refuses up < down); TW_SCHED_UPMIGRATE=80 / TW_SCHED_DOWNMIGRATE=65 (stock 95/85). Lower values let heavy threads reach and stay on the prime cores sooner. revertTweaks retries failed restores once (ordering). APP_ON_BATTERY (default on): app mode also applies APP_SCONFIG on battery (appPower() in main.go); charging limits of the sconfig are untouched.
- conf/gen_hpn.py (v4.20): edited hp-normal (sconfig 500) files, CPU stages: smooth curve, no cap below 40 C (v4.22), GPU level 1, charging tables untouched; appended to conf/MANIFEST; gated by HPN_PROFILE (mounts.go hpnOff, scan.go). Rebuild: python3 conf/gen_hpn.py <stock /odm/etc copy> conf (after gen_phone.py, which rewrites MANIFEST).

## v4.18
- IRQ_SPREAD_LIST: dropped glink-native-2 and adc-sdam0 (ipcc/pmic_arb child irqs have no affinity of their own; served by ipcc_0), added msm_drm@1.

## v4.21
- ROM update (OS4.0.1.0 / CP2A.260605.016): stock thermal-phone.conf and thermal-hp-normal.conf changed, the other four are byte-identical. Regenerated with gen_phone.py then gen_hpn.py against the new /odm/etc copy; MANIFEST rewritten. No code change.

## v4.22
- gen_hpn.py: hp-normal CPU stages are now a fixed smooth curve (no cap below 40 C; every 2 C: cpu6 2841.6/2246.4/1958.4/1689.6/1401.6/1017.6 MHz, cpu0 2745.6/2227.2/1785.6/1363.2/1152/960 MHz; last stage 50 C) instead of the hp-mgame copy (which dropped cpu0 to 556 MHz at 46 C). GPU level 1, charging tables untouched. Only the three hp-normal confs and MANIFEST change; phone profile files unchanged. Gated by HPN_PROFILE as before.

## v4.23: lite flavour
- Marker file <moddir>/lite switches bin/mttd to the lite flavour (cli.go: lite, liteForce). Lite = the sconfig watcher only (balance_mode map, call, screen-off, app list); every TW_*, BCL, CPU split, watchdog, GPU/UFS, uclamp, PHONE_PROFILE / HPN_PROFILE / PHONE_RESTART is forced off, so no bind mount and no service restart. Config dir /data/adb/minthermal_lite; APP_LIST defaults to the full module list (/data/adb/minthermal/app_packages.list). apply refuses while the full module is enabled.
- Files: lite/ (config.sh, customize.sh, module.prop, README.md), release_lite.sh (`sh release_lite.sh vX.Y <outdir>` -> mintherm_lite_vX.Y.zip). release.sh excludes lite/ and release_lite.sh from the normal module.
- Full module behaviour unchanged (lite is false without the marker); bin/mttd rebuilt from this source (GOOS=linux GOARCH=arm64).

## v4.24
- APP_ON_BATTERY default is now 0 in config.sh (full) and lite/config.sh: app override only while usb_online=1. Existing config.conf files keep their own value (never overwritten). No code change; bin/mttd as in v4.23.

## v4.25: new sconfig logic
- BALANCE_MAP (new key, config.sh + lite/config.sh, validated in buildConf, default "1:6,2:50,3:1") replaces the hard-coded map. Defaults: call 5, screen off 1 (huanji), app list 19 (mgame), balance_mode 1/2/3 -> 6/50/1. APP_ON_BATTERY stays 0.
- Existing config.conf keeps its own SCREEN_OFF_SCONFIG / APP_SCONFIG (syncConf only appends BALANCE_MAP). cli.go mapText() builds the log/scan text from the map.
- hp-normal (500) edit from v4.20/v4.22 is no longer reached by the default map (balance 2 is now 50 = per-normal, stock limits identical to normal above 32 C). Retargeting the smooth curve onto per-normal is open.
- Sandbox (fake sysfs): 1/2/3 -> 6/50/1, screen off -> 1, back on -> 50, revert restores.

## v4.26: bind mounts removed (full module)
- mounts.go deleted (applyPhone/revertPhone/bindMount/restartOne/shaOf), conf/ moved to legacy/bindmount/ (generators, last generated files, MANIFEST; excluded from the module zip), PHONE_*/HPN_PROFILE keys dropped from config.sh, scan section [2] and check group "phone profile mounts" removed (scan sections renumbered). okName/splitLine moved to util.go. State names mounts.list/restart.list stay in resetState (cleans legacy files).
- Reason: every ROM update changed the stock hashes and needed a regeneration. The module now only touches runtime nodes and sconfig.
- An older version's mounts stay until reboot; customize.sh tells the user to reboot after installing.

## v4.27: screen-off false positive at boot
- screen_state reads 0 right after boot until the framework first writes it, so the watcher forced SCREEN_OFF_SCONFIG (1) with the screen on. main.go screenOff(): a 0 is trusted only after the node has shown another value since the service started, or when `dumpsys power` says Asleep/Dozing (asked at most every 30 s; unknown = screen on). A 30 s ticker re-evaluates while the node is untrusted and 0. decide(), armed() and the watchdog pause all use screenOff().
- Sandbox (fake sysfs + fake dumpsys): node 0 + Awake -> balance map (50); node 1->0 -> 1; node 0 + Asleep -> 1; node stuck 0 then Asleep -> 1 within 30 s.

## v4.28: app mode removed, defaults = author's config
- Removed: APP_MODE / APP_ON_BATTERY / APP_SCONFIG / APP_POLL / APP_DETECT / APP_LIST, app_packages.list (seedList, listHeader, appCount), top-app detection (topApp, loadPkgs, armed, appT timer, watchList inotify), `mttd app` / `mtt.sh app` (diagApp), scan app section, GAME_ -> APP_ migration in syncConf. SIGHUP / `mtt.sh reload` now only re-runs sync().
- Decision order is now: call (5) > screen off (SCREEN_OFF_SCONFIG, 1) > BALANCE_MAP. Default BALANCE_MAP "1:6,2:6,3:1" (code fallback in cli.go buildConf and main.go setGlobals too), so sconfig is 6 (nolimits) except call / screen off. Mode 3 stays 1 (huanji) as in the author's config; set 3:6 for nolimits everywhere.
- config.sh defaults = the author's config.conf: CPUSET_BACKGROUND 0-1, CPUSET_SYSTEM_BACKGROUND 0-2, UCLAMP_FOREGROUND_MAX 100 (was 1-4 / 1-4 / 0). Same for lite/config.sh (map only).
- Existing config.conf files keep stale APP_* keys; they are ignored. /data/adb/minthermal/app_packages.list is left on disk, unused.
- bin/mttd rebuilt (go vet clean).

## v5.06: runtime audit tweaks (SM8750 / HyperOS 4)
- Audited live runtime-only nodes against v5.05. No system, vendor, product, odm or boot partition changes; every addition goes through `tweak.list` / `targets.list` and is reverted on revert or reboot.
- `TW_XIAOMI` now also reaches `/proc/sys/migt/enable_pkg_monitor` (the ROM exposes migt there even without `/sys/module/migt`) and `/sys/module/mi_game/parameters/{enable_pkg_monitor,perf_mod,...}`. `perf_mod=1` and `enable_pkg_monitor=1` were live on the device.
- `TW_AGGRESSIVE_DIAG` also zeroes `/sys/module/binder/parameters/debug_mask` (was 7) and `/sys/module/msm_drm/parameters/debug_level` (was 3).
- `IRQ_SPREAD_LIST` adds `apps_rsc-drv-2@5`, `pci0_wlan_ce_7@4`, `dwc3@4` (accepted screen-on affinity moves and restore). `glink-native-2` rejected its affinity write (`EIO`) and `ufshcd` was reset back to `0-5` by the UFS driver seconds after apply, so both stay out.
- `TW_IO` gets `TW_IO_READ_AHEAD=1` / `TW_READ_AHEAD_KB=1024` for `sd*` and `dm-*` queues (stock 512; accepted on UFS and device-mapper nodes).
- Extras get `UFS_AUTO_HIBERN8_OFF=1` (`auto_hibern8` 5000 -> 0) and `GPU_IDLE_TIMER=1` / `GPU_IDLE_TIMER_MS=100` (kgsl `idle_timer` 80 -> 100); both revert via `freq.list` / `tweak.list`.
- `TW_VM` gets `TW_VM_DIRTY_WRITEBACK=1` / `TW_VM_DIRTY_WRITEBACK_CENTISECS=1000` (stock 500). `TW_KERNEL_EXTRA` gets `TW_TIMER_MIGRATION_OFF=1` (`timer_migration` 1 -> 0).
- `gMigrate` raises upmigrate first when the current upmigrate is below the requested downmigrate (vendor transient 35/10), avoiding a rejected down write followed by the vendor restore overwriting 80/65.
- All new switches default to 1 in `config.sh`; `syncConf` appends them to existing `config.conf` on apply. Existing `IRQ_SPREAD_LIST` values are kept by `syncConf`; update that line by hand (or use the refreshed default). Lite forces all new extras off (`liteForce`).

## v5.07: touch report rate
- `TW_TOUCH_RATE=1` / `TW_TOUCH_RATE_HZ=300` (added to the runtime tweaks, disabled by lite): calls the Xiaomi TouchFeature AIDL HAL `vendor.xiaomi.hw.touchfeature.ITouchFeature/default` with `setModeValue(0, 1011, hz)` (mode 1011 = `THP_HAL_REPORT_RATE`) and restores the previous rate on revert.
- `touchrate.go` uses the `service call` transaction codes (getModeCurValue = 1, setModeValue = 9). Values 135/240/300 are the normal/game/game_super rates from `/odm/firmware/dada_syna_thp_config_00.ini`; measured evdev intervals at 300 Hz are ~3.4 ms (135 Hz is ~7.4 ms).
- Xiaomi's dynamic report-rate mode (1085) can turn back on and make the HAL reset 1011 (typically 135/240 Hz); `getModeCurValue` for 1011 is unreliable once forced (it can return 1 or a near-target value), so it is not used to verify the rate. Apply records the current 1085 state, sets it to 0 and writes 1011; `mttd` reads only the reliable 1085 flag, turns it off if needed, and always writes 1011 to the target every 5 s while the screen is on (and immediately on screen-on events) via `touchRateEnforce()`. Revert restores the saved 1085 state and rate. If the HAL readback at apply is not a known rate, apply assumes stock 135 Hz for the restore value and still forces the target.
- State is saved in `state/touchrate.list` as `orig|target|origDynamic`; the daemon only watches when this file exists, resetState removes it, cmdStatus prints it, scan previews it, and check flags a known rate that differs from the target (a non-standard readback is not treated as drift).
- Original rate is read before writing; if the HAL is missing or returns an unexpected value, the step is skipped with a log line. `TWEAKS=0` disables it with the rest of the runtime tweaks.

## Perf HAL CPU max (PERF_MAX_FREQ, default 1)
- New `src/perfhal.go`: snapshots the stock Perf HAL configs (`/vendor/etc/perf/perfboostsconfig.xml`, `/vendor/etc/perf/thermalbreakboostconfig.xml`, `/odm/etc/thermalbreakboostconfig.xml`, plus `/odm/etc/perfboostsconfig.xml` or `/data/vendor/thermal/config/thermalbreakboostconfig.xml` if present), raises the sun CPU ceilings to the hardware maxima read from `cpu0`/`cpu6` `cpuinfo_max_freq` (little `0x40804000` -> 3533 MHz; prime `0x40804200` -> 4320 MHz; PerfBreak `cpu6:4089600/4204800` -> 4320000 kHz), writes patched copies to `state/perf/`, bind-mounts them in init's mount namespace (`nsenter -t 1 -m`) and restarts `perf2-hal-1-0`.
- State: `state/perf.list` (`target|src|sha256`), `state/perf_restart.list` (`svc|orig state`). Apply checks the service stays up; on failure unmounts everything and restarts stock. Revert unmounts, restarts the HAL and removes the copies; resetState also cleans `perf.list`/`perf_restart.list`/`state/perf`.
- `scan` section [4] previews the ceiling counts; `check` verifies mountpoints, hashes and that `perf2-hal` is running; `status` prints the mounted config count. Lite forces `PERF_MAX_FREQ=0` (no mounts/service restarts).
- Existing `config.conf` gets `PERF_MAX_FREQ=1` appended by `syncConf` on next apply, so it is on by default. Tests: `src/perfhal_test.go`.
