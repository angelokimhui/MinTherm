package main

// Command line mode (stage 2/3 of the native port): "mttd apply|revert|status|scan|run|boot|..." replaces mtt.sh.
// The legacy form "mttd <conf> [call|screen|engine <step>]" (the service itself) is unchanged.
// State files and log format are the same as the shell version used.

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	C                                   cfg // config keys as written in config.sh (upper case)
	moddir, confDir, userConf, confNote string
	procsys, cpufDir, kgsl              string
	bootIDFile                          string
	nsOK                                bool
	nZones, nTW, nTWX                   int
	lite                                bool // lite flavour: marker file <moddir>/lite
)

var cliCmds = map[string]bool{"apply": true, "revert": true, "status": true, "scan": true, "run": true, "boot": true, "is-applied": true,
	"log": true, "error": true, "check": true, "call": true, "screen": true, "reload": true, "seed": true}

func isCLI(s string) bool { return cliCmds[s] }

func lvlOf(m string) string {
	has := func(l ...string) bool {
		for _, x := range l {
			if strings.Contains(m, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("ROLLING BACK", "did not stay up", "did not come back", "exited right after start"):
		return "FAIL"
	case has("not writable", "CLAMPED", "failed", "FAILED", "refused", "bad value", "step returned", "not available: step"):
		return "ERROR"
	case has("missing", "not found", "WARNING", "nothing mounted", "left alone", "Already", "not running"):
		return "WARN"
	}
	return "INFO"
}

// out prints "[LEVEL] msg" and logs it; the level comes from the text.
func out(f string, a ...any)  { m := fmt.Sprintf(f, a...); say(lvlOf(m), "%s", m) }
func note(f string, a ...any) { logl(lvlOf(fmt.Sprintf(f, a...)), f, a...) }
func p(f string, a ...any)    { fmt.Printf(f+"\n", a...) }

// ---- config (config.sh + user config.conf, shell syntax KEY=value / KEY="value") ----

var kvRe = regexp.MustCompile(`^([A-Z][A-Z0-9_]*)=(.*)$`)

func unq(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// parseShell reads KEY=value lines; ok=false when a line is neither comment, blank nor assignment (the shell would choke on it).
func parseShell(path string) (cfg, bool) {
	c := cfg{}
	b, err := os.ReadFile(path)
	if err != nil {
		return c, false
	}
	ok := true
	for _, l := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(l)
		if t == "" || t[0] == '#' {
			continue
		}
		m := kvRe.FindStringSubmatch(t)
		if m == nil {
			ok = false
			continue
		}
		if strings.Count(m[2], `"`)%2 == 1 {
			ok = false
			continue
		}
		c[m[1]] = unq(m[2])
	}
	return c, ok
}

func loadConfig() {
	C, _ = parseShell(filepath.Join(moddir, "config.sh"))
	confNote = ""
	if exists(userConf) {
		u, ok := parseShell(userConf)
		if ok {
			for k, v := range u {
				C[k] = v
			}
		} else {
			confNote = "syntax error in " + userConf + " - ignored, shipped defaults in use"
		}
	}
	if lite {
		liteForce()
	}
	buildConf()
}

// liteForce: the lite flavour only keeps the sconfig logic (balance_mode map, call and screen-off overrides). No service restarts,
// no tweaks. Whatever a settings file says, every other feature stays off.
func liteForce() {
	for k := range C {
		if strings.HasPrefix(k, "TW_") {
			C[k] = "0"
		}
	}
	for _, k := range []string{"TWEAKS", "BCL_ENABLE", "CPUSET_SPLIT", "WATCHDOG", "GPU_THROTTLING_OFF", "UFS_CLKGATE_OFF", "GPU_IDLE_TIMER", "UFS_AUTO_HIBERN8_OFF", "LOCK_NODES", "UCLAMP_BACKGROUND_MAX", "UCLAMP_FOREGROUND_MAX", "FULL_120HZ", "PERF_MAX_FREQ"} {
		C[k] = "0"
	}
}

func isNum(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil && s != "" && strings.Trim(s, "0123456789") == ""
}

// buildConf turns the config into the lower-case keys the engine and the service use, with the same sanity rules as the old shell.
func buildConf() {
	g := func(k, d string) string {
		if v, ok := C[k]; ok {
			return v
		}
		return d
	}
	if g("WATCH_SCREEN_OFF", "0") != "1" {
		C["WATCH_SCREEN_OFF"] = "0"
	}
	if v := g("WATCH_INTERVAL", ""); !isNum(v) || v == "0" {
		C["WATCH_INTERVAL"] = "10"
	}
	if v := g("WATCH_MAX_INTERVAL", ""); !isNum(v) || v == "0" {
		C["WATCH_MAX_INTERVAL"] = C["WATCH_INTERVAL"]
	}
	if atoi(C["WATCH_MAX_INTERVAL"]) < atoi(C["WATCH_INTERVAL"]) {
		C["WATCH_MAX_INTERVAL"] = C["WATCH_INTERVAL"]
	}
	if v := g("CALL_POLL", ""); !isNum(v) || v == "0" {
		C["CALL_POLL"] = "10"
	}
	if !isNum(g("CALL_SCONFIG", "")) {
		C["CALL_MODE"], C["CALL_SCONFIG"] = "0", "5"
	}
	if v := g("SCREEN_OFF_SCONFIG", "-1"); v != "-1" && !isNum(v) {
		C["SCREEN_OFF_SCONFIG"] = "-1"
	}
	C["BCL_PATTERNS"] = strings.ToLower(g("BCL_PATTERNS", ""))
	conf = cfg{}
	sys := "/sys"
	if os.Getenv("MTT_TEST") == "1" && os.Getenv("MTT_SYS") != "" {
		sys = os.Getenv("MTT_SYS")
	}
	set := func(k, v string) { conf[k] = v }
	set("state", moddir+"/state")
	set("log", moddir+"/mtt.log")
	set("sys", sys)
	set("zones", sys+"/class/thermal")
	set("cpuset_root", cpusetRoot)
	set("cpuctl_root", cpuctlRoot)
	tm := sys + "/class/thermal/thermal_message"
	set("bal_node", tm+"/balance_mode")
	set("sc_node", tm+"/sconfig")
	set("scr_node", tm+"/screen_state")
	set("usb_node", tm+"/usb_online")
	set("procfs", procfsRoot)
	bm := g("BALANCE_MAP", "")
	okMap := bm != ""
	for _, kv := range strings.Split(bm, ",") {
		if p := strings.SplitN(kv, ":", 2); len(p) != 2 || !isNum(p[0]) || !isNum(p[1]) {
			okMap = false
		}
	}
	if !okMap {
		bm = "1:6,2:6,3:1"
	}
	C["BALANCE_MAP"] = bm
	set("map", bm)
	for k, v := range map[string]string{"lock_nodes": "LOCK_NODES", "bcl_enable": "BCL_ENABLE", "bcl_patterns": "BCL_PATTERNS",
		"gpu_throttling_off": "GPU_THROTTLING_OFF", "gpu_idle_timer": "GPU_IDLE_TIMER", "gpu_idle_timer_ms": "GPU_IDLE_TIMER_MS",
		"ufs_clkgate_off": "UFS_CLKGATE_OFF", "ufs_auto_hibern8_off": "UFS_AUTO_HIBERN8_OFF", "cpuset_split": "CPUSET_SPLIT",
		"cpuset_foreground": "CPUSET_FOREGROUND", "cpuset_background": "CPUSET_BACKGROUND", "cpuset_system_background": "CPUSET_SYSTEM_BACKGROUND",
		"uclamp_background_max": "UCLAMP_BACKGROUND_MAX", "uclamp_foreground_max": "UCLAMP_FOREGROUND_MAX",
		"call_mode": "CALL_MODE", "call_sconfig": "CALL_SCONFIG", "call_poll": "CALL_POLL", "screen_off_sconfig": "SCREEN_OFF_SCONFIG",
		"full_hz_interval": "FULL_120HZ_INTERVAL", "irq_spread": "TW_IRQ_SPREAD", "irq_list": "IRQ_SPREAD_LIST",
		"watchdog": "WATCHDOG", "watch_screen_off": "WATCH_SCREEN_OFF", "watch_interval": "WATCH_INTERVAL", "watch_max_interval": "WATCH_MAX_INTERVAL"} {
		set(k, C[v])
	}
	if C["THERMAL_SCONFIG_LOCK"] == "1" {
		set("lock", "1")
	} else {
		set("lock", "0")
	}
	tr := "0"
	if on("TWEAKS") && on("TW_TOUCH_RATE") && touchReportRates[atoi(C["TW_TOUCH_RATE_HZ"])] {
		tr = C["TW_TOUCH_RATE_HZ"]
	}
	set("touch_rate_hz", tr)
	setGlobals()
}

func atoi(s string) int  { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
func cf(k string) string { return C[k] }
func on(k string) bool   { return C[k] == "1" }

var cpusetRoot, cpuctlRoot, procfsRoot = "/dev/cpuset", "/dev/cpuctl", "/proc"

func initPaths() {
	exe, _ := os.Executable()
	moddir = filepath.Dir(filepath.Dir(exe))
	confDir = "/data/adb/minthermal"
	lite = exists(moddir + "/lite")
	if lite {
		confDir = "/data/adb/minthermal_lite"
	}
	procsys = "/proc/sys"
	bootIDFile = "/proc/sys/kernel/random/boot_id"
	if os.Getenv("MTT_TEST") == "1" {
		ev := func(k string, d *string) {
			if v := os.Getenv(k); v != "" {
				*d = v
			}
		}
		ev("MTT_MODDIR", &moddir)
		ev("MTT_CONF_DIR_TEST", &confDir)
		ev("MTT_PROCSYS", &procsys)
		ev("MTT_CPUCTL", &cpuctlRoot)
		ev("MTT_CPUSET", &cpusetRoot)
		ev("MTT_PROC", &procfsRoot)
		ev("MTT_BOOTID", &bootIDFile)
	}
	if os.Getenv("MTT_TEST") == "1" && os.Getenv("MTT_MODDIR") != "" {
		lite = exists(moddir + "/lite")
		if lite && os.Getenv("MTT_CONF_DIR_TEST") == "" {
			confDir = "/data/adb/minthermal_lite"
		}
	}
	userConf = confDir + "/config.conf"
	state = moddir + "/state"
	logPath = moddir + "/mtt.log"
	os.MkdirAll(state, 0755)
}

// ---- small system helpers ----

func sh(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Stdin = nil
	b, err := c.Output()
	return strings.TrimRight(string(b), "\n"), err
}
func has(name string) bool { _, err := exec.LookPath(name); return err == nil }

func inInit(name string, args ...string) error {
	if nsOK {
		args = append([]string{"-t", "1", "-m", "--", name}, args...)
		name = "nsenter"
	}
	return exec.Command(name, args...).Run()
}
func nsInit() {
	nsOK = has("nsenter") && exec.Command("nsenter", "-t", "1", "-m", "--", "true").Run() == nil
}

func svcState(n string) string { s, _ := sh("getprop", "init.svc."+n); return s }
func svcStop(n string) {
	if exec.Command("setprop", "ctl.stop", n).Run() != nil {
		exec.Command("stop", n).Run()
	}
}
func svcStart(n string) {
	if exec.Command("setprop", "ctl.start", n).Run() != nil {
		exec.Command("start", n).Run()
	}
}
func waitState(n, want string, tries int) bool {
	for i := 0; i < tries; i++ {
		if svcState(n) == want {
			return true
		}
		time.Sleep(time.Second)
	}
	return svcState(n) == want
}

func nlines(p string) int {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "\n")
}
func lines(p string) []string {
	b, _ := os.ReadFile(p)
	var r []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			r = append(r, l)
		}
	}
	return r
}
func ensure(p string) {
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
		f.Close()
	}
}
func touch(p string) { os.WriteFile(p, nil, 0644) }

