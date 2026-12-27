package main

// Runtime tweak groups (kernel nodes, properties, services, Android settings) with their revert ledger, and the dry-run used by scan.
// Ledgers: tweak.list "node|orig", props.list "prop|had|orig", tw_services.list "svc|state", settings.backup "ns|key|had|orig".

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type fopt struct {
	tag, lbl             string
	quiet, silent, logon bool
}

// fsetT writes one node with an original-value ledger (tweak.list); targets.list (watchdog) only for non-tweak tags.
func (e *engine) fsetT(node, val string, o fopt) bool {
	lbl := o.lbl
	if lbl == "" {
		lbl = strings.TrimPrefix(node, e.sys+"/")
	}
	if !writable(node) {
		if !o.quiet {
			out("%s: not writable %s", o.tag, lbl)
		}
		return false
	}
	orig := readTrim(node)
	if orig == "" {
		if !o.quiet {
			out("%s: cannot read current value of %s, left alone", o.tag, lbl)
		}
		return false
	}
	if strings.Contains(orig, "\n") {
		return false
	}
	target := func() {
		if o.tag != "tweak" {
			appendLine(state+"/targets.list", node+"|"+val)
		}
	}
	if nz(orig) == nz(val) {
		appendLine(state+"/expect.list", node+"|"+val)
		target()
		e.lockNode(node)
		return true
	}
	if !listed(state+"/tweak.list", node) {
		appendLine(state+"/tweak.list", node+"|"+orig)
	}
	os.WriteFile(node, []byte(val+"\n"), 0644)
	if nz(readTrim(node)) == nz(val) {
		appendLine(state+"/expect.list", node+"|"+val)
		target()
		e.lockNode(node)
		m := o.tag + ": " + lbl + "  " + orig + " -> " + val
		if !o.silent {
			out("%s", m)
		} else if o.logon {
			note("%s", m)
		}
		e.n++
	} else if !o.quiet {
		out("maxfreq: CLAMPED %s (wanted %s, effective %s - another limit holds it lower)", lbl, val, readTrim(node))
	}
	return true
}

type tw struct {
	e    *engine
	dry  bool
	seen int
	nx   int // property / service / setting changes
}

func (t *tw) set(node, val string) {
	if !exists(node) {
		return
	}
	if t.dry {
		c := readTrim(node)
		if c == "" || c == val || strings.Contains(c, "\n") || !writable(node) {
			return
		}
		t.seen++
		p("    %s: %s -> %s", strings.TrimPrefix(node, "/"), c, val)
		return
	}
	t.e.fsetT(node, val, fopt{tag: "tweak", quiet: true, silent: true, logon: true})
}

func (t *tw) toggle(node string) {
	if !exists(node) {
		return
	}
	v := readTrim(node)
	var to string
	switch v {
	case "1":
		to = "0"
	case "Y":
		to = "N"
	case "enabled":
		to = "disabled"
	case "on":
		to = "off"
	default:
		if v == "" || strings.Trim(v, "0123456789") != "" {
			return
		}
		to = "0"
	}
	t.set(node, to)
}

func (t *tw) findSet(val, root, name, sub string) {
	filepath.WalkDir(root+"/", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if ok, _ := filepath.Match(name, d.Name()); ok && (sub == "" || strings.Contains(p, sub)) {
				t.set(p, val)
			}
		}
		return nil
	})
}

// ---- properties (resetprop) ----

func propOK() bool { return has("resetprop") }

func propGet(k string) (string, bool) {
	if exec.Command("resetprop", k).Run() != nil {
		return "", false
	}
	v, _ := sh("resetprop", k)
	return v, true
}

func (t *tw) prop(k, v string) {
	if !propOK() {
		return
	}
	cur, had := propGet(k)
	if had && cur == v {
		return
	}
	if t.dry {
		t.seen++
		c := cur
		if c == "" {
			c = "(unset)"
		}
		nv := v
		if nv == "" {
			nv = "(empty)"
		}
		p("    prop %s: %s -> %s", k, c, nv)
		return
	}
	if !listed(state+"/props.list", k) {
		h := "0"
		if had {
			h = "1"
		}
		appendLine(state+"/props.list", k+"|"+h+"|"+cur)
	}
	if exec.Command("resetprop", k, v).Run() == nil {
		if g, _ := sh("resetprop", k); g == v {
			t.nx++
			appendLine(state+"/expect.list", "prop:"+k+"|"+v)
			c := cur
			if c == "" {
				c = "(unset)"
			}
			nv := v
			if nv == "" {
				nv = "(empty)"
			}
			note("tweak: prop %s %s -> %s", k, c, nv)
			return
		}
	}
	note("tweak: prop %s FAILED to set", k)
}

