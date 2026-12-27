// mttd: event-driven sconfig watcher for the Minimal Thermal Tweak module.
// Decision order: phone call > screen off > balance_mode map.
// Also runs the drift watchdog (re-sets the nodes listed in state/targets.list) and the "call" / "screen" diagnostics.
// Usage: mttd <conf file> [call|screen]. The conf is key=value lines written by mtt.sh (write_mttd_conf).
// Without a command it runs as the service and exits on SIGTERM/SIGINT or when the state dir loses its
// "applied" or "mttd.pid" file. Porting map from the old shell code: see src/README.md.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type cfg map[string]string

func (c cfg) s(k, d string) string {
	if v, ok := c[k]; ok && v != "" {
		return v
	}
	return d
}
func (c cfg) i(k string, d int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(c[k])); err == nil {
		return v
	}
	return d
}

var (
	conf                                      cfg
	state, logPath                            string
	balNode, scNode, scrNode, usbNode, procfs string
	balMap                                    = map[string]string{}
	callMode, callSc, callPoll                int
	scrOff                                    int
	lock                                      bool
	inCall                                    bool
	prev                                      string
	hasPrev                                   bool
	lastDump                                  time.Time
)

var (
	balOn       bool
	wdOn        bool
	wdScr       bool // keep watching while the screen is off
	wdIv, wdMax int
	touchRateHz int // >0: re-apply this report rate while the screen is on
)

func logf(f string, a ...any) { logl("INFO", f, a...) }

// logl writes one log line with a level (INFO, WARN, ERROR, FAIL).
func logl(lv, f string, a ...any) {
	rotateLog() // the service runs for days, so trimming only at apply is not enough
	fh, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644)
	if err != nil {
		return
	}
	defer fh.Close()
	fmt.Fprintf(fh, "%s %s %s\n", time.Now().Format("2006-01-02 15:04:05"), lv, fmt.Sprintf(f, a...))
}