func bootID() string {
	if b := readFirst(bootIDFile); b != "" {
		return b
	}
	return "unknown"
}
func readFirst(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
}
func isApplied() bool {
	a := readFirst(state + "/applied")
	return exists(state+"/applied") && a == bootID()
}

func resetState() {
	if exists(state + "/perf.list") {
		unmountPerfHal()
	}
	for _, f := range []string{"applied", "zones.list", "freq.list", "watch.pid", "balsync.pid", "chmod.list", "bal_prev", "bal.kick", "incall",
		"mttd.pid", "mttd.conf", "mounts.list", "restart.list", "mask.cand", "tweak.list", "props.list",
		"tw_services.list", "targets.list", "engine.conf", "links.list", "expect.list", "irq.list", "fullhz.list", "touchrate.list",
		"perf.list", "perf_restart.list"} {
		os.Remove(state + "/" + f)
	}
	os.RemoveAll(state + "/mask")
	os.RemoveAll(state + "/perf")
}

func rotateLog() {
	if st, err := os.Stat(logPath); err == nil && st.Size() > 200000 {
		l := lines(logPath)
		if len(l) > 300 {
			l = l[len(l)-300:]
		}
		os.WriteFile(logPath, []byte(strings.Join(l, "\n")+"\n"), 0644)
	}
}

