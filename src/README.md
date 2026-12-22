# mttd - native service of Minimal Thermal Tweak

`main.go` is the source of `bin/mttd`. Rebuild with `sh src/build.sh` (Go 1.21+), then re-zip the module.
The old shell implementation of everything below is kept for reference in `legacy/watcher.sh.ref` (not run).

## What it does
| Part | Where in main.go | Old shell function |
|---|---|---|
| sconfig decision: call > screen off > app + usb > balance_mode map | `decide()` | `bal_decide` |
| write sconfig (chmod u+w, write, chmod 444 if locked), remember the value before an override | `sync()` | `bal_sync` |
| file-change events on balance_mode, sconfig, screen_state, usb_online | inotify setup and `select` loop in `main()` | `inotifyd` pipe in `cmd_balsync` |
| call state (`dumpsys telephony.registry`, mCallState=2) | `updateCall()` | `call_check`, `call_update` |
| top app (oom_score_adj 0, or dumpsys) | `topApp()` | `app_top_adj`, `app_top_dumpsys` |
| app list cache, reload on save or SIGHUP | `loadPkgs()`, `watchList()` | `app_list` |
| app timer only while armed | `armed()`, `appT` | `app_armed`, `bal_ticker` |
| drift watchdog on state/targets.list (inotify events + timer, paused while the screen is off) | `watchTick()`, `wdRun()`, `wdSync()`, `readEvents()` | `watch_nodes`, `cmd_watch` |
| diagnostics `mtt.sh app` / `call` / `screen` | `diagApp()`, `diagCall()`, `diagScreen()` | `cmd_app`, `cmd_call` |

## Contract with mtt.sh
- `mtt.sh` writes `state/mttd.conf` (key=value, see `write_mttd_conf`) and starts `bin/mttd state/mttd.conf`. With a second argument (`app` or `call`) it only prints a diagnosis and exits.
- The service writes `state/mttd.pid`, appends to `mtt.log`, and exits on SIGTERM/SIGINT or when `state/applied` or `state/mttd.pid` disappears.
- Revert is done by mtt.sh: it records the original sconfig in `state/freq.list` and the original file mode in `state/chmod.list` before starting the service, stops the service first, then restores both.
- The sconfig map (balance_mode -> sconfig) is `map=` in the conf, written by `write_mttd_conf`.
- Exit code 2 without a valid conf/arguments is how `native_ok` checks that the binary runs.

## When changing behaviour
Change `main.go`, keep this table and `legacy/watcher.sh.ref`'s porting map in step, rebuild, bump the module version.