func (t *tw) propPresent(k, v string) {
	if !propOK() {
		return
	}
	if _, ok := propGet(k); ok {
		t.prop(k, v)
	}
}

func (t *tw) stop(svc string) {
	if !okName(svc) {
		return
	}
	st := svcState(svc)
	if st != "running" && st != "restarting" {
		return
	}
	if t.dry {
		t.seen++
		p("    service %s (%s) -> stop", svc, st)
		return
	}
	appendLine(state+"/tw_services.list", svc+"|"+st)
	svcStop(svc)
	if waitState(svc, "stopped", 3) {
		t.nx++
		note("tweak: service %s stopped", svc)
	} else {
		note("tweak: service %s FAILED to stop (state: %s)", svc, svcState(svc))
	}
}

func (t *tw) looper() {
	if !has("cmd") {
		return
	}
	if t.dry {
		t.seen++
		p("    cmd looper_stats disable")
		return
	}
	if exec.Command("cmd", "looper_stats", "disable").Run() == nil {
		t.nx++
		note("tweak: looper_stats disabled")
	}
}

// ---- Android settings (backed up in confDir/settings.backup, survive reboots) ----

func setBak() string { return confDir + "/settings.backup" }

func (t *tw) setting(ns, key, val string) {
	if !has("settings") {
		return
	}
	if ns != "global" && ns != "secure" && ns != "system" {
		return
	}
	if key == "" || strings.Trim(key, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.:-") != "" {
		return
	}
	if val == "" || strings.Trim(val, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.,:/=+-") != "" {
		return
	}
	cur, _ := sh("settings", "get", ns, key)
	if cur == "" || cur == val {
		return
	}
	if t.dry {
		t.seen++
		p("    setting %s/%s: %s -> %s", ns, key, cur, val)
		return
	}
	rec := false
	for _, l := range lines(setBak()) {
		f := strings.Split(l, "|")
		if len(f) >= 2 && f[0] == ns && f[1] == key {
			rec = true
		}
	}
	if !rec {
		os.MkdirAll(confDir, 0755)
		h, o := "1", cur
		if cur == "null" {
			h, o = "0", ""
		}
		appendLine(setBak(), ns+"|"+key+"|"+h+"|"+o)
		os.Chmod(setBak(), 0600)
	}
	exec.Command("settings", "put", ns, key, val).Run()
	if g, _ := sh("settings", "get", ns, key); g == val {
		appendLine(state+"/expect.list", "set:"+ns+"/"+key+"|"+val)
		t.nx++
	}
}

func revertSettings() {
	bak := setBak()
	if fileSize(bak) == 0 {
		return
	}
	if !has("settings") {
		out("settings: 'settings' command not found, backup kept in %s", bak)
		return
	}
	n := 0
	var keep []string
	for _, l := range lines(bak) {
		f := strings.SplitN(l, "|", 4)
		if len(f) < 4 || f[0] == "" || f[1] == "" {
			continue
		}
		ok := false
		if f[2] == "1" {
			exec.Command("settings", "put", f[0], f[1], f[3]).Run()
			g, _ := sh("settings", "get", f[0], f[1])
			ok = g == f[3]
		} else {
			exec.Command("settings", "delete", f[0], f[1]).Run()
			g, _ := sh("settings", "get", f[0], f[1])
			ok = g == "null"
		}
		if ok {
			n++
		} else {
			keep = append(keep, l)
		}
	}
	if len(keep) > 0 {
		os.WriteFile(bak, []byte(strings.Join(keep, "\n")+"\n"), 0600)
		out("settings: %d restored, some could not be restored (kept in %s)", n, bak)
	} else {
		os.Remove(bak)
		out("settings: %d value(s) restored from backup", n)
	}
}

// ---- groups ----