// step runs one stage; a panic in it is reported and the next stage still runs.
func step(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			out("%s: step returned an error (%v), continuing with the rest", name, r)
		}
	}()
	fn()
}

// ---- config file seeding / syncing ----

func seedConf() {
	if exists(userConf) {
		return
	}
	os.MkdirAll(confDir, 0755)
	if b, err := os.ReadFile(moddir + "/config.sh"); err == nil {
		os.WriteFile(userConf, b, 0600)
	}
}

// syncConf appends keys that exist in the shipped config.sh but not in the user's file (with their comment block); returns the key names.
func syncConf() []string {
	b, err := os.ReadFile(userConf)
	if err != nil {
		return nil
	}
	u := string(b)
	have := map[string]bool{}
	for _, l := range strings.Split(u, "\n") {
		if m := kvRe.FindStringSubmatch(l); m != nil {
			have[m[1]] = true
		}
	}
	sb, err := os.ReadFile(moddir + "/config.sh")
	if err != nil {
		return nil
	}
	var add, keys []string
	buf := ""
	for _, l := range strings.Split(string(sb), "\n") {
		switch {
		case strings.HasPrefix(l, "# ----"):
			buf = ""
		case strings.HasPrefix(l, "#"):
			buf += l + "\n"
		default:
			if m := kvRe.FindStringSubmatch(l); m != nil {
				if !have[m[1]] {
					add = append(add, buf+l)
					keys = append(keys, m[1])
				}
			}
			buf = ""
		}
	}
	if len(add) > 0 {
		if !strings.HasSuffix(u, "\n") {
			u += "\n"
		}
		u += strings.Join(add, "\n") + "\n"
	}
	if u != string(b) {
		os.WriteFile(userConf, []byte(u), 0600)
	}
	return keys
}

