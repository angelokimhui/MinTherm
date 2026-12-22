package main

// Per-app refresh rate overrides using Xiaomi PowerKeeper's Joyose broadcast (same mechanism as Hyper120).
// Action: com.xiaomi.joyose.OVERRIDE_GAME_FRESHRATE -> com.miui.powerkeeper
// Extras: override_pkg_name (string), override_freshrate (int)
// Config list: /data/adb/minthermal/refresh_rates.conf ("<package> <hz>" per line).

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	refreshAction = "com.xiaomi.joyose.OVERRIDE_GAME_FRESHRATE"
	refreshTarget = "com.miui.powerkeeper"
)

const defaultRefreshConf = `# MinTherm per-app refresh rate overrides (Hyper120 / PowerKeeper broadcast)
# Format: <package_name> <hz>
# Lines starting with # and blank lines are ignored.
# After editing, run: sh /data/adb/modules/minthermal/mtt.sh reload  (or revert & apply)
#
# Examples:
# com.google.android.apps.maps 30
# com.mobile.legends 120
com.google.android.youtube 120
`

var (
	refreshOn     bool
	refreshPoll   int
	refreshPath   string
	refreshCache  []refreshEntry
	refreshLoaded bool
	pkgRe         = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)
)

type refreshEntry struct {
	pkg string
	hz  int
}

func refreshListPath() string {
	if p := strings.TrimSpace(conf.s("refresh_list", "")); p != "" {
		return p
	}
	if confDir != "" {
		return filepath.Join(confDir, "refresh_rates.conf")
	}
	return "/data/adb/minthermal/refresh_rates.conf"
}

func refreshSetup() {
	refreshOn = conf.s("refresh_override", "0") == "1"
	refreshPoll = conf.i("refresh_poll", 15)
	if refreshPoll < 0 {
		refreshPoll = 15
	}
	refreshPath = refreshListPath()
}

func seedRefreshConf() bool {
	target := refreshListPath()
	if exists(target) {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return false
	}
	return os.WriteFile(target, []byte(defaultRefreshConf), 0600) == nil
}

// parseRefreshList reads "<package> <hz>" lines; invalid lines are counted and skipped.
func parseRefreshList(path string) ([]refreshEntry, int) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0
	}
	var entries []refreshEntry
	bad := 0
	idx := map[string]int{}
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			bad++
			continue
		}
		pkg := fields[0]
		hz, err := strconv.Atoi(fields[1])
		if !pkgRe.MatchString(pkg) || err != nil || hz < 1 || hz > 240 {
			bad++
			continue
		}
		if pos, seen := idx[pkg]; seen {
			entries[pos].hz = hz
		} else {
			idx[pkg] = len(entries)
			entries = append(entries, refreshEntry{pkg: pkg, hz: hz})
		}
	}
	return entries, bad
}

func sendRefreshBroadcast(pkg string, hz int) error {
	return exec.Command(
		"am", "broadcast",
		"-a", refreshAction,
		"-p", refreshTarget,
		"--es", "override_pkg_name", pkg,
		"--ei", "override_freshrate", strconv.Itoa(hz),
	).Run()
}

func refreshLoadCache(verbose bool) ([]refreshEntry, int) {
	entries, bad := parseRefreshList(refreshPath)
	refreshCache = entries
	refreshLoaded = true
	if bad > 0 && verbose {
		logl("WARN", "refresh: skipped %d invalid line(s) in %s", bad, refreshPath)
	}
	return entries, bad
}

func refreshSendCached(verbose bool) (int, int) {
	if !refreshLoaded {
		refreshLoadCache(verbose)
	}
	if len(refreshCache) == 0 {
		return 0, 0
	}
	if !has("am") {
		if verbose {
			logl("WARN", "refresh: 'am' command not found, skipped")
		}
		return 0, 0
	}
	ok, fail := 0, 0
	for _, e := range refreshCache {
		if err := sendRefreshBroadcast(e.pkg, e.hz); err != nil {
			fail++
			if verbose {
				logl("WARN", "refresh: failed broadcast for %s (%dHz): %v", e.pkg, e.hz, err)
			}
		} else {
			ok++
		}
	}
	return ok, fail
}

func refreshReload(verbose bool) (int, int) {
	entries, _ := refreshLoadCache(verbose)
	ok, fail := refreshSendCached(verbose)
	if verbose {
		logf("refresh: reloaded %s (%d entry/entries, %d sent, %d failed)", refreshPath, len(entries), ok, fail)
	}
	return ok, fail
}

func applyRefresh() {
	if !on("REFRESH_OVERRIDE") {
		return
	}
	refreshSetup()
	seedRefreshConf()
	entries, bad := parseRefreshList(refreshPath)
	if bad > 0 {
		out("refresh: skipped %d invalid line(s) in %s", bad, refreshPath)
	}
	if len(entries) == 0 {
		out("refresh: no valid entries in %s", refreshPath)
		return
	}
	if !has("am") {
		out("refresh: 'am' command not found, skipped")
		return
	}
	ok, fail := 0, 0
	os.Remove(state + "/refresh.list")
	for _, e := range entries {
		if err := sendRefreshBroadcast(e.pkg, e.hz); err != nil {
			fail++
			out("refresh: failed broadcast for %s (%dHz): %v", e.pkg, e.hz, err)
		} else {
			ok++
			appendLine(state+"/refresh.list", e.pkg+"|"+strconv.Itoa(e.hz))
		}
	}
	out("refresh: sent %d override(s) from %s (%d failed)", ok, refreshPath, fail)
}

func revertRefresh() {
	recs := lines(state + "/refresh.list")
	if len(recs) == 0 {
		return
	}
	if !has("am") {
		out("refresh: 'am' command not found; PowerKeeper keeps last values until reboot")
		return
	}
	n := 0
	for _, l := range recs {
		f := strings.SplitN(l, "|", 2)
		if len(f) < 1 || !pkgRe.MatchString(f[0]) {
			continue
		}
		if sendRefreshBroadcast(f[0], 60) == nil {
			n++
		}
	}
	out("refresh: reset %d app(s) to 60Hz (PowerKeeper clears overrides on restart/reboot)", n)
}

func scanRefresh() {
	p("")
	p("[3c] Per-app refresh rates (REFRESH_OVERRIDE=%s, poll=%ss, Hyper120 / PowerKeeper broadcast)", cf("REFRESH_OVERRIDE"), cf("REFRESH_POLL"))
	if !on("REFRESH_OVERRIDE") {
		p("  off in config")
		return
	}
	refreshSetup()
	if !exists(refreshPath) {
		p("  %s not created yet (will be seeded on install/apply with com.google.android.youtube 120)", refreshPath)
		return
	}
	entries, bad := parseRefreshList(refreshPath)
	if len(entries) == 0 {
		p("  no valid entries in %s (%d invalid line(s))", refreshPath, bad)
		return
	}
	p("  list: %s", refreshPath)
	for _, e := range entries {
		p("  %s -> %dHz", e.pkg, e.hz)
	}
	if bad > 0 {
		p("  WARNING: %d invalid line(s) would be skipped", bad)
	}
}
