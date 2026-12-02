package tuya

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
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

// TestLiveFeedOne really feeds ONE portion (DP 3 = 1) and watches DP 4 until
// "done". It runs only with TUYA_LIVE_FEED=1 on top of the TestLiveStatus settings.
func TestLiveFeedOne(t *testing.T) {
	if os.Getenv("TUYA_LIVE_FEED") != "1" || os.Getenv("TUYA_ADDR") == "" {
		t.Skip("TUYA_LIVE_FEED=1 일 때만 실제로 1회분 급식한다")
	}
	home, _ := os.UserHomeDir()
	b, _ := os.ReadFile(filepath.Join(home, ".config", "smartria", "tuya-devices.json"))
	var v struct {
		Devices []struct {
			LocalKey string `json:"local_key"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Devices) == 0 {
		t.Fatal("tuya-devices.json")
	}
	d := &Device{Addr: os.Getenv("TUYA_ADDR"), Key: []byte(v.Devices[0].LocalKey)}
	ctx := context.Background()
	start := time.Now()
	reply, err := d.Set(ctx, map[string]any{"3": 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%v 쓰기 응답: %v", time.Since(start).Round(time.Millisecond), reply)
	last := ""
	for time.Since(start) < 60*time.Second {
		time.Sleep(time.Second)
		dps, err := d.Status(ctx)
		if err != nil {
			t.Logf("%v 읽기 실패: %v", time.Since(start).Round(time.Second), err)
			continue
		}
		state, _ := dps["4"].(string)
		if state != last {
			t.Logf("%v 상태 %s, 결과(DP14) %v, 알림(DP13) %v", time.Since(start).Round(time.Second), state, dps["14"], dps["13"])
			last = state
		}
		if state == "done" {
			return
		}
	}
	t.Log("60초 안에 done을 보지 못했다")
}