// ---- dispatcher ----

func cli(args []string) int {
	initPaths()
	loadConfig()
	cmd := args[0]
	arg := ""
	if len(args) > 1 {
		arg = args[1]
	}
	switch cmd {
	case "seed": // install time: create / extend the settings file
		if exists(userConf) {
			p("- Keeping your settings: %s", userConf)
			if k := syncConf(); len(k) > 0 {
				p("- Added new switches: %s", strings.Join(k, " "))
			}
		} else {
			seedConf()
			if exists(userConf) {
				p("- Settings file created: %s", userConf)
			} else {
				p("- Could not create %s; shipped defaults are used.", userConf)
			}
		}
		return 0
	case "log":
		n := 40
		onlyErr := arg == "-e"
		if len(args) > 2 && onlyErr {
			arg = args[2]
		}
		if v := atoi(arg); v > 0 {
			n = v
		}
		l := lines(logPath)
		if onlyErr {
			var f []string
			for _, x := range l {
				if strings.Contains(x, " WARN ") || strings.Contains(x, " ERROR ") || strings.Contains(x, " FAIL ") {
					f = append(f, x)
				}
			}
			l = f
		}
		if len(l) > n {
			l = l[len(l)-n:]
		}
		for _, x := range l {
			fmt.Println(x)
		}
	case "error":
		n := 50
		all := arg == "-a"
		if all && len(args) > 2 {
			arg = args[2]
		}
		if v := atoi(arg); v > 0 {
			n = v
		}
		var f []string
		for _, x := range lines(logPath) {
			if strings.Contains(x, " ERROR ") || strings.Contains(x, " FAIL ") || (all && strings.Contains(x, " WARN ")) {
				f = append(f, x)
			}
		}
		if len(f) == 0 {
			p("No errors in the log.")
		}
		if len(f) > n {
			f = f[len(f)-n:]
		}
		for _, x := range f {
			fmt.Println(x)
		}
	case "check":
		needRoot()
		nsInit()
		if cmdCheck() > 0 {
			return 1
		}
	case "is-applied":
		if isApplied() {
			return 0
		}
		return 1
	case "status":
		cmdStatus()
	case "scan":
		needAndroid()
		nsInit()
		cmdScan(arg == "-v")
	case "apply":
		needRoot()
		needAndroid()
		cmdApply(arg == "--boot")
	case "revert":
		needRoot()
		needAndroid()
		cmdRevert()
	case "run": // the Action button: test, then apply immediately; pressing it again reverts
		needRoot()
		needAndroid()
		nsInit()
		if isApplied() {
			cmdRevert()
			p("\n>> Reverted. Press Action again to re-apply.")
			return 0
		}
		cmdScan(false)
		p("\n>> Applying now.\n")
		cmdApply(false)
	case "boot":
		return cmdBoot()
	case "reload":
		needRoot()
		if !mttdAlive() {
			p("The native service is not running.")
		} else if syscall.Kill(atoi(readFirst(state+"/mttd.pid")), syscall.SIGHUP) == nil {
			p("Reload requested.")
		} else {
			p("Could not signal the service.")
		}
	case "call", "screen":
		needRoot()
		switch cmd {
		case "call":
			diagCall()
		default:
			secs := 40
			if n := atoi(arg); n > 0 && n <= 600 {
				secs = n
			}
			diagScreen(secs)
		}
	}
	return 0
}

