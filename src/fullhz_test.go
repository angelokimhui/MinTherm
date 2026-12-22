package main

import (
	"testing"
	"time"
)

func TestFindMode(t *testing.T) {
	d := "{id=3, parentModeId=-1, sfModeId=7, flags=, width=1200, height=2670, fps=60.000004} {id=1, parentModeId=-1, sfModeId=0, flags=, width=1200, height=2670, fps=120.00001}"
	if got := findMode(d, 120); got != 0 {
		t.Fatalf("120Hz mode = %d", got)
	}
	if got := findMode(d, 144); got != -1 {
		t.Fatalf("144Hz mode = %d", got)
	}
}

func TestKeyguardShowing(t *testing.T) {
	d := "  showing=false\n  KeyguardServiceDelegate\n    showing=true\n"
	if s, ok := keyguardShowing(d); !s || !ok {
		t.Fatalf("got %v %v", s, ok)
	}
	if _, ok := keyguardShowing("showing=true"); ok {
		t.Fatal("unrelated field accepted")
	}
}

func TestHolderUnlock(t *testing.T) {
	var h holder
	h.screenOn()
	if apply, next := h.tick(true, true, 15*time.Second); apply || next != time.Second {
		t.Fatalf("locked: %v %v", apply, next)
	}
	if apply, next := h.tick(false, true, 15*time.Second); !apply || next != fullHzSettle {
		t.Fatalf("unlock: %v %v", apply, next)
	}
	if apply, next := h.tick(false, true, 15*time.Second); !apply || next != 15*time.Second {
		t.Fatalf("settle: %v %v", apply, next)
	}
}
