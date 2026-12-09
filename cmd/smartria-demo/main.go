// Command smartria-demo serves the dashboard with made-up devices, for working
// on the screen without the wallpad. It uses the real API code (internal/web)
// with fake controllers that answer slowly, like the wallpad cloud does.
//
//	go run ./cmd/smartria-demo
//	open http://127.0.0.1:8731/ui/#t=demo
//
// It listens on localhost only. Nothing here is real: the names and rooms are
// placeholders, not this home's. The device ids are the real server's, so a
// home.json written for the real home can be tried here with -home.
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

// home is the room layout the screen draws; the real server reads it from
// ~/.config/smartria/home.json. "planned" lists things the home has that
// smartria does not reach yet; the screen draws them as dashed outlines.
var home = map[string]any{
	"rooms": []map[string]any{
		{"id": "living", "name": "거실", "devices": []string{"light-01", "light-02", "light-03", "heater-01"},
			"planned": []map[string]string{{"kind": "light", "name": "현관"}, {"kind": "ac"}, {"kind": "purifier"}, {"kind": "camera", "name": "카메라"}}},
		{"id": "main", "name": "안방", "devices": []string{"light-04", "heater-03"}, "planned": []map[string]string{{"kind": "ac"}}},
		{"id": "room2", "name": "작은방", "devices": []string{"light-05", "heater-04"}, "planned": []map[string]string{{"kind": "ac"}}},
		{"id": "room3", "name": "서재", "devices": []string{"light-06", "heater-05"}},
		{"id": "kitchen", "name": "주방", "devices": []string{"light-07", "light-08", "fan-01"}},
		{"id": "utility", "name": "다용도실", "devices": []string{}, "planned": []map[string]string{{"kind": "washer"}, {"kind": "dryer"}}},
	},
	"favorites": []string{"feeder-5"},
	"hidden":    []string{"pc"}, // still served to voice and the API, just not drawn
	"labels":    map[string]string{"feeder-5": "밥 주기"},
	"night":     map[string]string{"from": "22:00", "to": "07:00"},
}

func devices() []device.Device {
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
		heater("heater-03", "안방 난방", true, 22, 22),
		heater("heater-04", "작은방 난방", false, 19, 20),
		heater("heater-05", "서재 난방", false, 20, 21),
		{ID: "fan-01", Kind: device.KindFan, Name: "주방 환기", Online: true, State: device.State{On: true, Speed: device.SpeedLow}},
		{ID: "pc", Kind: device.KindSwitch, Name: "컴퓨터", Online: true},
		{ID: "feeder-5", Kind: device.KindSwitch, Name: "밥 5번", Online: true},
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
	before := d.State
	d.Pending = true
	// like the real sources, show the asked-for state while the command is pending
	// (the sHome adapter merges it, the feeder shows "on" while it feeds)
	asked := d.State
	switch {
	case strings.HasPrefix(id, "feeder"):
		asked.On = true
	default:
		if c.On != nil {
			asked.On = *c.On
		}
		if c.Target != nil {
			asked.Target = device.F(*c.Target)
		}
		if c.Speed != "" {
			asked.Speed = c.Speed
			asked.On = true
		}
	}
	d.State = asked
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
		switch {
		case f.fail[id]:
			d.State = before // the wallpad did not take it
		case strings.HasPrefix(id, "feeder"):
			d.State.On = false // feeding is over; the switch turns itself off
		}
		f.hub.Put(d, nil)
	}()
	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8731", "listen address (keep it on localhost)")
	failIDs := flag.String("fail", "light-08", "comma-separated device ids whose commands never take")
	homeFile := flag.String("home", "", "a home.json to use instead of the built-in rooms")
	uiVersion := flag.String("ui", ui.Version(), "the screen version sent in hello (change it to see an open screen reload)")
	artDir := flag.String("art", "", "a folder of screen pictures (ink-lamp.webp, family-dashboard.webp …) for /api/art; none: plain icons")
	timerUnit := flag.Duration("minute", time.Minute, "how long a timer minute lasts (shorter to watch a fan timer end)")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	hub := device.NewHub()
	device.SetTimerUnit(hub, *timerUnit)
	f := &fake{hub: hub, fail: map[string]bool{}}
	for _, id := range strings.Split(*failIDs, ",") {
		if id = strings.TrimSpace(id); id != "" {
			f.fail[id] = true
		}
	}
	hub.PutAll(devices(), f)

	homeJSON := func() ([]byte, error) { return json.Marshal(home) }
	if *homeFile != "" {
		homeJSON = func() ([]byte, error) { return os.ReadFile(*homeFile) }
	}

	mux := http.NewServeMux()
	mux.Handle("GET /ui/", ui.Handler())
	api := &web.Server{Hub: hub, Token: "bridge-demo", Screens: []string{"demo"}, Home: homeJSON, UI: *uiVersion, Log: log}
	if *artDir != "" {
		api.Art = os.DirFS(*artDir)
	}
	mux.Handle("/", api.Handler())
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
