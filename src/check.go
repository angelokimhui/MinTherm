package main

// "mttd check": re-reads everything apply changed and reports what another daemon has put back.
// Sources: zones.list, targets.list, expect.list (node|val, prop:NAME|val, set:ns/key|val), tw_services.list, chmod.list.

import "strings"

func cmdCheck() int {
	if !isApplied() {
		p("Not applied this boot, nothing to check.")
		return 0
	}
	bad, total := 0, 0
	flag := func(group, f string, a ...any) {
		bad++
		m := group + ": " + sprintf(f, a...)
		p("  OVERRIDDEN  %s", m)
		logl("WARN", "check: %s", m)
	}
	ok := func() { total++ }
	grp := func(name string, n0, b0 int) {
		if total-n0 > 0 || bad-b0 > 0 {
			st := "all in place"
			if bad > b0 {
				st = sprintf("%d overridden", bad-b0)
			}
			p("[%s] %d checked, %s", name, total-n0+(bad-b0), st)
		}
	}
	e := newEngine()
	total0 := func() (int, int) { return total, bad }
	_ = e

	n0, b0 := total0()
	if mttdAlive() {
		ok()
	} else if exists(state+"/mttd.conf") || exists(state+"/targets.list") || balOK() {
		flag("service", "mttd is not running (balance_mode sync and watchdog are stopped)")
	}
	grp("service", n0, b0)

	n0, b0 = total0()
	for _, l := range lines(state + "/zones.list") {
		f := splitLine(l)
		if len(f) < 2 {
			continue
		}
		if c := readTrim(f[0] + "/mode"); c == "disabled" {
			ok()
		} else {
			flag("BCL zone", "%s (%s) is '%s', expected disabled", f[0][strings.LastIndexByte(f[0], '/')+1:], f[1], c)
		}
	}
	grp("BCL zones", n0, b0)

	n0, b0 = total0()
	seen := map[string]bool{}
	chk := func(node, want string) {
		if seen[node] {
			return
		}
		seen[node] = true
		cur := readTrim(node)
		if nz(cur) == nz(want) {
			ok()
		} else {
			flag("node", "%s expected %s, now %s", strings.TrimPrefix(node, conf["sys"]+"/"), want, cur)
		}
	}
	exp := map[string]string{}
	var order []string
	for _, l := range append(lines(state+"/targets.list"), lines(state+"/expect.list")...) {
		f := strings.SplitN(l, "|", 2)
		if len(f) == 2 {
			if _, ok := exp[f[0]]; !ok {
				order = append(order, f[0])
			}
			exp[f[0]] = f[1]
		}
	}
	for _, k := range order {
		switch {
		case strings.HasPrefix(k, "prop:"):
		case strings.HasPrefix(k, "set:"):
		default:
			chk(k, exp[k])
		}
	}
	grp("kernel nodes", n0, b0)

	n0, b0 = total0()
	for _, k := range order {
		if !strings.HasPrefix(k, "prop:") {
			continue
		}
		name := k[5:]
		if cur, had := propGet(name); had && cur == exp[k] {
			ok()
		} else {
			flag("property", "%s expected %s, now %s", name, exp[k], cur)
		}
	}
	grp("properties", n0, b0)

	n0, b0 = total0()
	for _, k := range order {
		if !strings.HasPrefix(k, "set:") {
			continue
		}
		r := k[4:]
		i := strings.IndexByte(r, '/')
		if i < 0 {
			continue
		}
		cur, _ := sh("settings", "get", r[:i], r[i+1:])
		if cur == exp[k] {
			ok()
		} else {
			flag("setting", "%s expected %s, now %s", r, exp[k], cur)
		}
	}
	grp("settings", n0, b0)

	n0, b0 = total0()
	for _, l := range lines(state + "/tw_services.list") {
		f := splitLine(l)
		if st := svcState(f[0]); st == "running" {
			flag("service", "%s was stopped by the module but is running again", f[0])
		} else {
			ok()
		}
	}
	grp("stopped services", n0, b0)

	n0, b0 = total0()
	for _, l := range lines(state + "/chmod.list") {
		f := splitLine(l)
		if st, err := osStat(f[0]); err == nil {
			if st.Mode().Perm() == 0444 {
				ok()
			} else {
				flag("lock", "%s is %o, expected 444 (a root daemon chmod'ed it)", strings.TrimPrefix(f[0], conf["sys"]+"/"), st.Mode().Perm())
			}
		}
	}
	grp("node locks", n0, b0)

	n0, b0 = total0()
	if on("TW_IRQ_SPREAD") {
		irqSetup()
		for _, e := range irqResolve() {
			orig, have := irqOrig(e.irq)
			if !have {
				continue
			}
			want := orig
			if irqScreenOn() {
				want = e.cpu
			}
			if cur := readTrim(irqAff(e.irq)); cur == want {
				ok()
			} else {
				flag("irq", "%s (irq %d) is on cpu %s, expected %s", e.name, e.irq, cur, want)
			}
		}
	}
	grp("irq spread", n0, b0)

	n0, b0 = total0()
	if checked, bad, msg := checkTouchRate(); checked > 0 {
		for i := 0; i < checked-bad; i++ {
			ok()
		}
		if bad > 0 {
			flag("touch rate", "%s", msg)
		}
	}
	grp("touch rate", n0, b0)

	n0, b0 = total0()
	if on("PERF_MAX_FREQ") && exists(state+"/perf.list") {
		for _, l := range lines(state + "/perf.list") {
			f := splitLine(l)
			if len(f) < 2 || f[0] == "" {
				continue
			}
			if !isMountPointInit(f[0]) {
				flag("perf HAL config", "%s is not bind-mounted", f[0])
				continue
			}
			if len(f) > 2 {
				if cur, err := inInitOut("cat", f[0]); err != nil || sha256Hex([]byte(cur)) != f[2] {
					flag("perf HAL config", "%s content differs from the patched copy", f[0])
					continue
				}
			}
			ok()
		}
		if svc := perfServiceName(); svcState(svc) != "running" {
			flag("perf HAL config", "%s is not running", svc)
		} else {
			ok()
		}
	}
	grp("perf HAL config", n0, b0)

	if balOK() {
		p("[sconfig] balance_mode=%s sconfig=%s (the service decides this from balance_mode, screen, call)", rdv(balNode), rdv(scNode))
	}
	if bad == 0 {
		p("Check: %d item(s), nothing was overridden.", total)
		note("check: %d item(s), nothing overridden", total)
	} else {
		p("Check: %d item(s), %d overridden by something else. Watchdog nodes are put back by the service; others stay until you re-apply (mttd revert; mttd apply).", total+bad, bad)
	}
	return bad
}

func inList(p, v string) bool {
	for _, l := range lines(p) {
		if l == v {
			return true
		}
	}
	return false
}
