package main

import "testing"

func TestFindMode(t *testing.T) {
	d := "{id=3, parentModeId=-1, sfModeId=7, flags=, width=1200, height=2670, fps=60.000004} {id=1, parentModeId=-1, sfModeId=0, flags=, width=1200, height=2670, fps=120.00001}"
	if got := findMode(d, 120); got != 0 {
		t.Fatalf("120Hz mode = %d", got)
	}
	if got := findMode(d, 144); got != -1 {
		t.Fatalf("144Hz mode = %d", got)
	}
}
