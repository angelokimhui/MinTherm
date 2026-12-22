# mttd - native binary of Minimal Thermal Tweak

`src/` holds the complete Go source for `bin/mttd` (pure stdlib, Go 1.24+). Rebuild with `sh src/build.sh` (static arm64 binary, `CGO_ENABLED=0`).
The old shell implementation is kept for reference only in `legacy/watcher.sh.ref` (not run).

## Source layout
| File | Responsibility |
|---|---|
| `main.go` | Event-driven daemon (`inotify`): `sconfig` decision (`decide()`: call > screen off > `BALANCE_MAP`), `sync()`, boot-safe `screenOff()`, `updateCall()`, drift watchdog (`watchTick()`, `wdRun()`, `wdSync()`), and `call` / `screen` diagnostics (`diagCall()`, `diagScreen()`). |
| `cli.go` | Unified CLI (`apply`, `revert`, `status`, `scan`, `run`, `boot`, `is-applied`, `log`, `error`, `check`, `call`, `screen`, `reload`, `seed`), `config.sh` + `config.conf` parsing and `syncConf()`, `lite` flavour handling, `mttd` symlink shortcuts, and ledger reverts. |
| `engine.go` | BCL thermal zone handling (`bclApply()`, `bclRevert()`, `bclScan()`, `tripsCheck()`), GPU throttling / UFS clock gating, `cpuset` split, `cpu.uclamp.max`, `0444` node locks, and conflict checks. |
| `tweaks.go` | 20 runtime tweak groups, `resetprop` handling, logger service stops, backed-up Android `settings` writes (`settings.backup`), and revert logic. |
| `irq.go` | Event-driven IRQ affinity spreading (`irqResolve()`, `irqApply()`, `irqFollow()`, `applyIRQ()`, `revertIRQ()`, `scanIRQ()`), following `screenOff()`. |
| `refresh.go` | Per-app refresh rate overrides via PowerKeeper broadcast (Hyper120 method), reading `/data/adb/minthermal/refresh_rates.conf` (`<package> <hz>`). |
| `scan.go` | Read-only dry-run preview (`cmdScan()`, `scanExtras()`). |
| `check.go` | Post-apply drift audit (`cmdCheck()`), comparing live state against saved ledgers. |
| `util.go` | Shared helpers (`okName()`, `splitLine()`). |

## Daemon contract
- `mttd apply` writes `state/mttd.conf` (key=value, see `writeMttdConf()` in `cli.go`) and starts `bin/mttd state/mttd.conf`.
- The daemon writes `state/mttd.pid`, appends to `mtt.log`, reloads `sync()` on `SIGHUP`, and exits on `SIGTERM`/`SIGINT` or when `state/applied` or `state/mttd.pid` disappears.
- Revert stops the daemon first, then restores BCL zones, `sconfig`, file modes (`chmod.list`), kernel nodes (`tweak.list`), properties (`props.list`), stopped services (`tw_services.list`), IRQs (`irq.list`), and Android settings (`settings.backup`).
- Target device / OS: **Xiaomi 15 (SM8750), HyperOS 4**.
