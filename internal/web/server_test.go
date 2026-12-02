package web

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nhtakb53/smartria/internal/device"
)

func TestDevicesSaysWhetherListIsComplete(t *testing.T) {
	hub := device.NewHub()
	hub.Expect("shome")
	hub.Put(device.Device{ID: "pc", Kind: device.KindSwitch, Name: "컴퓨터", Online: true}, nil)
	srv := httptest.NewServer((&Server{Hub: hub, Token: "t", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Handler())
	defer srv.Close()

	get := func() (n int, complete bool) {
		req, _ := http.NewRequest("GET", srv.URL+"/api/devices", nil)
		req.Header.Set("Authorization", "Bearer t")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body struct {
			Devices  []device.Device `json:"devices"`
			Complete bool            `json:"complete"`
		}
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return len(body.Devices), body.Complete
	}

	if n, complete := get(); n != 1 || complete {
		t.Fatalf("before sHome is ready: %d devices, complete=%v; want 1, false", n, complete)
	}
	hub.Ready("shome")
	if _, complete := get(); !complete {
		t.Fatal("complete=false after every source is ready")
	}
}