func needRoot() {
	if os.Geteuid() != 0 {
		p("mtt: must run as root (su)")
		os.Exit(1)
	}
}
func needAndroid() {
	if !has("getprop") {
		p("mtt: getprop not found - not an Android shell?")
		os.Exit(1)
	}
}

func cmdBoot() int {
	if exists(moddir + "/disable_auto") {
		return 0
	}
	if !on("AUTO_APPLY") {
		return 0
	}
	for i := 0; i < 180; i++ {
		if v, _ := sh("getprop", "sys.boot_completed"); v == "1" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	d := 30
	if v, ok := C["BOOT_DELAY"]; ok && isNum(v) {
		d = atoi(v)
	}
	time.Sleep(time.Duration(d) * time.Second)
	needRoot()
	cmdApply(true)
	return 0
}

func cmdApply(boot bool) {
	nsInit()
	rotateLog()
	seedConf()
	if k := syncConf(); len(k) > 0 {
		out("settings: added new switches to %s: %s", userConf, strings.Join(k, " "))
		loadConfig()
	}
	if lite {
		full := "/data/adb/modules/minthermal"
		if isDir(full) && !exists(full+"/disable") && !exists(full+"/remove") {
			out("refused: the full Minimal Thermal Tweak module is enabled; both would mount the same profiles and write sconfig. Disable one of them and reboot.")
			return
		}
	}
	if isApplied() {
		out("Already applied this boot. Run revert first to change anything.")
		return
	}
	if boot {
		if !on("AUTO_APPLY") {
			note("boot: AUTO_APPLY is off, nothing done")
			return
		}
		if exists(moddir + "/disable_auto") {
			note("boot: disable_auto present, nothing done")
			return
		}
		if !exists(state + "/reviewed") {
			note("boot: skipped - apply manually once first")
			return
		}
	}
	stopNative()
	resetState()
	os.WriteFile(state+"/applied", []byte(bootID()+"\n"), 0644)
	how := "manual"
	if boot {
		how = "boot"
	}
	id := bootID()
	if len(id) > 8 {
		id = id[:8]
	}
	out("Applying (boot id %s, %s)", id, how)
	e := newEngine()
	e.conflicts()
	if confNote != "" {
		out("WARNING: %s", confNote)
	}
	nZones, nTW, nTWX = 0, 0, 0
	step("BCL zones", func() { e.bclApply(); nZones = nlines(state + "/zones.list") })
	step("tweaks", func() { applyTweaks(e) })
	step("irq spread", applyIRQ)
	step("120Hz", applyFullHz)
	step("touch rate", applyTouchRate)
	step("misc", func() { applyMisc(e) })
	step("perf HAL max", func() { applyPerfHal(e) })
	step("native service", startNative)
	if !lite {
		step("shortcut", linkShortcut)
	}
	if !boot {
		touch(state + "/reviewed")
		touch(state + "/scanned")
	}
	if lite {
		out("Done (lite): only the sconfig follow is active; nothing is mounted and nothing else is changed.")
		out("Undo any time: press Action again, or  su -c 'sh %s/mtt.sh revert'", moddir)
		return
	}
	out("Done: BCL zones disabled=%d | extras set=%d | other tweaks=%d", nZones, nTW, nTWX)
	out("Undo any time: press Action again, or  su -c 'sh %s/mtt.sh revert'", moddir)
}

func cmdRevert() {
	nsInit()
	if !exists(state + "/applied") {
		revertSettings()
		out("Nothing applied.")
		return
	}
	if !isApplied() {
		out("State is from an earlier boot - the reboot already undid everything. Clearing it.")
		revertSettings()
		resetState()
		return
	}
	out("Reverting")
	e := newEngine()
	stopNative()
	if !lite {
		step("shortcut", unlinkShortcut)
	}
	if nlines(state+"/zones.list") > 0 {
		step("BCL revert", e.bclRevert)
	}
	step("nodes", revertFreq)
	step("chmod", revertChmod)
	step("tweaks", revertTweaks)
	step("irq spread", revertIRQ)
	step("120Hz", revertFullHz)
	step("touch rate", revertTouchRate)
	step("perf HAL max", revertPerfHal)
	step("settings", revertSettings)
	resetState()
	out("Reverted. BCL zones, kernel nodes, properties, settings and the thermal profile are back to their original state.")
}

func cmdStatus() {
	if isApplied() {
		p("APPLIED (this boot)")
		if exists(state + "/zones.list") {
			var t []string
			for _, l := range lines(state + "/zones.list") {
				if f := strings.Split(l, "|"); len(f) > 1 {
					t = append(t, f[1])
				}
			}
			p("  BCL zones: %s ", strings.Join(t, " "))
		}
		if n := nlines(state + "/freq.list"); n > 0 {
			p("  nodes    : %d node(s) changed (sconfig)", n)
		}
		if n := nlines(state + "/tweak.list"); n > 0 {
			p("  tweaks   : %d node(s), %d prop(s), %d service(s)", n, nlines(state+"/props.list"), nlines(state+"/tw_services.list"))
		}
		if exists(state + "/fullhz.list") {
			p("  120Hz    : whole screen")
		}
		if orig, target, _, ok := touchRateState(); ok {
			p("  touch    : report rate %d Hz (was %d Hz)", target, orig)
		}
		if n := nlines(state + "/perf.list"); n > 0 {
			p("  perf HAL : %d config(s) bind mounted (CPU max raised)", n)
		}
	} else {
		p("NOT applied (this boot)")
	}
	if n := nlines(confDir + "/settings.backup"); n > 0 {
		p("settings backup: %d value(s) saved, restored by revert or uninstall (settings survive reboots)", n)
	}
	if mttdAlive() {
		p("  service  : mttd running (pid %s)", readFirst(state+"/mttd.pid"))
	} else {
		p("  service  : mttd not running")
	}
	if balOK() {
		g := func(n string) string {
			if v := rdv(n); v != "" {
				return v
			}
			return "n/a"
		}
		p("  nodes    : balance_mode=%s sconfig=%s usb_online=%s screen_state=%s", g(balNode), g(scNode), g(usbNode), g(scrNode))
	}
	ne := 0
	for _, x := range lines(logPath) {
		if strings.Contains(x, " ERROR ") || strings.Contains(x, " FAIL ") {
			ne++
		}
	}
	p("  errors   : %d ERROR/FAIL line(s) in the log (mttd log -e shows warnings and errors)", ne)
	p("--- last log lines ---")
	l := lines(logPath)
	if len(l) > 8 {
		l = l[len(l)-8:]
	}
	for _, x := range l {
		p("%s", x)
	}
}

// ---- the service (mttd) ----

func balOK() bool { return exists(balNode) && exists(scNode) }
func mttdAlive() bool {
	pid := readFirst(state + "/mttd.pid")
	if pid == "" {
		return false
	}
	b, err := os.ReadFile("/proc/" + pid + "/cmdline")
	return err == nil && strings.Contains(string(b), "mttd")
}

func writeMttdConf() {
	var b strings.Builder
	for _, k := range []string{"state", "log", "bal_node", "sc_node", "scr_node", "usb_node", "procfs", "map", "call_mode", "call_sconfig", "call_poll",
		"screen_off_sconfig", "lock", "watchdog", "watch_screen_off", "watch_interval", "watch_max_interval", "irq_spread", "irq_list",
		"full_hz_mode", "full_hz_interval", "touch_rate_hz"} {
		v := conf[k]
		if k == "touch_rate_hz" {
			if _, _, _, ok := touchRateState(); !ok {
				v = "0"
			}
		}
		fmt.Fprintf(&b, "%s=%s\n", k, v)
	}
	os.WriteFile(state+"/mttd.conf", []byte(b.String()), 0644)
}

func startNative() {
	wd := on("WATCHDOG") && fileSize(state+"/targets.list") > 0
	hz := conf["full_hz_mode"] != ""
	tr := conf["touch_rate_hz"] != "" && conf["touch_rate_hz"] != "0"
	if _, _, _, ok := touchRateState(); !ok {
		tr = false
	}
	if !balOK() && !wd && !hz && !tr && !(on("TW_IRQ_SPREAD") && exists(scrNode)) {
		if on("WATCHDOG") {
			out("watchdog: nothing to watch")
		}
		out("balance_mode sync: nodes not found, skipped")
		return
	}
	if mttdAlive() {
		return
	}
	if !on("NATIVE_WATCHER") {
		out("native service: NATIVE_WATCHER=0 - balance_mode sync and watchdog are OFF")
		return
	}
	writeMttdConf()
	e := newEngine()
	if balOK() {
		if !listed(state+"/freq.list", scNode) {
			appendLine(state+"/freq.list", scNode+"|"+rdv(scNode))
		}
		if on("THERMAL_SCONFIG_LOCK") {
			e.cdevLock(scNode, 0444)
		}
	}
	exe := os.Getenv("MTT_MTTD")
	if exe == "" || os.Getenv("MTT_TEST") != "1" {
		exe, _ = os.Executable()
	}
	c := exec.Command(exe, state+"/mttd.conf")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		out("native service: bin/mttd did not start (%v)", err)
		return
	}
	c.Process.Release()
	for i := 0; i < 30 && !mttdAlive(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !mttdAlive() {
		out("native service: bin/mttd did not start")
		return
	}
	var bs []string
	if balOK() {
		bs = append(bs, "balance_mode "+mapText(cf("BALANCE_MAP")))
		if on("CALL_MODE") {
			bs = append(bs, fmt.Sprintf("call=%s (every %ss)", cf("CALL_SCONFIG"), cf("CALL_POLL")))
		}
		if atoi(cf("SCREEN_OFF_SCONFIG")) >= 0 {
			bs = append(bs, "screen off="+cf("SCREEN_OFF_SCONFIG"))
		}
	}
	if hz {
		bs = append(bs, "120Hz hold")
	}
	if tr {
		bs = append(bs, "touch rate "+conf["touch_rate_hz"]+"Hz")
	}
	if wd {
		s := fmt.Sprintf("watchdog on write events + timer %ss (backs off to %ss)", cf("WATCH_INTERVAL"), cf("WATCH_MAX_INTERVAL"))
		if !on("WATCH_SCREEN_OFF") {
			s += ", paused while the screen is off"
		}
		bs = append(bs, s)
	}
	out("native service mttd started (pid %s): %s", readFirst(state+"/mttd.pid"), strings.Join(bs, "; "))
}

func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

func stopNative() {
	pid := readFirst(state + "/mttd.pid")
	os.Remove(state + "/mttd.pid")
	os.Remove(state + "/mttd.conf")
	n := atoi(pid)
	if n <= 0 {
		return
	}
	syscall.Kill(n, syscall.SIGTERM)
	for i := 0; i < 15 && exists(fmt.Sprintf("/proc/%d/cmdline", n)); i++ {
		time.Sleep(200 * time.Millisecond)
	}
	if exists(fmt.Sprintf("/proc/%d/cmdline", n)) {
		syscall.Kill(n, syscall.SIGKILL)
	}
}

// ---- node ledger revert ----

func (e *engine) cdevLock(node string, mode os.FileMode) {
	if !listed(state+"/chmod.list", node) {
		if st, err := os.Stat(node); err == nil {
			appendLine(state+"/chmod.list", fmt.Sprintf("%s|%o", node, st.Mode().Perm()))
		}
	}
	os.Chmod(node, mode)
}

func revertChmod() {
	n := 0
	for _, l := range lines(state + "/chmod.list") {
		f := strings.SplitN(l, "|", 2)
		if len(f) == 2 {
			if m, err := strconv.ParseUint(f[1], 8, 32); err == nil && os.Chmod(f[0], os.FileMode(m)) == nil {
				n++
			}
		}
	}
	if fileSize(state+"/chmod.list") > 0 {
		out("cdev lock: %d cur_state file(s) unlocked", n)
	}
}

func revertFreq() {
	sys := conf["sys"]
	for _, l := range lines(state + "/freq.list") {
		f := strings.SplitN(l, "|", 2)
		if len(f) != 2 || !exists(f[0]) {
			if len(f) == 2 {
				out("maxfreq: %s no longer writable, skipped", strings.TrimPrefix(f[0], sys+"/"))
			}
			continue
		}
		lbl := strings.TrimPrefix(f[0], sys+"/")
		os.Chmod(f[0], 0644)
		os.WriteFile(f[0], []byte(f[1]+"\n"), 0644)
		if cur := readTrim(f[0]); cur == f[1] {
			out("maxfreq: restored %s -> %s", lbl, f[1])
		} else {
			out("maxfreq: FAILED to restore %s (reads %s, wanted %s)", lbl, cur, f[1])
		}
	}
}

// ---- helper: sorted unique keys ----
func keys(m map[string]bool) []string {
	r := make([]string, 0, len(m))
	for k := range m {
		r = append(r, k)
	}
	sort.Strings(r)
	return r
}

var _ = bufio.NewReader

// ---- "mttd" shortcut: a symlink in a PATH directory root managers already provide (nothing under /system or any partition is touched) ----

func linkDirs() []string {
	if os.Getenv("MTT_TEST") == "1" && os.Getenv("MTT_LINKDIRS") != "" {
		return strings.Fields(os.Getenv("MTT_LINKDIRS"))
	}
	return []string{"/data/adb/ksu/bin", "/data/adb/ap/bin", "/data/adb/magisk"}
}

func linkShortcut() {
	bin := moddir + "/bin/mttd"
	var done []string
	for _, d := range linkDirs() {
		if !isDir(d) {
			continue
		}
		l := d + "/mttd"
		if t, err := os.Readlink(l); err == nil && t != bin {
			os.Remove(l)
		} else if err != nil && exists(l) {
			continue // a real file is there, not ours
		}
		if _, err := os.Readlink(l); err != nil && os.Symlink(bin, l) != nil {
			continue
		}
		appendLine(state+"/links.list", l)
		done = append(done, l)
	}
	if len(done) == 0 {
		out("shortcut: no PATH directory found; run it as: %s/bin/mttd status", moddir)
		return
	}
	out("shortcut: 'mttd status' / 'mttd log -e' available from su (%s)", strings.Join(done, ", "))
}

func unlinkShortcut() {
	for _, l := range lines(state + "/links.list") {
		if t, err := os.Readlink(l); err == nil && t == moddir+"/bin/mttd" {
			os.Remove(l)
		}
	}
}

func sprintf(f string, a ...any) string    { return fmt.Sprintf(f, a...) }
func osStat(p string) (os.FileInfo, error) { return os.Stat(p) }

// mapText: "1:6,2:50,3:1" -> "1=sconfig 6, 2=50, 3=1" (log and scan text).
func mapText(m string) string {
	var o []string
	for _, kv := range strings.Split(m, ",") {
		p := strings.SplitN(kv, ":", 2)
		if len(p) != 2 {
			continue
		}
		if len(o) == 0 {
			o = append(o, p[0]+"=sconfig "+p[1])
		} else {
			o = append(o, p[0]+"="+p[1])
		}
	}
	return strings.Join(o, ", ")
}
