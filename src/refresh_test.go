package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseRefreshList(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "refresh_rates.conf")
	content := `# comment
com.google.android.youtube 120
com.google.android.apps.maps	30

# override duplicate keeps last value
com.google.android.youtube 90
badline
notapkg 120
com.bad.hz 0
com.bad.high 300
com.bad.extra 120 extra
`
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	entries, bad := parseRefreshList(p)
	if bad != 5 {
		t.Fatalf("expected 5 invalid lines, got %d", bad)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 valid entries, got %d: %+v", len(entries), entries)
	}
	if entries[0].pkg != "com.google.android.youtube" || entries[0].hz != 90 {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].pkg != "com.google.android.apps.maps" || entries[1].hz != 30 {
		t.Fatalf("unexpected entry[1]: %+v", entries[1])
	}
}
