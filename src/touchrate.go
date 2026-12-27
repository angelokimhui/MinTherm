package main

// TW_TOUCH_RATE: ask the Xiaomi TouchFeature HAL for a higher touch report rate.
// Mode 1011 (THP_HAL_REPORT_RATE) accepts 135 (normal), 240 (game) or 300 (game super) Hz.
// Mode 1085 (THP_Dynamic_Report_Rate) lets Xiaomi's scheduler switch the rate; it is turned off while forcing a rate.
// The original rate is saved to state/touchrate.list before the write and restored on revert/reboot.
// mttd re-checks while the screen is on because Xiaomi's dynamic logic can turn mode 1085 back on and reset 1011 (usually to 240 Hz).

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

const (
	touchFeatureService         = "vendor.xiaomi.hw.touchfeature.ITouchFeature/default"
	touchFeatureTouchID         = 0
	touchFeatureReportRateMode  = 1011
	touchFeatureDynamicRateMode = 1085
)

var touchReportRates = map[int]bool{135: true, 240: true, 300: true}

var parcelPairRe = regexp.MustCompile(`(?s)Result: Parcel\(\s*(?:0x[0-9a-fA-F]+:\s*)?([0-9a-fA-F]{8})\s+([0-9a-fA-F]{8})`)

func clipReply(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 180 {
		return s[:180] + "..."
	}
	return s
}

func touchServiceCall(args ...string) (string, error) {
	a := append([]string{"call", touchFeatureService}, args...)
	b, err := exec.Command("service", a...).CombinedOutput()
	return strings.TrimSpace(string(b)), err
}

func touchModeGet(mode int) (int, error) {
	out, err := touchServiceCall("1", "i32", strconv.Itoa(touchFeatureTouchID), "i32", strconv.Itoa(mode))
	if err != nil {
		return 0, fmt.Errorf("%v: %s", err, clipReply(out))
	}
	m := parcelPairRe.FindStringSubmatch(out)
	if m == nil {
		return 0, fmt.Errorf("unexpected reply: %s", clipReply(out))
	}
	if m[1] != "00000000" {
		return 0, fmt.Errorf("binder status 0x%s", m[1])
	}
	v, err := strconv.ParseUint(m[2], 16, 32)
	if err != nil {
		return 0, fmt.Errorf("bad value 0x%s", m[2])
	}
	return int(v), nil
}

func touchModeSet(mode, val int) error {
	out, err := touchServiceCall("9", "i32", strconv.Itoa(touchFeatureTouchID), "i32", strconv.Itoa(mode), "i32", strconv.Itoa(val))
	if err != nil {
		return fmt.Errorf("%v: %s", err, clipReply(out))
	}
	// A successful setModeValue returns a two-word all-zero parcel. Error replies are long parcels with an exception string.
	m := parcelPairRe.FindStringSubmatch(out)
	if m == nil || m[1] != "00000000" || m[2] != "00000000" {
		return fmt.Errorf("unexpected reply: %s", clipReply(out))
	}
	return nil
}

func touchRateGet() (int, error)   { return touchModeGet(touchFeatureReportRateMode) }
func touchRateSet(hz int) error    { return touchModeSet(touchFeatureReportRateMode, hz) }
func touchDynamicSet(on int) error { return touchModeSet(touchFeatureDynamicRateMode, on) }

func touchRateState() (orig, target, origDyn int, ok bool) {
	l := lines(state + "/touchrate.list")
	if len(l) == 0 {
		return 0, 0, -1, false
	}
	f := strings.Split(l[len(l)-1], "|")
	if len(f) < 2 {
		return 0, 0, -1, false
	}
	o, e1 := strconv.Atoi(f[0])
	t, e2 := strconv.Atoi(f[1])
	if e1 != nil || e2 != nil {
		return 0, 0, -1, false
	}
	d := -1
	if len(f) >= 3 {
		if v, err := strconv.Atoi(f[2]); err == nil {
			d = v
		}
	}
	return o, t, d, true
}

