package main

import (
	"os"
	"path/filepath"
	"strings"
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
	if apply, next := h.tick(true, true, 15*time.Second); apply || next != 500*time.Millisecond {
		t.Fatalf("locked: %v %v", apply, next)
	}
	if apply, next := h.tick(false, true, 15*time.Second); !apply || next != fullHzSettle {
		t.Fatalf("unlock: %v %v", apply, next)
	}
	if apply, next := h.tick(false, true, 15*time.Second); !apply || next != 15*time.Second {
		t.Fatalf("settle: %v %v", apply, next)
	}
}

func TestLockWaitBacksOff(t *testing.T) {
	for n, want := range map[int]time.Duration{1: 500 * time.Millisecond, 20: 500 * time.Millisecond, 21: time.Second, 25: time.Second, 26: 3 * time.Second} {
		if got := lockWait(n); got != want {
			t.Fatalf("check %d: %v, want %v", n, got, want)
		}
	}
}

func TestLogRotates(t *testing.T) {
	old := logPath
	defer func() { logPath = old }()
	logPath = filepath.Join(t.TempDir(), "mtt.log")
	if err := os.WriteFile(logPath, []byte(strings.Repeat("0123456789012345678901234567890123456789\n", 6000)), 0644); err != nil {
		t.Fatal(err)
	}
	logf("after")
	if n := len(lines(logPath)); n != 301 {
		t.Fatalf("lines after rotation: %d", n)
	}
}
