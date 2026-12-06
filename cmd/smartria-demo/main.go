// Command smartria-demo serves the dashboard with made-up devices, for working
// on the screen without the wallpad. It uses the real API code (internal/web)
// with fake controllers that answer slowly, like the wallpad cloud does.
//
//	go run ./cmd/smartria-demo
//	open http://127.0.0.1:8731/ui/#t=demo
//
// It listens on localhost only. Nothing here is real: the names and rooms are
// placeholders, not this home's. The dog is called by -pet (default "강아지");
// the real name stays in the home's own home.json, out of this repository.
package main

import (
	"encoding/json"
	"flag"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
	"github.com/nhtakb53/smartria/internal/ui"
	"github.com/nhtakb53/smartria/internal/web"
)

// home is the room layout the screen draws. The real server will read it from
// ~/.config/smartria/home.json (docs/dashboard.md, D2). "at" places a room on
// the floor plan grid as [column, row, width, height]; rooms without devices
// (bath, entrance) are drawn as plain spaces so the plan reads as a flat.
var home = map[string]any{
	"plan": map[string]int{"cols": 12, "rows": 9},
	"rooms": []map[string]any{
		{"id": "main", "name": "안방", "devices": []string{"light-04", "heater-02"}, "at": []int{0, 0, 4, 5}},
		{"id": "living", "name": "거실", "devices": []string{"light-01", "light-02", "light-03", "heater-01"}, "at": []int{4, 0, 5, 5}},
		{"id": "room2", "name": "작은방", "devices": []string{"light-05", "heater-03"}, "at": []int{9, 0, 3, 5}},
		{"id": "room3", "name": "서재", "devices": []string{"light-06", "heater-04"}, "at": []int{0, 5, 4, 4}},
		{"id": "kitchen", "name": "주방", "devices": []string{"light-07", "light-08", "fan-01"}, "at": []int{4, 5, 5, 4}},
		{"id": "bath", "name": "욕실", "devices": []string{}, "at": []int{9, 5, 3, 2}},
		{"id": "entry", "name": "현관", "devices": []string{}, "at": []int{9, 7, 3, 2}},
	},
	"favorites": []string{"feeder-5", "pc"},
	"night":     map[string]string{"from": "22:00", "to": "07:00"},
	// the dog lies in its room on the plan and eats when its feeder runs
	"pet": map[string]any{"name": "강아지", "room": "living", "feeder": "feeder-5"},
}

func devices(pet string) []device.Device {
	heater := func(id, name string, on bool, cur, target float64) device.Device {
		return device.Device{ID: id, Kind: device.KindHeater, Name: name, Online: true, State: device.State{
			On: on, Current: device.F(cur), Target: device.F(target), Min: device.F(5), Max: device.F(40)}}
	}
	light := func(id, name string, on bool) device.Device {
		return device.Device{ID: id, Kind: device.KindLight, Name: name, Online: true, State: device.State{On: on}}
	}
	return []device.Device{
		light("light-01", "거실 불", true),
		light("light-02", "식탁 불", false),
		light("light-03", "복도 불", false),
		light("light-04", "안방 불", false),
		light("light-05", "작은방 불", false),
		light("light-06", "서재 불", true),
		light("light-07", "주방 불", false),
		light("light-08", "베란다 불", false),
		heater("heater-01", "거실 난방", true, 21, 23),
		heater("heater-02", "안방 난방", true, 22, 22),
		heater("heater-03", "작은방 난방", false, 19, 20),
		heater("heater-04", "서재 난방", false, 20, 21),
		{ID: "fan-01", Kind: device.KindFan, Name: "주방 환기", Online: true, State: device.State{On: true, Speed: device.SpeedLow}},
		{ID: "pc", Kind: device.KindSwitch, Name: "컴퓨터", Online: true},
		{ID: "feeder-5", Kind: device.KindSwitch, Name: pet + " 밥", Online: true},
	}
}

// fake answers commands after a delay. Ids in fail never change, to show how
// the screen handles a command that did not take.
type fake struct {
	hub  *device.Hub
	fail map[string]bool
	mu   sync.Mutex
}

func (f *fake) Command(id string, c device.Command) error {
	d, ok := f.hub.Get(id)
	if !ok {
		return device.ErrUnknownDevice
	}
	d.Pending = true
	if strings.HasPrefix(id, "feeder") {
		d.State.On = true // the real feeder shows "on" while it feeds
	}
	f.hub.Put(d, nil)

	delay := 2 * time.Second
	switch {
	case d.Kind == device.KindHeater || d.Kind == device.KindFan:
		delay = 6 * time.Second // the wallpad cloud is slow for these
	case strings.HasPrefix(id, "feeder"):
		delay = 3 * time.Second
	}
	delay += time.Duration(rand.IntN(1000)) * time.Millisecond

	go func() {
		time.Sleep(delay)
		f.mu.Lock()
		defer f.mu.Unlock()
		d, _ := f.hub.Get(id)
		d.Pending = false
		if !f.fail[id] {
			switch {
			case strings.HasPrefix(id, "feeder"):
				d.State.On = false // feeding is over; the switch turns itself off
			default:
				if c.On != nil {
					d.State.On = *c.On
				}
				if c.Target != nil {
					d.State.Target = device.F(*c.Target)
				}
				if c.Speed != "" {
					d.State.Speed = c.Speed
					d.State.On = true
				}
			}
		}
		f.hub.Put(d, nil)
	}()
	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8731", "listen address (keep it on localhost)")
	failIDs := flag.String("fail", "light-08", "comma-separated device ids whose commands never take")
	pet := flag.String("pet", "강아지", "the dog's name on the screen")
	flag.Parse()
	home["pet"].(map[string]any)["name"] = *pet
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	hub := device.NewHub()
	f := &fake{hub: hub, fail: map[string]bool{}}
	for _, id := range strings.Split(*failIDs, ",") {
		if id = strings.TrimSpace(id); id != "" {
			f.fail[id] = true
		}
	}
	hub.PutAll(devices(*pet), f)

	mux := http.NewServeMux()
	mux.Handle("GET /ui/", ui.Handler())
	mux.HandleFunc("GET /api/home", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(home)
	})
	mux.Handle("/", (&web.Server{Hub: hub, Token: "demo", Log: log}).Handler())
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui/#t=demo", http.StatusFound)
	})

	log.Info("smartria-demo", "open", "http://"+*addr+"/ui/#t=demo")
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
}
