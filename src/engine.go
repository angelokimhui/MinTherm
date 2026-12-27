package main

// Engine steps run by the Action / apply flow (stage 1 of the native port): BCL zones, the CPU split and GPU / UFS extras,
// and the conflict check. They read engine.conf (written by mtt.sh) and use the same state files as the shell code:
//   zones.list  "zone dir|type|original mode"      tweak.list  "node|original value"      targets.list  "node|wanted value"
// Every line goes to stdout as "[LEVEL] text" and to the log as "time LEVEL text".

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type engine struct {
	sys, zones, cpuset, cpuctl string
	n                          int // nodes changed by freqSet
}

func say(lv, f string, a ...any) {
	msg := fmt.Sprintf(f, a...)
	fmt.Printf("[%s] %s\n", lv, msg)
	logl(lv, "%s", msg)
}

func nz(s string) string { return strings.Join(strings.Fields(s), " ") }

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func writable(p string) bool { return syscall.Access(p, 2) == nil }

func appendLine(p, line string) {
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644); err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
}

func listed(p, key string) bool {
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if i := strings.IndexByte(l, '|'); i > 0 && l[:i] == key {
			return true
		}
	}
	return false
}

func newEngine() *engine {
	return &engine{sys: conf.s("sys", "/sys"), zones: conf.s("zones", "/sys/class/thermal"),
		cpuset: conf.s("cpuset_root", "/dev/cpuset"), cpuctl: conf.s("cpuctl_root", "/dev/cpuctl")}
}

// lockNode records the current file mode in chmod.list (once) and sets 444, when LOCK_NODES=1 and the node is under sysfs or a cgroup root.
func (e *engine) lockNode(node string) {
	if conf.i("lock_nodes", 0) != 1 {
		return
	}
	ok := false
	for _, r := range []string{e.sys + "/", e.cpuset + "/", e.cpuctl + "/"} {
		if strings.HasPrefix(node, r) {
			ok = true
		}
	}
	if !ok {
		return
	}
	st, err := os.Stat(node)
	if err != nil {
		return
	}
	if !listed(state+"/chmod.list", node) {
		appendLine(state+"/chmod.list", fmt.Sprintf("%s|%o", node, st.Mode().Perm()))
	}
	os.Chmod(node, 0444)
}

// freqSet writes one node: the original value goes into tweak.list (once), the wanted one into targets.list (for the watchdog).
func (e *engine) freqSet(node, val string) bool {
	lbl := strings.TrimPrefix(node, e.sys+"/")
	if !writable(node) {
		say("WARN", "extras: not writable %s", lbl)
		return false
	}
	orig := readTrim(node)
	if orig == "" {
		say("WARN", "extras: cannot read current value of %s, left alone", lbl)
		return false
	}
	if strings.Contains(orig, "\n") {
		return false
	}
	target := state + "/targets.list"
	if nz(orig) == nz(val) {
		appendLine(target, node+"|"+val)
		e.lockNode(node)
		return true
	}
	if !listed(state+"/tweak.list", node) {
		appendLine(state+"/tweak.list", node+"|"+orig)
	}
	os.WriteFile(node, []byte(val+"\n"), 0644)
	if nz(readTrim(node)) == nz(val) {
		appendLine(target, node+"|"+val)
		e.lockNode(node)
		say("INFO", "extras: %s  %s -> %s", lbl, orig, val)
		e.n++
	} else {
		say("ERROR", "maxfreq: CLAMPED %s (wanted %s, effective %s - another limit holds it lower)", lbl, val, readTrim(node))
	}
	return true
}

