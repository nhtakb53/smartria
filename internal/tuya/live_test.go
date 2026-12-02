package tuya

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestLiveStatus reads (never writes) a real device. It runs only with
// TUYA_LIVE=1 and TUYA_ADDR=host:6668, using the key saved by experiments/tuyacheck.
func TestLiveStatus(t *testing.T) {
	if os.Getenv("TUYA_LIVE") == "" || os.Getenv("TUYA_ADDR") == "" {
		t.Skip("TUYA_LIVE=1, TUYA_ADDR=host:6668 일 때만 실제 기기를 읽는다")
	}
	home, _ := os.UserHomeDir()
	b, err := os.ReadFile(filepath.Join(home, ".config", "smartria", "tuya-devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Devices []struct {
			LocalKey string `json:"local_key"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Devices) == 0 {
		t.Fatalf("tuya-devices.json: %v", err)
	}
	d := &Device{Addr: os.Getenv("TUYA_ADDR"), Key: []byte(v.Devices[0].LocalKey)}
	dps, err := d.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("dps: %v", dps)
}