func rdv(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

func load(p string) cfg {
	c := cfg{}
	fh, err := os.Open(p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mttd: cannot read", p)
		os.Exit(2)
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		l := sc.Text()
		if i := strings.IndexByte(l, '='); i > 0 && l[0] != '#' {
			c[l[:i]] = l[i+1:]
		}
	}
	return c
}

func dumpsys(args ...string) string {
	out, _ := exec.Command("dumpsys", args...).Output()
	return string(out)
}

// updateCall refreshes inCall; returns true when it changed.
func updateCall() bool {
	o := dumpsys("telephony.registry")
	seen, off := false, false
	for _, l := range strings.Split(o, "\n") {
		if i := strings.Index(l, "mCallState="); i >= 0 && i+11 < len(l) && l[i+11] >= '0' && l[i+11] <= '9' {
			seen = true
			if l[i+11] == '2' {
				off = true
			}
		}
	}
	if !seen || off == inCall {
		return false
	}
	inCall = off
	logf("call state: %s", map[bool]string{true: "in call", false: "no call"}[off])
	return true
}

func decide() (target, why string, ovr bool) {
	if callMode == 1 && inCall {
		return strconv.Itoa(callSc), "phone call", true
	}
	if scrOff >= 0 && screenOff() {
		return strconv.Itoa(scrOff), "screen off", true
	}
	bv := rdv(balNode)
	return balMap[bv], "balance_mode=" + bv, false
}

func sync() {
	t, why, ovr := decide()
	cur := rdv(scNode)
	if ovr {
		if !hasPrev {
			prev, hasPrev = cur, true
		}
	} else if hasPrev {
		if t == "" {
			t = prev
		}
		hasPrev = false
		why += ", override ended"
	}
	if t == "" || t == cur {
		return
	}
	os.Chmod(scNode, 0644)
	if err := os.WriteFile(scNode, []byte(t+"\n"), 0644); err != nil {
		logf("mttd: write sconfig %s failed: %v", t, err)
	}
	if lock {
		os.Chmod(scNode, 0444)
	}
	logf("%s -> sconfig %s -> %s", why, cur, rdv(scNode))
}

// ---- drift watchdog: nodes in state/targets.list are "node|value" lines (first line per node fixes the order, last value wins)
func targets() ([]string, map[string]string) {
	var order []string
	m := map[string]string{}
	b, err := os.ReadFile(state + "/targets.list")
	if err != nil {
		return nil, m
	}
	for _, l := range strings.Split(string(b), "\n") {
		if i := strings.IndexByte(l, '|'); i > 0 {
			k, v := l[:i], l[i+1:]
			if _, ok := m[k]; !ok {
				order = append(order, k)
			}
			m[k] = v
		}
	}
	return order, m
}

// watchTick re-sets drifted nodes; reports whether any drifted and whether there is anything to watch.
func watchTick() (drift, any bool) {
	order, m := targets()
	for _, k := range order {
		any = true
		cur, err := os.ReadFile(k)
		if err != nil {
			continue
		}
		if strings.Join(strings.Fields(string(cur)), " ") == strings.Join(strings.Fields(m[k]), " ") {
			continue
		}
		os.WriteFile(k, []byte(m[k]+"\n"), 0644)
		drift = true
		logf("watchdog: re-set %s (was %s)", k, strings.TrimSpace(string(cur)))
	}
	return
}

// ---- diagnostics (read only)
func diagCall() {
	fmt.Println("Call check (read only, nothing is changed)")
	fmt.Printf("  CALL_MODE=%d  CALL_SCONFIG=%d  CALL_POLL=%ds\n", callMode, callSc, callPoll)
	fmt.Println("  telephony.registry call state lines:")
	n, off := 0, false
	for _, l := range strings.Split(dumpsys("telephony.registry"), "\n") {
		if i := strings.Index(l, "mCallState="); i >= 0 {
			if n < 8 {
				fmt.Println("   ", strings.TrimSpace(l))
			}
			n++
			if i+11 < len(l) && l[i+11] == '2' {
				off = true
			}
		}
	}
	if n == 0 {
		fmt.Println("  decision: no mCallState line found, the check cannot tell (dumpsys missing or format changed)")
	} else {
		fmt.Printf("  decision: %s\n", map[bool]string{true: "IN CALL", false: "no call"}[off])
	}
	fmt.Printf("  sconfig now: %s\n", rdv(scNode))
}

// screenOff: screen_state reads 0. Right after boot the node can read 0 while the screen is on, until the framework first writes it, so a 0 is
// trusted only once the node has shown another value since this service started, or when Android itself says the device is asleep (asked at
// most every 30 s while the node is not trusted yet; if the answer is unknown the screen counts as on).
var (
	scrTrust  bool
	scrAsk    time.Time
	scrAsleep bool
)

func screenOff() bool {
	if scrNode == "" {
		return false
	}
	v := rdv(scrNode)
	if v != "0" {
		if v != "" {
			scrTrust = true
		}
		return false
	}
	if scrTrust {
		return true
	}
	if time.Since(scrAsk) > 30*time.Second {
		scrAsk = time.Now()
		w := wakefulness()
		scrAsleep = strings.Contains(w, "wakefulness=Asleep") || strings.Contains(w, "wakefulness=Dozing")
	}
	return scrAsleep
}

// inotify reader shared by the balance nodes and watchdog targets: each watch descriptor
// has a kind mask (1 = balance/sconfig logic, 2 = watchdog). Events are only delivered for writes made from user space.
func readEvents(fd int, kinds map[int]int, bal, wd chan<- struct{}) {
	buf := make([]byte, 8192)
	for {
		n, err := syscall.Read(fd, buf)
		if err != nil || n <= 0 {
			if err == syscall.EINTR {
				continue
			}
			return
		}
		for off := 0; off+16 <= n; {
			w := int(int32(uint32(buf[off]) | uint32(buf[off+1])<<8 | uint32(buf[off+2])<<16 | uint32(buf[off+3])<<24))
			l := int(buf[off+12]) | int(buf[off+13])<<8 | int(buf[off+14])<<16 | int(buf[off+15])<<24
			if off+16+l > n {
				break
			}
			k := kinds[w]
			if k&1 != 0 && bal != nil {
				select {
				case bal <- struct{}{}:
				default:
				}
			}
			if k&2 != 0 && wd != nil {
				select {
				case wd <- struct{}{}:
				default:
				}
			}
			off += 16 + l
		}
	}
}

// ---- screen test: shows what screen_state does when the screen is switched, whether inotify reports it, and what Android says
func wakefulness() string {
	o := dumpsys("power")
	w, d := "?", "?"
	for _, l := range strings.Split(o, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "mWakefulness=") && w == "?" {
			w = strings.TrimPrefix(l, "mWakefulness=")
		}
		if strings.HasPrefix(l, "Display Power: state=") && d == "?" {
			d = strings.TrimPrefix(l, "Display Power: state=")
		}
	}
	return "wakefulness=" + w + " display=" + d
}

