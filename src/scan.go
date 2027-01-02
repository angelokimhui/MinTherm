package main

// "mttd scan": dry run, prints what apply would do and changes nothing.

import (
	"fmt"
	"os"
	"strings"
)

func cmdScan(verbose bool) {
	e := newEngine()
	initTweakPaths(e)
	g := func(a ...string) string { o, _ := sh(a[0], a[1:]...); return o }
	p("Minimal Thermal Tweak - SCAN (dry run, nothing is changed)")
	p("Device: %s | Android %s | kernel %s", g("getprop", "ro.product.device"), g("getprop", "ro.build.version.release"), g("uname", "-r"))
	if nsOK {
		p("Mounts: nsenter into init (global mounts)")
	} else {
		p("Mounts: none (mounts only visible in this shell)")
	}
	uc := "not found, shipped defaults in use"
	if exists(userConf) {
		uc = "found"
	}
	p("Settings: %s (%s)", userConf, uc)
	if confNote != "" {
		p("WARNING: %s", confNote)
	}
	p("")
	p("[1] BCL zones (patterns: %s; vbat levels always kept)", cf("BCL_PATTERNS"))
	switch {
	case !on("BCL_ENABLE"):
		p("  off in config")
	case !isDir(e.zones):
		p("  %s not found", e.zones)
	default:
		e.bclScan(verbose)
	}
	p("")
	p("")
	scanExtras(e)
	p("")
	p("[3] Runtime tweaks (kernel nodes, properties, services; undone by revert or reboot)")
	if !on("TWEAKS") {
		p("  off in config")
	} else {
		(&tw{e: e, dry: true}).groups()
	}
	scanIRQ()
	scanFullHz()
	scanTouchRate()
	scanPerfHal(e)
	p("")
	bm := ""
	switch {
	case !on("AUTO_APPLY"):
		bm = "off (AUTO_APPLY=0)"
	case exists(moddir + "/disable_auto"):
		bm = "off (disable_auto file present)"
	case exists(state + "/reviewed"):
		bm = "on (armed)"
	default:
		bm = "on (armed after first manual apply)"
	}
	wd := "off"
	if on("WATCHDOG") {
		wd = fmt.Sprintf("on (every %ss)", cf("WATCH_INTERVAL"))
	}
	p("Watchdog: %s | Boot apply: %s", wd, bm)
	p("Nothing was changed. To apply: press Action, or  su -c 'sh %s/mtt.sh apply'", moddir)
	touch(state + "/scanned")
}

func scanExtras(e *engine) {
	p("")
	p("[2] Extras")
	any := false
	for _, k := range []string{"GPU_THROTTLING_OFF", "GPU_IDLE_TIMER", "UFS_CLKGATE_OFF", "UFS_AUTO_HIBERN8_OFF", "THERMAL_SCONFIG_LOCK"} {
		if C[k] == "1" {
			p("  %s=1", k)
			any = true
		}
	}
	if C["GPU_IDLE_TIMER"] == "1" {
		p("    GPU idle_timer=%s ms (stock 80)", cf("GPU_IDLE_TIMER_MS"))
	}
	if C["UFS_AUTO_HIBERN8_OFF"] == "1" {
		p("    UFS auto_hibern8=0")
	}
	p("  THERMAL_SCONFIG=%s (used only when the device has no balance_mode node)", cf("THERMAL_SCONFIG"))
	if !any {
		p("  no GPU / UFS extras enabled")
	}
	if on("CPUSET_SPLIT") {
		u := func(k string) string {
			if C[k] == "" {
				return "untouched"
			}
			return C[k]
		}
		p("  CPU split: foreground cpus=%s, background cpus=%s, system-background cpus=%s, top-app untouched; uclamp.max background=%s%% foreground=%s%% (0 = untouched)",
			u("CPUSET_FOREGROUND"), u("CPUSET_BACKGROUND"), u("CPUSET_SYSTEM_BACKGROUND"), cf("UCLAMP_BACKGROUND_MAX"), cf("UCLAMP_FOREGROUND_MAX"))
	} else {
		p("  CPU split: off (CPUSET_SPLIT=0)")
	}
	if balOK() {
		p("  balance_mode sync (runs after apply): balance_mode %s", mapText(cf("BALANCE_MAP")))
		if atoi(cf("SCREEN_OFF_SCONFIG")) >= 0 {
			if exists(scrNode) {
				p("    screen off (screen_state=0) -> sconfig %s, any balance_mode", cf("SCREEN_OFF_SCONFIG"))
			} else {
				p("    screen off override: screen_state node not found, skipped")
			}
		} else {
			p("    screen off override: off (SCREEN_OFF_SCONFIG=-1)")
		}
		if on("CALL_MODE") {
			p("    phone call (telephony.registry off-hook, checked every %ss) -> sconfig %s, wins over every other override", cf("CALL_POLL"), cf("CALL_SCONFIG"))
		} else {
			p("    phone call override: off (CALL_MODE=0)")
		}
	} else {
		p("  balance_mode sync: balance_mode or sconfig node not found, skipped")
	}
	e.conflicts()
}

var _ = os.Exit
var _ = strings.Join
