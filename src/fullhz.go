package main

// FULL_120HZ: hold the whole screen at 120Hz through SurfaceFlinger's mode override (transaction 1035).

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	fullHzSettle = 2 * time.Second        // second apply after an unlock
	fullHzFirst  = 300 * time.Millisecond // first lock check after the screen comes on
)

var (
	fullHzMode     = -1 // SurfaceFlinger mode index handed to the service; -1 = off
	fullHzInterval = 15 // seconds between re-applies while the screen is on; 0 = only when it comes on
)

// modeRe matches a display mode in "dumpsys display": SurfaceFlinger mode index, then fps.
var modeRe = regexp.MustCompile(`id=\d+, parentModeId=-?\d+, sfModeId=(\d+), flags=[^,]*, width=\d+, height=\d+, fps=([0-9.]+)`)

// findMode returns the SurfaceFlinger index of the first (default) mode running at hz, or -1.
func findMode(dump string, hz int) int {
	for _, m := range modeRe.FindAllStringSubmatch(dump, -1) {
		if f, err := strconv.ParseFloat(m[2], 64); err == nil && int(f+0.5) == hz {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	return -1
}

func sfMode(mode int) error {
	return exec.Command("service", "call", "SurfaceFlinger", "1035", "i32", strconv.Itoa(mode)).Run()
}

func applyFullHz() {
	delete(conf, "full_hz_mode")
	if !on("FULL_120HZ") {
		return
	}
	dump, err := exec.Command("dumpsys", "display").Output()
	mode := findMode(string(dump), 120)
	if err != nil || mode < 0 {
		out("120Hz: no 120Hz display mode found, skipped")
		return
	}
	if err := sfMode(mode); err != nil {
		out("120Hz: SurfaceFlinger call failed: %v", err)
		return
	}
	conf["full_hz_mode"] = strconv.Itoa(mode)
	appendLine(state+"/fullhz.list", conf["full_hz_mode"])
	out("120Hz: whole screen held (mode %d)", mode)
}

func revertFullHz() {
	if !exists(state + "/fullhz.list") {
		return
	}
	sfMode(-1)
	os.Remove(state + "/fullhz.list")
	out("120Hz: release requested (reboot if the screen stays at 120Hz)")
}

func scanFullHz() {
	p("")
	p("[3c] Full 120Hz (FULL_120HZ=%s)", cf("FULL_120HZ"))
}

// keyguardShowing reads the lock screen state from "dumpsys window policy"; known is false if the field is missing.
func keyguardShowing(dump string) (showing, known bool) {
	i := strings.Index(dump, "KeyguardServiceDelegate")
	if i < 0 {
		return false, false
	}
	m := showingRe.FindStringSubmatch(dump[i:])
	if m == nil {
		return false, false
	}
	return m[1] == "true", true
}

var showingRe = regexp.MustCompile(`(?m)^\s*showing=(true|false)`)

// lockWait spaces the lock checks: quick while an unlock is likely (first 10s), then 1s up to 30s, then 3s.
func lockWait(n int) time.Duration {
	switch {
	case n <= 20:
		return 500 * time.Millisecond
	case n <= 40:
		return time.Second
	}
	return 3 * time.Second
}

// holder decides when to re-apply after the screen comes on: at once, again on unlock and 2s later, then on the interval.
type holder struct {
	phase int // hzLocked, hzSettle, hzSteady
	tries int // re-applies left when the lock state cannot be read
	waits int // lock checks made since the screen came on
}

const (
	hzLocked = iota
	hzSettle
	hzSteady
)

func (h *holder) screenOn() { *h = holder{phase: hzLocked} }

// tick is called while the screen is on; it says whether to apply now and when to come back (0 = not at all).
func (h *holder) tick(locked, known bool, interval time.Duration) (apply bool, next time.Duration) {
	switch h.phase {
	case hzLocked:
		if !known { // cannot see the unlock: re-apply every 2s for 20s instead
			if h.tries == 0 {
				h.tries = 10
			}
			if h.tries--; h.tries == 0 {
				h.phase = hzSteady
			}
			return true, fullHzSettle
		}
		if locked {
			h.waits++
			return false, lockWait(h.waits)
		}
		h.phase = hzSettle
		return true, fullHzSettle
	case hzSettle:
		h.phase = hzSteady
	}
	return true, interval
}