func (t *tw) gDebug() {
	sys := t.e.sys
	for _, x := range []string{"/devices/system/edac/qcom-llcc/log_ce", "/devices/system/edac/qcom-llcc/log_ue", "/kernel/tracing/events/bpf_trace/bpf_trace_printk/enable"} {
		t.toggle(sys + x)
	}
	t.set(sys+"/module/speed_touch/parameters/speed_touch_debug", "0")
}

func (t *tw) gCPU() {
	hp := -1
	m, _ := filepath.Glob(cpufDir + "/policy[0-9]*")
	for _, x := range m {
		if isDir(x) {
			if n, err := strconv.Atoi(x[strings.LastIndex(x, "policy")+6:]); err == nil && n > hp {
				hp = n
			}
		}
	}
	if hp >= 0 {
		t.set(t.e.sys+"/devices/system/cpu/cpu"+strconv.Itoa(hp)+"/core_ctl/min_cpus", cf("TW_CORE_CTL_PRIME_MIN"))
	}
}

// gMigrate: lower WALT up/down migration thresholds (percent of capacity) so heavy threads reach the prime cores sooner and stay.
// downmigrate is written first: the kernel refuses an upmigrate below the current downmigrate. If a vendor boost left the current
// upmigrate below the requested downmigrate (for example 35/10), raise upmigrate first or the down write is rejected.
func (t *tw) gMigrate() {
	downNode, upNode := procsys+"/walt/sched_downmigrate", procsys+"/walt/sched_upmigrate"
	down, up := cf("TW_SCHED_DOWNMIGRATE"), cf("TW_SCHED_UPMIGRATE")
	if cur := readTrim(upNode); isNum(cur) && isNum(down) && atoi(cur) < atoi(down) {
		t.set(upNode, up)
	}
	t.set(downNode, down)
	t.set(upNode, up)
}

func (t *tw) gBBR() {
	for _, f := range strings.Fields(readTrim(procsys + "/net/ipv4/tcp_available_congestion_control")) {
		if f == "bbr" {
			t.set(procsys+"/net/ipv4/tcp_congestion_control", "bbr")
		}
	}
}

func (t *tw) gInputBoost() {
	t.set(procsys+"/walt/input_boost/input_boost_freq", cf("TW_INPUT_BOOST_FREQ"))
	t.set(procsys+"/walt/input_boost/input_boost_ms", cf("TW_INPUT_BOOST_MS"))
}

func (t *tw) gLogTags() {
	if !propOK() {
		return
	}
	o, _ := sh("getprop")
	for _, l := range strings.Split(o, "\n") {
		if strings.HasPrefix(l, "[log.tag.") && strings.HasSuffix(l, "]: [D]") {
			k := l[1:strings.Index(l, "]: [")]
			if strings.Trim(k, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.:-") == "" {
				t.prop(k, "I")
			}
		}
	}
}

func (t *tw) needProp() bool {
	if !propOK() {
		p("    resetprop not found - property tweaks skipped")
		return false
	}
	return true
}

func (t *tw) gPropsX() {
	if !t.needProp() {
		return
	}
	for _, k := range []string{"enable_fd_monitor", "enable_thread_monitor", "enable_rss_monitor", "enable_slab_monitor", "enable_dmabuf_monitor", "enable_process_exit_monitor", "f2fsTrackEnable"} {
		t.propPresent("persist.sys.stability."+k, "false")
	}
	for _, kv := range [][2]string{{"persist.sys.stability.window_monitor.enabled", "false"}, {"persist.sys.perfdebug.monitor.enable", "0"},
		{"persist.sys.miui.damon.enable", "false"}, {"persist.sys.qseelogd", "false"}, {"persist.sys.miui.cameraopt.debug", "false"},
		{"persist.sys.debug.enable_scout_proc_dmabuf_monitor", "false"}, {"persist.sys.art_metrics_report.enable", "false"},
		{"persist.sys.miui_art_report.enable", "0"}, {"persist.sys.power.cpuinfostorage", "false"}} {
		t.propPresent(kv[0], kv[1])
	}
}

func (t *tw) gKernelX() {
	t.set(t.e.sys+"/kernel/mm/transparent_hugepage/enabled", "madvise")
	t.set(procsys+"/walt/input_boost/sched_boost_on_input", cf("TW_SCHED_BOOST_ON_INPUT"))
	if on("TW_TIMER_MIGRATION_OFF") {
		t.set(procsys+"/kernel/timer_migration", "0")
	}
}

