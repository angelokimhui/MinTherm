package main

// Perf HAL CPU max: raise the CPU frequency ceilings in the Perf HAL XML files to the real hardware maxima,
// bind-mount the patched copies over the stock files and restart perf2-hal so libqti-perfd (PerflocksD) reloads them.
// No partition is written; unmount + service restart (revert) or a reboot restores the stock files.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type perfFile struct {
	target string
	kind   string // "perfboost" or "thermalbreak"
}

var (
	rePerfMaxLittle = regexp.MustCompile(`(?i)0x40804000\s*,\s*(?:0x[0-9a-f]+|\d+)`)
	rePerfMaxPrime  = regexp.MustCompile(`(?i)0x40804200\s*,\s*(?:0x[0-9a-f]+|\d+)`)
	reCpu0Freq      = regexp.MustCompile(`cpu0:(\d+)`)
	reCpu6Freq      = regexp.MustCompile(`cpu6:(\d+)`)
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// perfMaxFreq reads the hardware CPU maxima of the little (cpu0) and prime (cpu6) clusters in kHz.
func perfMaxFreq(e *engine) (int, int) {
	rd := func(p string) int {
		b, err := os.ReadFile(p)
		if err != nil {
			return 0
		}
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return n
	}
	read := func(cpu, pol string) int {
		if v := rd(e.sys + "/devices/system/cpu/" + cpu + "/cpufreq/cpuinfo_max_freq"); v > 0 {
			return v
		}
		if v := rd(e.sys + "/devices/system/cpu/cpufreq/policy" + pol + "/cpuinfo_max_freq"); v > 0 {
			return v
		}
		return 0
	}
	little, prime := read("cpu0", "0"), read("cpu6", "6")
	if little <= 0 {
		little = 3532800
	}
	if prime <= 0 {
		prime = 4320000
	}
	return little, prime
}

// patchPerfBoost raises every CPUBOOST_MAX_FREQ pair for the little (0x40804000) and prime (0x40804200) cluster.
// The XML uses MHz for these two resources; the prime max is exact (4320), the little max is rounded up (3533) so
// the kernel clamps it to 3532800 rather than round down to another OPP.
func patchPerfBoost(data []byte, littleKHz, primeKHz int) ([]byte, int) {
	littleMHz := (littleKHz + 999) / 1000
	primeMHz := (primeKHz + 999) / 1000
	n := 0
	out := rePerfMaxLittle.ReplaceAllFunc(data, func([]byte) []byte {
		n++
		return []byte(fmt.Sprintf("0x40804000, %d", littleMHz))
	})
	out = rePerfMaxPrime.ReplaceAllFunc(out, func([]byte) []byte {
		n++
		return []byte(fmt.Sprintf("0x40804200, %d", primeMHz))
	})
	return out, n
}

// patchThermalBreak raises the near-maximum PerfBreak targets (cpu0/cpu6) in thermalbreakboostconfig.xml (kHz).
func patchThermalBreak(data []byte, littleKHz, primeKHz int) ([]byte, int) {
	n := 0
	out := reCpu0Freq.ReplaceAllFunc(data, func(m []byte) []byte {
		v, _ := strconv.Atoi(strings.TrimPrefix(string(m), "cpu0:"))
		if v >= 3000000 && v < littleKHz {
			n++
			return []byte("cpu0:" + strconv.Itoa(littleKHz))
		}
		return m
	})
	out = reCpu6Freq.ReplaceAllFunc(out, func(m []byte) []byte {
		v, _ := strconv.Atoi(strings.TrimPrefix(string(m), "cpu6:"))
		if v >= 4000000 && v < primeKHz {
			n++
			return []byte("cpu6:" + strconv.Itoa(primeKHz))
		}
		return m
	})
	return out, n
}

func perfHalTargets() []perfFile {
	cands := []perfFile{
		{"/data/vendor/thermal/config/thermalbreakboostconfig.xml", "thermalbreak"},
		{"/vendor/etc/perf/perfboostsconfig.xml", "perfboost"},
		{"/vendor/etc/perf/thermalbreakboostconfig.xml", "thermalbreak"},
		{"/odm/etc/thermalbreakboostconfig.xml", "thermalbreak"},
		{"/odm/etc/perfboostsconfig.xml", "perfboost"},
	}
	var r []perfFile
	for _, c := range cands {
		if exists(c.target) {
			r = append(r, c)
		}
	}
	return r
}

func perfServiceName() string {
	for _, n := range []string{"perf2-hal-1-0", "vendor.qti.hardware.perf2-hal-service"} {
		if svcState(n) != "" {
			return n
		}
	}
	return "perf2-hal-1-0"
}

func inInitOut(name string, args ...string) (string, error) {
	if nsOK {
		args = append([]string{"-t", "1", "-m", "--", name}, args...)
		name = "nsenter"
	}
	b, err := exec.Command(name, args...).Output()
	return string(b), err
}

func mountPerfBind(target, src string) error {
	if err := inInit("mount", "--bind", src, target); err == nil {
		return nil
	}
	return inInit("mount", "-o", "bind", src, target)
}

func isMountPointInit(target string) bool {
	b, err := os.ReadFile("/proc/1/mountinfo")
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) > 4 && f[4] == target {
			return true
		}
	}
	return false
}

func unmountPerfHal() int {
	n := 0
	for _, l := range lines(state + "/perf.list") {
		f := splitLine(l)
		if len(f) < 1 || f[0] == "" {
			continue
		}
		if !isMountPointInit(f[0]) {
			continue
		}
		if err := inInit("umount", f[0]); err != nil {
			inInit("umount", "-l", f[0])
		}
		if !isMountPointInit(f[0]) {
			n++
		} else {
			out("perf HAL max: failed to unmount %s", f[0])
		}
	}
	return n
}