func (e *engine) extras() {
	if conf.i("gpu_throttling_off", 0) == 1 {
		if p := e.sys + "/class/kgsl/kgsl-3d0/throttling"; exists(p) {
			e.freqSet(p, "0")
		}
	}
	if conf.i("ufs_clkgate_off", 0) == 1 {
		m, _ := filepath.Glob(e.sys + "/devices/platform/soc/*ufshc*/clkgate_enable")
		for _, p := range m {
			e.freqSet(p, "0")
		}
	}
	if conf.i("ufs_auto_hibern8_off", 0) == 1 {
		m, _ := filepath.Glob(e.sys + "/devices/platform/soc/*ufshc*/auto_hibern8")
		for _, p := range m {
			e.freqSet(p, "0")
		}
	}
	if conf.i("gpu_idle_timer", 0) == 1 {
		if n, err := strconv.Atoi(strings.TrimSpace(conf.s("gpu_idle_timer_ms", ""))); err == nil && n > 0 {
			if p := e.sys + "/class/kgsl/kgsl-3d0/idle_timer"; exists(p) {
				e.freqSet(p, strconv.Itoa(n))
			}
		}
	}
	if conf.i("cpuset_split", 0) == 1 && isDir(e.cpuset) {
		for _, g := range [][2]string{{"foreground", conf.s("cpuset_foreground", "")}, {"background", conf.s("cpuset_background", "")}, {"system-background", conf.s("cpuset_system_background", "")}} {
			v := g[1]
			if v == "" {
				continue
			}
			if strings.Trim(v, "0123456789,-") != "" {
				say("ERROR", "cpuset: %s: bad value '%s', skipped", g[0], v)
				continue
			}
			if p := e.cpuset + "/" + g[0] + "/cpus"; exists(p) {
				e.freqSet(p, v)
			}
		}
	}
	for _, g := range [][2]string{{"background", conf.s("uclamp_background_max", "")}, {"foreground", conf.s("uclamp_foreground_max", "")}} {
		n, err := strconv.Atoi(g[1])
		if err != nil || n <= 0 || n > 100 || strings.Trim(g[1], "0123456789") != "" {
			continue
		}
		if p := e.cpuctl + "/" + g[0] + "/cpu.uclamp.max"; exists(p) {
			e.freqSet(p, g[1]+".00")
		}
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
func isDir(p string) bool  { st, err := os.Stat(p); return err == nil && st.IsDir() }

// ---- BCL zones
func matchesAny(h string, pats []string) bool {
	for _, p := range pats {
		if p != "" && strings.Contains(h, p) {
			return true
		}
	}
	return false
}

// tripsCheck: 0 = has a critical trip, 1 = trips readable and none critical, 2 = no readable trip at all.
func tripsCheck(zone string) int {
	m, _ := filepath.Glob(zone + "/trip_point_*_type")
	seen := false
	for _, t := range m {
		b, err := os.ReadFile(t)
		if err != nil {
			continue
		}
		seen = true
		if strings.HasPrefix(strings.TrimSpace(string(b)), "critical") {
			return 0
		}
	}
	if seen {
		return 1
	}
	return 2
}

func (e *engine) bclApply() {
	if conf.i("bcl_enable", 0) != 1 {
		say("INFO", "BCL: off in config")
		return
	}
	if !isDir(e.zones) {
		say("WARN", "BCL: %s not found", e.zones)
		return
	}
	pats := strings.Fields(strings.ToLower(conf.s("bcl_patterns", "bcl ibat")))
	zs, _ := filepath.Glob(e.zones + "/thermal_zone*")
	any, n := false, 0
	for _, z := range zs {
		if !isDir(z) {
			continue
		}
		ty := readTrim(z + "/type")
		if ty == "" {
			continue
		}
		lt := strings.ToLower(ty)
		if !matchesAny(lt, pats) && !strings.Contains(lt, "vbat") {
			continue
		}
		any = true
		name := filepath.Base(z)
		switch {
		case strings.Contains(lt, "vbat"):
			say("INFO", "BCL: left %s (%s): low-voltage level kept", name, ty)
			continue
		case !writable(z + "/mode"):
			say("INFO", "BCL: left %s (%s): no writable mode file", name, ty)
			continue
		case readTrim(z+"/mode") == "disabled":
			say("INFO", "BCL: left %s (%s): already disabled", name, ty)
			continue
		}
		switch tripsCheck(z) {
		case 0:
			say("INFO", "BCL: left %s (%s): has a critical/shutdown trip - never touched", name, ty)
			continue
		case 2:
			say("INFO", "BCL: left %s (%s): trips unreadable, cannot prove no critical trip", name, ty)
			continue
		}
		orig := readTrim(z + "/mode")
		appendLine(state+"/zones.list", z+"|"+ty+"|"+orig)
		os.WriteFile(z+"/mode", []byte("disabled\n"), 0644)
		if readTrim(z+"/mode") == "disabled" {
			e.lockNode(z + "/mode")
			say("INFO", "BCL: disabled %s (%s)", name, ty)
			n++
		} else {
			say("ERROR", "BCL: FAILED to disable %s (%s)", name, ty)
		}
	}
	if !any {
		say("INFO", "BCL: no zone with type matching [%s] found on this device", strings.Join(pats, " "))
	}
}

func (e *engine) bclRevert() {
	b, err := os.ReadFile(state + "/zones.list")
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		p := strings.SplitN(l, "|", 3)
		if len(p) != 3 || p[0] == "" {
			continue
		}
		name := filepath.Base(p[0])
		mode := p[0] + "/mode"
		if !writable(mode) {
			say("WARN", "BCL: %s no longer writable, skipped", name)
			continue
		}
		os.Chmod(mode, 0644) // unlock first: apply chmod-locked it 444; revertChmod restores the saved mode later
		os.WriteFile(mode, []byte(p[2]+"\n"), 0644)
		if readTrim(mode) == p[2] {
			say("INFO", "BCL: restored %s (%s) -> %s", name, p[1], p[2])
		} else {
			say("ERROR", "BCL: FAILED to restore %s (%s)", name, p[1])
		}
	}
}

func (e *engine) conflicts() {
	xt := "/data/adb/modules/xkyyra_xtherm"
	if isDir(xt) && !exists(xt+"/disable") && !exists(xt+"/remove") {
		say("WARN", "the XTherm module is installed and enabled. It hides thermal zone files (chmod 000), replaces logcat/logd with empty files and can mount over thermal binaries. Disable it and reboot, or this module's zone steps and its logs will be wrong.")
	}
	zs, _ := filepath.Glob(e.zones + "/thermal_zone*")
	hid := 0
	for _, z := range zs {
		if isDir(z) && readTrim(z+"/type") == "" {
			hid++
		}
	}
	if hid > 0 {
		say("WARN", "%d thermal zone(s) have an unreadable type file (permissions changed by another tool?). Steps that match zones by type skip them.", hid)
	}
}

// bclScan prints the dry-run table for the BCL zones (plain lines, no levels).
func (e *engine) bclScan(verbose bool) {
	pats := strings.Fields(strings.ToLower(conf.s("bcl_patterns", "bcl ibat")))
	zs, _ := filepath.Glob(e.zones + "/thermal_zone*")
	shown, other := 0, 0
	for _, z := range zs {
		if !isDir(z) {
			continue
		}
		name, ty := filepath.Base(z), readTrim(z+"/type")
		lt := strings.ToLower(ty)
		if ty == "" || (!matchesAny(lt, pats) && !strings.Contains(lt, "vbat")) {
			other++
			if verbose {
				fmt.Printf("  %s  %s  (untouched)\n", name, ty)
			}
			continue
		}
		act, why := "WOULD DISABLE", ""
		switch {
		case strings.Contains(lt, "vbat"):
			act, why = "keep", "low-voltage level kept"
		case !writable(z + "/mode"):
			act, why = "skip", "no writable mode file"
		case readTrim(z+"/mode") == "disabled":
			act, why = "skip", "already disabled"
		default:
			switch tripsCheck(z) {
			case 0:
				act, why = "skip", "has a critical/shutdown trip - never touched"
			case 2:
				act, why = "skip", "trips unreadable, cannot prove no critical trip"
			}
		}
		if why != "" {
			why = " (" + why + ")"
		}
		fmt.Printf("  %s  %s  mode=%s  -> %s%s\n", name, ty, readTrim(z+"/mode"), act, why)
		shown++
	}
	if shown == 0 {
		fmt.Println("  no zone type matches - BCL step would do nothing on this device")
	}
	fmt.Printf("  %d other thermal zones: untouched (all trip points and critical trips stay as they are)\n", other)
}

// runEngine handles "mttd <engine.conf> engine <step>".
func runEngine(step string) int {
	e := newEngine()
	switch step {
	case "bcl-apply":
		e.bclApply()
	case "bcl-revert":
		e.bclRevert()
	case "extras":
		e.extras()
	case "bcl-scan":
		e.bclScan(false)
	case "bcl-scan-v":
		e.bclScan(true)
	case "conflicts":
		e.conflicts()
	default:
		return 2
	}
	return 0
}