func (t *tw) gSettings() {
	if !has("settings") {
		if t.dry {
			p("    'settings' command not found - skipped")
		}
		return
	}
	if on("TW_SETTINGS_SCAN_OFF") {
		t.setting("global", "wifi_scan_always_enabled", "0")
		t.setting("global", "ble_scan_always_enabled", "0")
	}
	if on("TW_SETTINGS_TRIM") {
		t.setting("global", "force_enable_pss_profiling", "0")
		t.setting("global", "activity_starts_logging_enabled", "0")
		t.setting("global", "network_recommendations_enabled", "0")
	}
	if on("TW_SETTINGS_FREEZER") {
		t.setting("global", "cached_apps_freezer", "enabled")
	}
	for _, e := range strings.Fields(cf("TW_SETTINGS_CUSTOM")) {
		i := strings.IndexByte(e, ':')
		if i < 0 {
			continue
		}
		r := e[i+1:]
		j := strings.IndexByte(r, '=')
		if j < 0 || !strings.Contains(e, "=") {
			continue
		}
		t.setting(e[:i], r[:j], r[j+1:])
	}
}

func (t *tw) gIRQ() {
	t.set(t.e.sys+"/module/spurious/parameters/noirqdebug", "Y")
	t.set(procsys+"/kernel/printk_ratelimit", cf("TW_PRINTK_RATELIMIT"))
}

func (t *tw) gPerf() {
	sys := t.e.sys
	if hw, _ := sh("getprop", "ro.hardware"); hw == "qcom" {
		for _, n := range []string{"force_bus_on", "force_clk_on", "force_rail_on", "force_no_nap"} {
			t.set(kgsl+"/"+n, "0")
		}
		t.set(sys+"/kernel/rcu_expedited", "0")
		t.findSet(cf("TW_DOWN_RATE_LIMIT_US"), cpufDir, "down_rate_limit_us", "")
		t.findSet("0", sys+"/devices/system/cpu/qcom_lpm", "*disable*", "")
	}
	if isDir(procsys + "/walt") {
		t.set(procsys+"/walt/sched_asymcap_boost", "0")
		m, _ := filepath.Glob(sys + "/devices/system/cpu/cpu*/cpufreq/walt/boost")
		for _, x := range m {
			t.set(x, "0")
		}
	} else {
		t.findSet(cf("TW_DOWN_RATE_LIMIT_US"), cpufDir, "down_rate_limit_us", "")
	}
}

func (t *tw) gXiaomi() {
	sys := t.e.sys
	// SM8750 HyperOS 4 exposes migt through /proc/sys/migt (no /sys/module/migt) and mi_game through /sys/module/mi_game.
	if isDir(sys+"/module/migt") || exists(procsys+"/migt/enable_pkg_monitor") {
		for _, kv := range [][2]string{{"enable_pkg_monitor", "0"}, {"glk_freq_limit_walt", "0"}, {"boost_policy", "0"}, {"glk_disable", "1"}, {"force_stask_to_big", "0"}} {
			t.set(sys+"/module/migt/parameters/"+kv[0], kv[1])
			t.set(procsys+"/migt/"+kv[0], kv[1])
		}
		t.set(procsys+"/migt/glk/perf_mod", "0")
	}
	if isDir(sys + "/module/mi_game") {
		for _, kv := range [][2]string{{"enable_pkg_monitor", "0"}, {"perf_mod", "0"}, {"boost_policy", "0"}, {"glk_disable", "1"}, {"glk_freq_limit_walt", "0"}, {"force_stask_to_big", "0"}} {
			t.set(sys+"/module/mi_game/parameters/"+kv[0], kv[1])
		}
	}
	if isDir(sys + "/module/metis") {
		for _, k := range []string{"suspend_vip_enable", "mi_link_enable", "mi_switch_enable"} {
			t.set(sys+"/module/metis/parameters/"+k, "0")
		}
	}
}