func restartSvc(svc string) bool {
	svcStop(svc)
	waitState(svc, "stopped", 5)
	svcStart(svc)
	if !waitState(svc, "running", 10) {
		return false
	}
	time.Sleep(500 * time.Millisecond)
	return svcState(svc) == "running"
}

func applyPerfHal(e *engine) {
	if lite {
		return
	}
	if !on("PERF_MAX_FREQ") {
		out("perf HAL max: off")
		return
	}
	if !nsOK {
		out("perf HAL max: nsenter into init unavailable, skipped")
		return
	}
	little, prime := perfMaxFreq(e)
	targets := perfHalTargets()
	if len(targets) == 0 {
		out("perf HAL max: no Perf HAL config files found, skipped")
		return
	}
	os.RemoveAll(state + "/perf")
	if err := os.MkdirAll(state+"/perf", 0755); err != nil {
		out("perf HAL max: cannot create state/perf: %v", err)
		return
	}
	mounted := 0
	for _, tf := range targets {
		data, err := os.ReadFile(tf.target)
		if err != nil {
			out("perf HAL max: cannot read %s, skipped", tf.target)
			continue
		}
		var patched []byte
		var n int
		if tf.kind == "perfboost" {
			patched, n = patchPerfBoost(data, little, prime)
		} else {
			patched, n = patchThermalBreak(data, little, prime)
		}
		if n == 0 {
			out("perf HAL max: no matching CPU ceilings in %s, skipped", tf.target)
			continue
		}
		src := state + "/perf/" + strings.ReplaceAll(strings.TrimPrefix(tf.target, "/"), "/", "_")
		if err := os.WriteFile(src, patched, 0644); err != nil {
			out("perf HAL max: cannot write %s: %v", src, err)
			continue
		}
		// Best effort: match the stock vendor_file context so the vendor HAL can read the bind-mounted copy.
		exec.Command("chcon", "u:object_r:vendor_configs_file:s0", src).Run()
		if err := mountPerfBind(tf.target, src); err != nil {
			out("perf HAL max: bind mount failed for %s: %v - ROLLING BACK", tf.target, err)
			unmountPerfHal()
			os.Remove(state + "/perf.list")
			os.RemoveAll(state + "/perf")
			return
		}
		appendLine(state+"/perf.list", tf.target+"|"+src+"|"+sha256Hex(patched))
		mounted++
		out("perf HAL max: %s patched %d ceiling(s), bind mounted (cpu0<=%d kHz, cpu6<=%d kHz)", tf.target, n, little, prime)
	}
	if mounted == 0 {
		os.RemoveAll(state + "/perf")
		out("perf HAL max: nothing patched")
		return
	}
	svc := perfServiceName()
	orig := svcState(svc)
	os.WriteFile(state+"/perf_restart.list", []byte(svc+"|"+orig+"\n"), 0644)
	if !restartSvc(svc) {
		out("perf HAL max: %s did not stay up - ROLLING BACK", svc)
		unmountPerfHal()
		os.Remove(state + "/perf.list")
		os.Remove(state + "/perf_restart.list")
		os.RemoveAll(state + "/perf")
		if orig == "running" || orig == "" {
			restartSvc(svc)
		}
		return
	}
	out("perf HAL max: %d config(s) mounted, restarted %s", mounted, svc)
}

func revertPerfHal() {
	if !exists(state+"/perf.list") && !exists(state+"/perf_restart.list") {
		return
	}
	n := unmountPerfHal()
	os.RemoveAll(state + "/perf")
	if exists(state + "/perf_restart.list") {
		for _, l := range lines(state + "/perf_restart.list") {
			f := splitLine(l)
			if len(f) < 2 || f[0] == "" {
				continue
			}
			svc, orig := f[0], f[1]
			if orig == "stopped" {
				svcStop(svc)
				continue
			}
			if !restartSvc(svc) {
				out("perf HAL max: %s did not come back after unmount", svc)
			}
		}
	}
	os.Remove(state + "/perf.list")
	os.Remove(state + "/perf_restart.list")
	out("perf HAL max: unmounted %d config(s), Perf HAL restored", n)
}

func scanPerfHal(e *engine) {
	p("")
	p("[4] Perf HAL CPU max (PERF_MAX_FREQ=%s)", cf("PERF_MAX_FREQ"))
	if !on("PERF_MAX_FREQ") {
		p("  off in config")
		return
	}
	little, prime := perfMaxFreq(e)
	p("  hardware max: cpu0=%d kHz, cpu6=%d kHz", little, prime)
	targets := perfHalTargets()
	if len(targets) == 0 {
		p("  no Perf HAL config files found")
		return
	}
	for _, tf := range targets {
		data, err := os.ReadFile(tf.target)
		if err != nil {
			p("  %s: unreadable (%v)", tf.target, err)
			continue
		}
		var n int
		if tf.kind == "perfboost" {
			_, n = patchPerfBoost(data, little, prime)
		} else {
			_, n = patchThermalBreak(data, little, prime)
		}
		if n == 0 {
			p("  %s: no matching CPU ceilings found", tf.target)
			continue
		}
		p("  %s: %d ceiling(s) raised, bind mount + restart %s", tf.target, n, perfServiceName())
	}
	if nsOK {
		p("  mounts visible to init (nsenter); no partition is written, revert unmounts and restarts the HAL")
	} else {
		p("  WARNING: nsenter into init unavailable, apply will skip this")
	}
}
