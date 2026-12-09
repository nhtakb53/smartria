package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

func TestTimersFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timers.json")
	if ts, err := loadTimers(path); err != nil || ts != nil {
		t.Fatalf("no file: %v %v", ts, err)
	}
	until := time.Date(2026, 12, 9, 23, 0, 0, 0, time.FixedZone("KST", 9*3600))
	if err := saveTimers(path, map[string]device.Timer{"fan-01": {Until: until, Minutes: 30}}); err != nil {
		t.Fatal(err)
	}
	ts, err := loadTimers(path)
	if err != nil || len(ts) != 1 || !ts["fan-01"].Until.Equal(until) || ts["fan-01"].Minutes != 30 {
		t.Fatalf("read back: %v %v", ts, err)
	}
	if err := saveTimers(path, map[string]device.Timer{}); err != nil {
		t.Fatal(err)
	}
	if ts, err := loadTimers(path); err != nil || len(ts) != 0 {
		t.Fatalf("emptied: %v %v", ts, err)
	}
}