func (t *tw) gIO() {
	m, _ := filepath.Glob(t.e.sys + "/block/*")
	for _, b := range m {
		if !isDir(b) {
			continue
		}
		t.set(b+"/queue/add_random", "0")
		n := filepath.Base(b)
		pre := func(ps ...string) bool {
			for _, x := range ps {
				if strings.HasPrefix(n, x) {
					return true
				}
			}
			return false
		}
		if on("TW_IO_READ_AHEAD") && pre("sd", "dm-") {
			if v := cf("TW_READ_AHEAD_KB"); isNum(v) && atoi(v) > 0 {
				t.set(b+"/queue/read_ahead_kb", v)
			}
		}
		switch {
		case pre("sd", "mmcblk", "nvme"):
			t.set(b+"/queue/nomerges", "0")
			t.set(b+"/queue/rq_affinity", "1")
			t.set(b+"/queue/iostats", "0")
		case pre("dm-", "loop", "zram", "ram", "mtdblock"):
			t.set(b+"/queue/iostats", "0")
			t.set(b+"/queue/rq_affinity", "2")
		}
	}
}

func (t *tw) gVM() {
	t.set(procsys+"/vm/stat_interval", cf("TW_VM_STAT_INTERVAL"))
	t.set(procsys+"/vm/dirty_ratio", cf("TW_VM_DIRTY_RATIO"))
	t.set(procsys+"/vm/dirty_expire_centisecs", cf("TW_VM_DIRTY_EXPIRE"))
	if on("TW_VM_DIRTY_WRITEBACK") {
		t.set(procsys+"/vm/dirty_writeback_centisecs", cf("TW_VM_DIRTY_WRITEBACK_CENTISECS"))
	}
}

func (t *tw) gNet() {
	t.set(procsys+"/net/ipv4/tcp_slow_start_after_idle", "0")
	t.set(procsys+"/net/ipv4/ip_forward", "0")
}

func (t *tw) gServices() {
	for _, s := range strings.Fields(cf("TW_STOP_SERVICES")) {
		t.stop(s)
	}
}

func (t *tw) gProps() {
	if !t.needProp() {
		return
	}
	t.prop("debug.sys.looper_stats_enabled", "false")
	t.looper()
	for _, kv := range [][2]string{{"persist.sys.stability.nativehangII.enable", "false"}, {"persist.sys.turbosched.local.enable", "false"},
		{"persist.vendor.wifisalog.enable", "false"}, {"persist.sys.offlinelog.bootlog", "false"}, {"persist.vendor.camera.mawlog.aiasd", "0"}} {
		t.propPresent(kv[0], kv[1])
	}
	t.prop("debug.hwui.trace_gpu_resources", "false")
	t.prop("debug.hwui.use_partial_updates", "true")
	t.prop("debug.sf.enable_transaction_tracing", "false")
	for _, kv := range [][2]string{{"debug.hwui.skip_empty_damage", "true"}, {"debug.hwui.use_buffer_age", "true"}, {"debug.hwui.use_gpu_pixel_buffers", "true"},
		{"renderthread.skia.reduceopstasksplitting", "true"}, {"debug.atrace.tags.enableflags", "0"}, {"persist.traced.enable", "0"},
		{"persist.vendor.wifienhancelog", "0"}, {"persist.wpa_supplicant.debug", "false"}, {"persist.sys.offlinelog.logcatkernel", "false"},
		{"persist.sys.offlinelog.logcat", "false"}, {"debug.mdpcomp.logs", "0"}, {"persist.vendor.radio.adb_log_on", "0"},
		{"persist.data.qmi.adb_logmask", "0"}, {"vendor.gralloc.enable_logs", "0"}, {"persist.sys.miui_scout_debug", "false"}, {"persist.sys.perf.debug", "false"}} {
		t.propPresent(kv[0], kv[1])
	}
}

