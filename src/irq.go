package main

// IRQ spread: while the screen is on, each listed interrupt gets its own CPU (a wide mask would still land on the first CPU of it);
// while the screen is off they go back to their original mask. Ledger: irq.list "irq|original smp_affinity_list".
// The daemon follows screen_state events (no timer); apply sets the first layout, revert restores the originals.

import (
	"os"
	"strconv"
	"strings"
)

var (
	irqOn   bool
	irqSpec []string
	irqLast string
)

type irqEnt struct {
	irq  int
	cpu  string
	name string
}

func irqSetup() {
	irqOn = conf.s("irq_spread", "0") == "1"
	irqSpec = strings.Fields(conf.s("irq_list", ""))
}

// irqResolve turns "name@cpu", "name#k@cpu" (k-th interrupt with that name) and "NUM@cpu" into interrupt numbers.
func irqResolve() []irqEnt {
	type row struct {
		n    int
		text string
	}
	var rows []row
	b, _ := os.ReadFile(procfs + "/interrupts")
	for _, l := range strings.Split(string(b), "\n") {
		i := strings.IndexByte(l, ':')
		if i < 1 {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSpace(l[:i])); err == nil {
			rows = append(rows, row{n, strings.TrimRight(l, " \t")})
		}
	}
	var out []irqEnt
	for _, s := range irqSpec {
		at := strings.LastIndexByte(s, '@')
		if at < 1 || !isNum(s[at+1:]) {
			continue
		}
		key, cpu := s[:at], s[at+1:]
		if isNum(key) {
			out = append(out, irqEnt{atoi(key), cpu, key})
			continue
		}
		nth := 1
		if h := strings.LastIndexByte(key, '#'); h > 0 && isNum(key[h+1:]) {
			nth, key = atoi(key[h+1:]), key[:h]
		}
		c := 0
		for _, r := range rows {
			if strings.HasSuffix(r.text, " "+key) {
				if c++; c == nth {
					out = append(out, irqEnt{r.n, cpu, key})
					break
				}
			}
		}
	}
	return out
}

func irqAff(n int) string { return procfs + "/irq/" + strconv.Itoa(n) + "/smp_affinity_list" }

func irqOrig(n int) (string, bool) {
	for _, l := range lines(state + "/irq.list") {
		f := strings.SplitN(l, "|", 2)
		if len(f) == 2 && f[0] == strconv.Itoa(n) {
			return f[1], true
		}
	}
	return "", false
}

func irqScreenOn() bool { return !(scrNode != "" && rdv(scrNode) == "0") }

// irqApply puts the interrupts in the screen-on layout (on) or back to their original masks.
func irqApply(on bool) {
	ents := irqResolve()
	ok, bad := 0, 0
	for _, e := range ents {
		p := irqAff(e.irq)
		cur := readTrim(p)
		if cur == "" {
			bad++
			continue
		}
		if _, have := irqOrig(e.irq); !have {
			appendLine(state+"/irq.list", strconv.Itoa(e.irq)+"|"+cur)
		}
		want := e.cpu
		if !on {
			want, _ = irqOrig(e.irq)
		}
		if cur == want {
			ok++
			continue
		}
		if os.WriteFile(p, []byte(want+"\n"), 0644) == nil && readTrim(p) == want {
			ok++
		} else {
			bad++
			say("WARN", "irq: %s (irq %d) could not be moved to %s", e.name, e.irq, want)
		}
	}
	lay := "spread over cpus"
	if !on {
		lay = "back to the original masks"
	}
	say("INFO", "irq spread: screen %s, %d interrupt(s) %s, %d not moved", map[bool]string{true: "on", false: "off"}[on], ok, lay, bad)
	irqLast = map[bool]string{true: "1", false: "0"}[on]
}

// irqFollow runs in the daemon loop; it only acts when the screen state changed.
func irqFollow() {
	if !irqOn {
		return
	}
	s := "1"
	if !irqScreenOn() {
		s = "0"
	}
	if s != irqLast {
		irqApply(s == "1")
	}
}

func applyIRQ() {
	if !on("TW_IRQ_SPREAD") {
		return
	}
	irqSetup()
	if len(irqResolve()) == 0 {
		out("irq spread: no interrupt in IRQ_SPREAD_LIST was found")
		return
	}
	irqApply(irqScreenOn())
	if !on("NATIVE_WATCHER") || !exists(scrNode) {
		out("irq spread: set once for the current screen state (the service is needed to follow the screen)")
	}
}

func revertIRQ() {
	n := 0
	for _, l := range lines(state + "/irq.list") {
		f := strings.SplitN(l, "|", 2)
		if len(f) != 2 {
			continue
		}
		if os.WriteFile(procfs+"/irq/"+f[0]+"/smp_affinity_list", []byte(f[1]+"\n"), 0644) == nil {
			n++
		}
	}
	if n > 0 {
		out("irq spread: %d interrupt(s) back to their original masks", n)
	}
}

func scanIRQ() {
	p("")
	p("[3b] IRQ spread (TW_IRQ_SPREAD=%s): screen on -> each listed interrupt on its own cpu, screen off -> original mask", cf("TW_IRQ_SPREAD"))
	if !on("TW_IRQ_SPREAD") {
		p("  off in config")
		return
	}
	irqSetup()
	ents := irqResolve()
	if len(ents) == 0 {
		p("  no interrupt in IRQ_SPREAD_LIST was found")
		return
	}
	for _, e := range ents {
		p("  irq %d (%s): now %s -> cpu %s", e.irq, e.name, readTrim(irqAff(e.irq)), e.cpu)
	}
}