func diagScreen(secs int) {
	lp := state + "/screentest.log"
	lf, _ := os.OpenFile(lp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	say := func(f string, a ...any) {
		l := time.Now().Format("15:04:05.000") + "  " + fmt.Sprintf(f, a...)
		fmt.Println(l)
		if lf != nil {
			fmt.Fprintln(lf, l)
			lf.Sync()
		}
	}
	if scrNode == "" || rdv(scrNode) == "" {
		say("screen_state node %q not found or unreadable - nothing to test", scrNode)
		return
	}
	// keep the CPU awake while the screen is off, so timing is real (best effort, released at the end)
	if os.WriteFile("/sys/power/wake_lock", []byte("mttd-screentest"), 0200) == nil {
		defer os.WriteFile("/sys/power/wake_unlock", []byte("mttd-screentest"), 0200)
	}
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if err != nil {
		say("inotify init failed: %v", err)
		return
	}
	evc := make(chan struct{}, 16)
	if wd, err := syscall.InotifyAddWatch(fd, scrNode, syscall.IN_MODIFY|syscall.IN_CLOSE_WRITE); err != nil {
		say("inotify watch on %s failed: %v", scrNode, err)
	} else {
		go readEvents(fd, map[int]int{wd: 1}, evc, make(chan struct{}, 1))
	}
	say("screen test for %ds on %s (start value %s). Switch the screen off and on with the power button, a few times, a few seconds apart.", secs, scrNode, rdv(scrNode))
	type tr struct {
		val, wake string
		event     bool
		at        time.Time
	}
	var trs []tr
	last := rdv(scrNode)
	lastEv := time.Time{}
	end := time.After(time.Duration(secs) * time.Second)
	tk := time.NewTicker(300 * time.Millisecond)
	defer tk.Stop()
	for done := false; !done; {
		select {
		case <-evc:
			lastEv = time.Now()
			say("inotify event: screen_state=%s", rdv(scrNode))
		case <-tk.C:
			if v := rdv(scrNode); v != last {
				now := time.Now()
				time.Sleep(250 * time.Millisecond) // let a late event arrive
				select {
				case <-evc:
					lastEv = time.Now()
					say("inotify event: screen_state=%s", rdv(scrNode))
				default:
				}
				ev := !lastEv.IsZero() && now.Sub(lastEv) < 1500*time.Millisecond && lastEv.After(now.Add(-1500*time.Millisecond))
				w := wakefulness()
				say("poll saw screen_state %s -> %s   inotify event: %v   Android: %s", last, v, ev, w)
				trs = append(trs, tr{v, w, ev, now})
				last = v
			}
		case <-end:
			done = true
		}
	}
	say("---- result")
	if len(trs) == 0 {
		say("screen_state never changed. Either the screen was not switched, or this node does not follow the screen.")
		return
	}
	off0, offOK, on1, onOK := 0, 0, 0, 0
	evs := 0
	for _, t := range trs {
		asleep := strings.Contains(t.wake, "wakefulness=Asleep") || strings.Contains(t.wake, "wakefulness=Dozing") || strings.Contains(t.wake, "display=OFF")
		awake := strings.Contains(t.wake, "wakefulness=Awake") || strings.Contains(t.wake, "display=ON")
		if t.event {
			evs++
		}
		if asleep {
			off0++
			if t.val == "0" {
				offOK++
			}
		} else if awake {
			on1++
			if t.val != "0" {
				onOK++
			}
		}
	}
	say("changes seen: %d, with an inotify event: %d", len(trs), evs)
	switch {
	case off0 == 0 && on1 == 0:
		say("could not read the Android screen state (dumpsys power); compare the values above by hand")
	case offOK == off0 && onOK == on1:
		say("screen_state=0 matches screen OFF, any other value matches screen on: SCREEN_OFF_SCONFIG and the watchdog pause are right")
	default:
		say("screen_state does NOT line up with Android's screen state (off: %d/%d gave 0, on: %d/%d gave non-0): do not rely on the screen-off override or the pause", offOK, off0, onOK, on1)
	}
	if evs == len(trs) {
		say("inotify reports every change: the watchdog resumes straight away when the screen turns on")
	} else {
		say("inotify missed %d of %d change(s): the node is probably changed by the kernel. The watchdog then resumes at its next wake-up (any balance/usb/call event, or a restart), not instantly", len(trs)-evs, len(trs))
	}
}

func alive() bool {
	if _, err := os.Stat(state + "/applied"); err != nil {
		return false
	}
	_, err := os.Stat(state + "/mttd.pid")
	return err == nil
}

func setGlobals() {
	irqSetup()
	fullHzMode = conf.i("full_hz_mode", -1)
	fullHzInterval = conf.i("full_hz_interval", 15)
	state = conf.s("state", ".")
	logPath = conf.s("log", state+"/mtt.log")
	balNode, scNode = conf.s("bal_node", ""), conf.s("sc_node", "")
	scrNode, usbNode = conf.s("scr_node", ""), conf.s("usb_node", "")
	procfs = conf.s("procfs", "/proc")
	for _, kv := range strings.Split(conf.s("map", "1:6,2:6,3:1"), ",") {
		if p := strings.SplitN(kv, ":", 2); len(p) == 2 {
			balMap[p[0]] = p[1]
		}
	}
	callMode, callSc, callPoll = conf.i("call_mode", 0), conf.i("call_sconfig", 5), conf.i("call_poll", 10)
	scrOff = conf.i("screen_off_sconfig", -1)
	lock = conf.i("lock", 0) == 1
	if callPoll < 1 {
		callPoll = 10
	}
	wdOn = conf.i("watchdog", 0) == 1
	touchRateHz = conf.i("touch_rate_hz", 0)
	if _, _, _, ok := touchRateState(); !ok {
		touchRateHz = 0
	}
	wdScr = conf.i("watch_screen_off", 0) == 1
	wdIv, wdMax = conf.i("watch_interval", 10), conf.i("watch_max_interval", 60)
	if wdIv < 1 {
		wdIv = 10
	}
	if wdMax < wdIv {
		wdMax = wdIv
	}
}

func main() {
	if len(os.Args) >= 2 && isCLI(os.Args[1]) {
		os.Exit(cli(os.Args[1:]))
	}
	if len(os.Args) < 2 || len(os.Args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: mttd <conf> [call|screen [seconds]]")
		os.Exit(2)
	}
	conf = load(os.Args[1])
	setGlobals()
	if len(os.Args) >= 3 {
		switch os.Args[2] {
		case "screen":
			secs := 40
			if len(os.Args) == 4 {
				if n, err := strconv.Atoi(os.Args[3]); err == nil && n > 0 && n <= 600 {
					secs = n
				}
			}
			diagScreen(secs)
		case "call":
			diagCall()
		case "engine":
			if len(os.Args) < 4 {
				os.Exit(2)
			}
			os.Exit(runEngine(os.Args[3]))
		default:
			os.Exit(2)
		}
		return
	}
	balOn = balNode != "" && scNode != ""
	hzOn := fullHzMode >= 0
	if !balOn && !wdOn && !hzOn {
		os.Exit(2)
	}
	os.WriteFile(state+"/mttd.pid", []byte(strconv.Itoa(os.Getpid())+"\n"), 0644)

	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if err != nil {
		logf("mttd: inotify init failed: %v", err)
		os.Exit(1)
	}
	var watched []string
	kinds := map[int]int{}
	add := func(p string, kind int) {
		if p == "" {
			return
		}
		if w, err := syscall.InotifyAddWatch(fd, p, syscall.IN_MODIFY|syscall.IN_CLOSE_WRITE); err == nil {
			kinds[w] |= kind
			if kind&1 != 0 {
				watched = append(watched, filepath.Base(p))
			}
		}
	}
	if balOn {
		for _, p := range []string{balNode, scNode, scrNode, usbNode} {
			add(p, 1)
		}
	}
	nTargets := 0
	if wdOn {
		order, _ := targets()
		for _, p := range order {
			add(p, 2)
		}
		nTargets = len(order)
		if !wdScr {
			add(scrNode, 2) // screen on/off wakes the watchdog
		}
	}
	if irqOn {
		add(scrNode, 2)
	}
	if hzOn {
		add(scrNode, 2) // screen on re-applies 120Hz at once
	}
	if touchRateHz > 0 {
		add(scrNode, 2) // screen on re-checks the touch report rate at once
	}
	ev := make(chan struct{}, 1)
	wev := make(chan struct{}, 1)
	go readEvents(fd, kinds, ev, wev)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	logf("balsync: mttd native watcher started, watching %s (call %ds, pid %d)", strings.Join(watched, ", "), callPoll, os.Getpid())

	if balOn && callMode == 1 {
		updateCall()
	}
	if balOn {
		sync()
	}
	irqFollow()
	callT := time.NewTimer(time.Duration(callPoll) * time.Second)
	if callMode != 1 || !balOn {
		callT.Stop()
	}
	hzT := time.NewTimer(fullHzSettle)
	if !hzOn {
		hzT.Stop()
	}
	hzWasOff, hzBlind := false, false
	var hz holder // zero value: watch for the unlock first
	// hzSync follows the screen: apply as soon as it comes on, then let the holder watch for the unlock.
	hzSync := func() {
		if !hzOn {
			return
		}
		if screenOff() {
			hzWasOff = true
			hzT.Stop()
		} else if hzWasOff {
			hzWasOff = false
			sfMode(fullHzMode)
			hz.screenOn()
			hzT.Reset(fullHzFirst)
			logf("120Hz: screen on, re-applied")
		}
	}
	hzSync()
	touchRateSync := func() {
		if touchRateHz <= 0 || screenOff() {
			return
		}
		changed, err := touchRateEnforce(touchRateHz)
		if err != nil {
			logf("touch rate: re-apply failed: %v", err)
		} else if changed {
			logf("touch rate: re-applied %d Hz (dynamic rate was on)", touchRateHz)
		}
	}
	trT := time.NewTicker(5 * time.Second)
	if touchRateHz <= 0 {
		trT.Stop()
	}
	wdT := time.NewTimer(time.Hour)
	wdT.Stop()
	wdEvT := time.NewTimer(time.Hour) // debounce for watchdog events
	wdEvT.Stop()
	wdCur := wdIv
	wdActive := false
	wdWasPaused, wdDead := false, false
	var wdMute time.Time
	wdWin, wdFix := time.Now(), 0
	// wdRun checks the targets once and moves the timer: back to the short interval after a fix, longer while all is quiet.
	wdRun := func() {
		drift, any := watchTick()
		if drift {
			wdCur = wdIv
			if wdWin2 := time.Since(wdWin); wdWin2 > 10*time.Second {
				wdWin, wdFix = time.Now(), 0
			}
			if wdFix++; wdFix > 10 {
				wdMute = time.Now().Add(30 * time.Second)
				logf("watchdog: nodes keep being rewritten, ignoring events for 30s (timer checks go on)")
			}
		} else if wdCur*2 > wdMax {
			wdCur = wdMax
		} else {
			wdCur *= 2
		}
		if any {
			wdT.Reset(time.Duration(wdCur) * time.Second)
		} else {
			wdActive, wdDead = false, true
			logf("watchdog: nothing to watch, stopped")
		}
	}
	// wdSync follows the screen: no watchdog while it is off (unless WATCH_SCREEN_OFF=1), one check when it comes back.
	wdSync := func() {
		if !wdOn || nTargets == 0 || wdDead {
			return
		}
		off := !wdScr && screenOff()
		switch {
		case off && wdActive:
			wdActive, wdWasPaused = false, true
			wdT.Stop()
			wdEvT.Stop()
			logf("watchdog: screen off, paused")
		case !off && !wdActive:
			wdActive, wdCur = true, wdIv
			if wdWasPaused {
				logf("watchdog: screen on, resumed")
			}
			wdRun()
		}
	}
	if wdOn {
		src := "inotify on " + strconv.Itoa(nTargets) + " node(s), timer " + strconv.Itoa(wdIv) + "s backing off to " + strconv.Itoa(wdMax) + "s"
		if !wdScr {
			src += ", paused while the screen is off"
		}
		logf("watchdog: running in mttd (%s)", src)
		wdSync()
	}
	writes := 0
	win := time.Now()
	scrT := time.NewTicker(30 * time.Second)
	defer scrT.Stop()
	for {
		select {
		case <-hup:
			sync()
		case <-hzT.C:
			if !alive() {
				os.Remove(state + "/mttd.pid")
				return
			}
			if screenOff() {
				hzWasOff = true
				continue
			}
			locked, known := false, true
			if hz.phase == hzLocked {
				locked, known = keyguardShowing(dumpsys("window", "policy"))
			}
			if !known && !hzBlind {
				hzBlind = true
				logl("WARN", "120Hz: lock state not readable, re-applying on a timer instead")
			}
			was := hz.phase
			apply, next := hz.tick(locked, known, time.Duration(fullHzInterval)*time.Second)
			if apply {
				sfMode(fullHzMode)
				if was == hzLocked && known {
					logf("120Hz: unlocked, re-applied")
				}
			}
			if next > 0 {
				hzT.Reset(next)
			}
		case <-sig:
			os.Remove(state + "/mttd.pid")
			return
		case <-ev:
			if !alive() {
				os.Remove(state + "/mttd.pid")
				return
			}
			if time.Since(win) > 10*time.Second {
				win, writes = time.Now(), 0
			}
			if writes++; writes > 20 {
				time.Sleep(time.Second) // something keeps rewriting sconfig: back off like the shell loop
			}
			sync()
			hzSync()
		case <-scrT.C:
			if !scrTrust && scrNode != "" && rdv(scrNode) == "0" {
				sync()
				wdSync()
				hzSync()
			}
		case <-callT.C:
			if !alive() {
				os.Remove(state + "/mttd.pid")
				return
			}
			if updateCall() {
				sync()
			}
			if callMode == 1 {
				callT.Reset(time.Duration(callPoll) * time.Second)
			}
		case <-wev:
			if !alive() {
				os.Remove(state + "/mttd.pid")
				return
			}
			wdSync()
			hzSync()
			touchRateSync()
			if wdActive && time.Now().After(wdMute) {
				wdEvT.Reset(150 * time.Millisecond)
			}
		case <-trT.C:
			touchRateSync()
		case <-wdEvT.C:
			if wdActive {
				wdRun()
			}
		case <-wdT.C:
			if !alive() {
				os.Remove(state + "/mttd.pid")
				return
			}
			if wdActive {
				wdRun()
			}
		}
		wdSync()
		irqFollow()
	}
}