func (t *tw) gDiag() {
	sys := t.e.sys
	t.set(procsys+"/kernel/sched_schedstats", "0")
	t.findSet("0", sys+"/fs/f2fs", "iostat_enable", "")
	for _, s := range strings.Fields(cf("TW_AGGRESSIVE_STOP_SERVICES")) {
		t.stop(s)
	}
	t.set(procsys+"/vm/oom_dump_tasks", "0")
	t.set(procsys+"/kernel/ftrace_dump_on_oops", "0")
	t.set(sys+"/module/qcom_ramdump/parameters/enable_dump_collection", "0")
	t.set(sys+"/module/msm_show_resume_irq/parameters/debug_mask", "0")
	t.set(sys+"/module/binder/parameters/debug_mask", "0")
	t.set(sys+"/module/msm_drm/parameters/debug_level", "0")
	t.findSet("0", sys+"/devices/platform", "snapshot_crashdumper", "")
	t.findSet("N", sys+"/module", "qdf_log_dump_at_kernel_enable", "")
	t.set(sys+"/module/msm_video/parameters/msm_vidc_debug", "0")
	t.findSet("0", sys+"/devices/platform", "debug", "qcom,mmrm")
}

func (t *tw) gExperimental() {
	if propOK() {
		for _, kv := range [][2]string{{"persist.sys.enable_sched_gesture", "false"}, {"persist.sys.miui_sptm.enable", "false"}, {"persist.sys.miui_sptm.enable_pl_type", "0"},
			{"persist.sys.preload.enable", "false"}, {"persist.sys.prestart.proc", "false"}, {"persist.sys.procprophet.enable", "false"},
			{"persist.sys.miuibooster.launch.rtmode", "false"}, {"persist.sys.turbosched.setstartvip.enable", "false"}, {"persist.sys.turbosched.local.policy_list", ""},
			{"persist.sys.turbosched.enable.coreApp.optimizer", "false"}, {"persist.sys.activity_helper.enable", "false"}, {"persist.miui.extm.dm_opt.enable", "true"},
			{"persist.miui.gpu.partition.enable", "false"}, {"persist.sys.mirim.enable", "false"}, {"persist.sys.gnss_back.opt", "true"}, {"persist.debug.coresight.config", ""},
			{"persist.sys.debug.enable_scout_memory_monitor", "false"}, {"persist.sys.debug.enable_scout_memory_resume", "false"}, {"persist.sys.scout_dumpbysocket", "false"},
			{"persist.sys.stability.scout.enable", "false"}, {"persist.sys.stability.enable_sentinel_resource_monitor", "false"}, {"persist.sys.stability.nativehangII.resume", "false"},
			{"media.stagefright.log-uri", "0"}, {"persist.bluetooth.btsnooplogmode", "disabled"}, {"persist.logd.logpersistd.count", "1"}, {"persist.sys.log_time_gap_sec", "65535"},
			{"persist.vendor.camera.logstate", "0"}, {"vendor.hardware.wlan.runtcpdump", "stop"}, {"service.offlinelog.bootloader", "false"}, {"sys.lmk.reportkills", "0"}} {
			t.propPresent(kv[0], kv[1])
		}
	}
	t.set(procsys+"/vm/dirty_background_ratio", cf("TW_DIRTY_BG_RATIO"))
}

func (t *tw) gVulkan() {
	if !t.needProp() {
		return
	}
	t.prop("ro.hwui.use_vulkan", "true")
	t.prop("debug.hwui.renderer", "skiavk")
	t.prop("debug.renderengine.backend", "skiavkthreaded")
}

func (t *tw) groups() {
	run := func(sw, name string, fn func()) {
		if !on(sw) {
			return
		}
		if t.dry {
			p("  [%s]", name)
			t.seen = 0
			fn()
			if t.seen == 0 {
				p("    nothing to change")
			}
			return
		}
		n0, x0 := t.e.n, t.nx
		fn()
		out("tweaks: %s - %d node(s), %d property/service change(s)", name, t.e.n-n0, t.nx-x0)
	}
	run("TW_DEBUG_TOGGLES", "debug toggles", t.gDebug)
	run("TW_IRQ_PRINTK", "irq / printk", t.gIRQ)
	run("TW_PERFORMANCE", "performance", t.gPerf)
	run("TW_XIAOMI", "xiaomi", t.gXiaomi)
	run("TW_IO", "block io", t.gIO)
	run("TW_CPU_LATENCY", "cpu latency (core_ctl)", t.gCPU)
	run("TW_INPUT_BOOST", "input boost", t.gInputBoost)
	run("TW_SCHED_MIGRATE", "scheduler migration thresholds", t.gMigrate)
	run("TW_NET_BBR", "tcp bbr", t.gBBR)
	run("TW_SETTINGS", "settings (persistent, backed up)", t.gSettings)
	run("TW_LOG_TAGS", "log tags", t.gLogTags)
	run("TW_PROPS_EXTRA", "extra properties", t.gPropsX)
	run("TW_KERNEL_EXTRA", "extra kernel", t.gKernelX)
	run("TW_VM", "vm", t.gVM)
	run("TW_NETWORK", "network", t.gNet)
	run("TW_STOP_LOGGERS", "logger services", t.gServices)
	run("TW_PROPS", "properties", t.gProps)
	run("TW_AGGRESSIVE_DIAG", "aggressive diagnostics", t.gDiag)
	run("TW_EXPERIMENTAL", "experimental", t.gExperimental)
	run("TW_VULKAN", "vulkan", t.gVulkan)
}