func scanTouchRate() {
	p("")
	p("[3d] Touch report rate (TW_TOUCH_RATE=%s)", cf("TW_TOUCH_RATE"))
	if !on("TWEAKS") || !on("TW_TOUCH_RATE") {
		p("  off")
		return
	}
	hz := atoi(cf("TW_TOUCH_RATE_HZ"))
	if !touchReportRates[hz] {
		p("    invalid TW_TOUCH_RATE_HZ=%s (use 135, 240 or 300), skipped", cf("TW_TOUCH_RATE_HZ"))
		return
	}
	cur, err := touchRateGet()
	if err != nil {
		p("  TouchFeature HAL unavailable: %v", err)
		return
	}
	p("  report rate: %d -> %d Hz (Xiaomi TouchFeature HAL mode 1011; normal 135, game 240, game super 300; dynamic mode off)", cur, hz)
}

func applyTouchRate() {
	if !on("TWEAKS") || !on("TW_TOUCH_RATE") {
		return
	}
	hz := atoi(cf("TW_TOUCH_RATE_HZ"))
	if !touchReportRates[hz] {
		out("touch rate: invalid TW_TOUCH_RATE_HZ=%s (use 135, 240 or 300), skipped", cf("TW_TOUCH_RATE_HZ"))
		return
	}
	cur, err := touchRateGet()
	if err != nil {
		out("touch rate: Xiaomi TouchFeature HAL unavailable (%v), skipped", err)
		return
	}
	orig := cur
	if !touchReportRates[orig] {
		// The HAL readback is unreliable once a rate has been forced (it can report 1 or a near-target value).
		orig = 135
		out("touch rate: HAL reported %d Hz, assuming stock 135 Hz for restore", cur)
	}
	dyn, derr := touchModeGet(touchFeatureDynamicRateMode)
	if derr != nil {
		dyn = 0
	}
	if dyn != 0 {
		if err := touchDynamicSet(0); err != nil {
			out("touch rate: disabling dynamic report rate failed (%v)", err)
		}
	}
	if err := touchRateSet(hz); err != nil {
		out("touch rate: set %d Hz failed (%v), left at %d Hz", hz, err, orig)
		return
	}
	appendLine(state+"/touchrate.list", fmt.Sprintf("%d|%d|%d", orig, hz, dyn))
	if orig == hz {
		out("touch rate: report rate set to %d Hz (HAL read %d)", hz, cur)
	} else {
		out("touch rate: report rate %d -> %d Hz", orig, hz)
	}
}

func revertTouchRate() {
	orig, _, origDyn, ok := touchRateState()
	if !ok {
		return
	}
	if origDyn >= 0 {
		if err := touchDynamicSet(origDyn); err != nil {
			out("touch rate: restore dynamic mode %d failed (%v)", origDyn, err)
		}
	}
	if err := touchRateSet(orig); err != nil {
		out("touch rate: restore to %d Hz failed (%v)", orig, err)
		return
	}
	out("touch rate: report rate restored to %d Hz", orig)
}

// touchRateEnforce is called by mttd while the screen is on. The HAL report-rate readback cannot be trusted
// (it can report 1 or a near-target value while another rate is active), so always write the target and only
// read the reliable 0/1 dynamic flag to decide whether to turn mode 1085 off and whether to log a re-apply.
func touchRateEnforce(hz int) (changed bool, err error) {
	dyn, err := touchModeGet(touchFeatureDynamicRateMode)
	if err != nil {
		dyn = 0 // still try to write the rate below
	}
	if dyn != 0 {
		if err := touchDynamicSet(0); err != nil {
			return false, err
		}
	}
	if err := touchRateSet(hz); err != nil {
		return dyn != 0, err
	}
	return dyn != 0, nil
}

func checkTouchRate() (checked, bad int, msg string) {
	_, target, _, ok := touchRateState()
	if !ok {
		return 0, 0, ""
	}
	cur, err := touchRateGet()
	if err != nil {
		return 0, 0, ""
	}
	// Some HAL/daemon states report a non-standard value while the rate is active; only flag a known conflicting rate.
	if touchReportRates[cur] && cur != target {
		return 1, 1, fmt.Sprintf("report rate is %d Hz, expected %d Hz", cur, target)
	}
	return 1, 0, ""
}
