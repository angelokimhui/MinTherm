package main

import (
	"strings"
	"testing"
)

func TestPatchPerfBoost(t *testing.T) {
	in := `<Config Target="sun" Resources="0x40C00000, 0x5, 0x40804000, 2745, 0x40804200, 4089,
		0x40800000, 2745, 0x40800200, 4089, 0x4080C000, 1000000" />
<Config Target="sun" Resources="0x40804200, 0xFFF, 0x40804000, 0xFFF" />`
	out, n := patchPerfBoost([]byte(in), 3532800, 4320000)
	s := string(out)
	if n != 4 {
		t.Fatalf("replacements = %d, want 4", n)
	}
	for _, want := range []string{"0x40804000, 3533", "0x40804200, 4320"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in:\n%s", want, s)
		}
	}
	for _, keep := range []string{"0x40800000, 2745", "0x40800200, 4089", "0x4080C000, 1000000"} {
		if !strings.Contains(s, keep) {
			t.Fatalf("unexpectedly changed %q in:\n%s", keep, s)
		}
	}
	for _, old := range []string{"0x40804200, 4089", "0x40804000, 2745", "0x40804200, 0xFFF", "0x40804000, 0xFFF"} {
		if strings.Contains(s, old) {
			t.Fatalf("old ceiling %q remains:\n%s", old, s)
		}
	}
}

func TestPatchThermalBreak(t *testing.T) {
	in := `<Child Trig="25000" Target0="boost:1 cpu0:3532800 cpu6:4204800 cpumask:ff" />
<Child Trig="25000" Target1="boost:1 cpu0:3532800 cpu6:4089600 cpumask:ff" />
<Child Trig="40000" Target0="boost:1 cpu0:2400000 cpu6:2649600 cpumask:ff" />`
	out, n := patchThermalBreak([]byte(in), 3532800, 4320000)
	s := string(out)
	if n != 2 {
		t.Fatalf("replacements = %d, want 2", n)
	}
	if !strings.Contains(s, "cpu6:4320000") {
		t.Fatalf("prime ceiling not raised:\n%s", s)
	}
	if strings.Contains(s, "cpu6:4204800") || strings.Contains(s, "cpu6:4089600") {
		t.Fatalf("old prime ceilings remain:\n%s", s)
	}
	if !strings.Contains(s, "cpu0:2400000 cpu6:2649600") {
		t.Fatalf("lower thermal stage changed:\n%s", s)
	}
	if !strings.Contains(s, "cpu0:3532800") {
		t.Fatalf("little max changed unexpectedly:\n%s", s)
	}
}