func initTweakPaths(e *engine) {
	cpufDir = e.sys + "/devices/system/cpu/cpufreq"
	kgsl = e.sys + "/class/kgsl/kgsl-3d0"
}

func applyTweaks(e *engine) {
	initTweakPaths(e)
	nTW, nTWX = 0, 0
	for _, f := range []string{"tweak.list", "props.list", "tw_services.list"} {
		touch(state + "/" + f)
	}
	if !on("TW_SETTINGS") || !on("TWEAKS") {
		revertSettings()
	}
	if !on("TWEAKS") {
		out("tweaks: off in config")
		return
	}
	e.n = 0
	t := &tw{e: e}
	t.groups()
	nTW = e.n
	nTWX = t.nx
	e.n = 0
}

func applyMisc(e *engine) {
	initTweakPaths(e)
	t0 := nlines(state + "/tweak.list")
	e.extras()
	t1 := nlines(state + "/tweak.list")
	nTW += t1 - t0
	e.n = 0
	sc := conf["sc_node"]
	if v := atoi(cf("THERMAL_SCONFIG")); isNumNeg(cf("THERMAL_SCONFIG")) && v >= 0 && exists(sc) && !exists(conf["bal_node"]) {
		e.fsetT(sc, strconv.Itoa(v), fopt{tag: "extras", lbl: "thermal profile index (sconfig)"})
		if on("THERMAL_SCONFIG_LOCK") {
			e.cdevLock(sc, 0444)
		}
	}
	nTW += e.n
	e.n = 0
}

func isNumNeg(s string) bool { _, err := strconv.Atoi(strings.TrimSpace(s)); return err == nil }

func revertTweaks() {
	n := 0
	var retry [][]string
	for _, l := range lines(state + "/tweak.list") {
		f := strings.SplitN(l, "|", 2)
		if len(f) != 2 || f[0] == "" || !writable(f[0]) {
			continue
		}
		os.WriteFile(f[0], []byte(f[1]+"\n"), 0644)
		if nz(readTrim(f[0])) == nz(f[1]) {
			n++
		} else {
			retry = append(retry, f)
		}
	}
	for _, f := range retry {
		os.WriteFile(f[0], []byte(f[1]+"\n"), 0644)
		if nz(readTrim(f[0])) == nz(f[1]) {
			n++
		}
	}
	lp := ""
	for _, l := range lines(state + "/props.list") {
		f := strings.SplitN(l, "|", 3)
		if len(f) == 3 && f[0] == "debug.sys.looper_stats_enabled" {
			lp = f[1] + "|" + f[2]
			break
		}
	}
	if propOK() {
		for _, l := range lines(state + "/props.list") {
			f := strings.SplitN(l, "|", 3)
			if len(f) < 3 || f[0] == "" {
				continue
			}
			if f[1] == "1" {
				exec.Command("resetprop", f[0], f[2]).Run()
			} else {
				exec.Command("resetprop", "-d", f[0]).Run()
			}
			n++
		}
	}
	if has("cmd") {
		switch lp {
		case "1|true", "1|1":
			exec.Command("cmd", "looper_stats", "enable").Run()
		case "1|false", "1|0":
			exec.Command("cmd", "looper_stats", "disable").Run()
		}
	}
	for _, l := range lines(state + "/tw_services.list") {
		f := strings.SplitN(l, "|", 2)
		if f[0] == "" || svcState(f[0]) == "running" {
			continue
		}
		svcStart(f[0])
		n++
	}
	out("tweaks: %d item(s) restored", n)
}
