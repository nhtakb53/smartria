package shome

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

// fakeSHome is a tiny stand-in for the sHome API with one light (jm01), one
// heater (bl01) and one fan (vf01), all at address 01. It remembers state and
// the commands it got.
type fakeSHome struct {
	mu       sync.Mutex
	logins   int    // login requests that reached the server
	refuse   bool   // answer logins with result=3 (wrong password)
	valid    string // token GET accepts; anything else gets 401
	issued   int
	light    map[string]any
	heater   map[string]any
	fan      map[string]any
	commands []string

	lightPolls int    // light all_state requests
	failing    string // API path (after v18/mhps/auth/) answered with HTTP 500, like sHome being down

	// gate, if set, holds every request whose path contains gateOn until it
	// is closed; atGate gets a signal when such a request arrives. The answer
	// is made when the request arrives, so it arrives late with the state of
	// that moment, like a slow real answer.
	gate, atGate chan struct{}
	gateOn       string
}

func (f *fakeSHome) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	gate, atGate := f.gate, f.atGate
	held := gate != nil && strings.Contains(r.URL.Path, f.gateOn)
	f.mu.Unlock()
	if !held {
		f.serve(w, r)
		return
	}
	rec := httptest.NewRecorder()
	f.serve(rec, r)
	select {
	case atGate <- struct{}{}:
	default:
	}
	<-gate
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

func (f *fakeSHome) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	rows := func(row map[string]any) map[string]any { return map[string]any{"deviceList": []any{maps.Clone(row)}} }
	if r.URL.Path == "/v18/users/login" {
		f.logins++
		// 실제 서버는 만료된 토큰을 단 로그인 요청에 본문 없는 401로 답했다(2026-12-03 Jetson)
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.refuse {
			reply(map[string]any{"result": 3})
			return
		}
		f.issued++
		f.valid = fmt.Sprintf("tok%d", f.issued)
		reply(map[string]any{"result": 0, "accessToken": f.valid})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+f.valid {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v18/mhps/auth/")
	part := strings.Split(path, "/")
	if f.failing != "" && path == f.failing {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	switch {
	case path == "device/all_list":
		reply(map[string]any{"deviceList": []any{
			map[string]any{"id": "jm01", "location": "거실"},
			map[string]any{"id": "bl01", "location": "거실"},
			map[string]any{"id": "vf01", "location": "주방"},
		}})
	case path == "device/light/all_state", path == "device/light/01/state":
		if path == "device/light/all_state" {
			f.lightPolls++
		}
		reply(rows(f.light))
	case path == "device/boiler/bl/all_state", path == "device/boiler/bl/01/state":
		reply(rows(f.heater))
	case strings.HasPrefix(path, "device/light/01/power/"):
		f.light["power"] = part[4]
		f.commands = append(f.commands, path)
		reply(map[string]any{})
	case strings.HasPrefix(path, "device/boiler/bl/01/power/"): // .../power/{room}/{water}
		f.heater["powerRoom"], f.heater["powerWater"] = part[5], part[6]
		f.commands = append(f.commands, path)
		reply(map[string]any{})
	case strings.HasPrefix(path, "device/boiler/bl/01/one_function/heatingdesireroom/"):
		f.heater["heatingDesireRoom"] = part[6]
		f.commands = append(f.commands, path)
		reply(map[string]any{})
	case path == "device/fan/all_state", path == "device/fan/01/state":
		reply(rows(f.fan))
	case strings.HasPrefix(path, "device/fan/01/power/"):
		f.fan["power"] = part[4]
		f.commands = append(f.commands, path)
		reply(map[string]any{})
	case strings.HasPrefix(path, "device/fan/01/one_function/flowrate/"):
		f.fan["flowRate"] = part[5]
		f.commands = append(f.commands, path)
		reply(map[string]any{})
	default:
		reply(map[string]any{"deviceList": []any{}})
	}
}

// expire invalidates the current token; with refuse, later logins are refused.
func (f *fakeSHome) expire(refuse bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.valid = "expired"
	f.refuse = refuse
}

// wallpad changes a device behind smartria's back (wall switch, wallpad, sHome app).
func (f *fakeSHome) wallpad(row map[string]any, key, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row[key] = value
}

func (f *fakeSHome) loginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logins
}

func (f *fakeSHome) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.commands)
}

func newFake(t *testing.T) (*fakeSHome, *Client) {
	t.Helper()
	f := &fakeSHome{
		light: map[string]any{"address": "01", "power": "0", "status": "0"},
		// 이 집은 지역난방이라 실제 응답의 온수 필드가 비어 있다(2026-12-02 확인)
		heater: map[string]any{"address": "01", "status": "0", "powerRoom": "0", "powerWater": "",
			"heatingRoom": "20", "heatingDesireRoom": "22"},
		fan: map[string]any{"address": "01", "status": "0", "power": "1", "flowRate": "2"}, // 켜짐, 중
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := NewClient("user", "pw", "0123456789abcdef")
	c.BaseURL = srv.URL + "/"
	return f, c
}

// startAdapter runs an adapter against the fake until the test ends.
func startAdapter(t *testing.T, c *Client, poll time.Duration) (*device.Hub, context.Context, <-chan struct{}) {
	t.Helper()
	hub := device.NewHub()
	a := &Adapter{C: c, Hub: hub, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Poll: poll}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	done := make(chan struct{})
	go func() {
		a.Run(ctx)
		close(done)
	}()
	waitFor(t, ctx, func() bool {
		_, l := hub.Get("light-01")
		_, h := hub.Get("heater-01")
		_, v := hub.Get("fan-01")
		return l && h && v
	})
	return hub, ctx, done
}

// settle waits until a device has no command in flight and matches ok.
func settle(t *testing.T, ctx context.Context, hub *device.Hub, id string, ok func(device.Device) bool) {
	t.Helper()
	waitFor(t, ctx, func() bool {
		d, _ := hub.Get(id)
		return !d.Pending && ok(d)
	})
}

func TestRefusedLoginIsFinal(t *testing.T) {
	f, c := newFake(t)
	f.refuse = true
	ctx := context.Background()

	if err := c.Login(ctx); !errors.Is(err, ErrLocked) {
		t.Fatalf("first login: got %v, want ErrLocked", err)
	}
	if err := c.Login(ctx); !errors.Is(err, ErrLocked) {
		t.Fatalf("second login: got %v, want ErrLocked", err)
	}
	if err := c.Relogin(ctx, ""); !errors.Is(err, ErrLocked) {
		t.Fatalf("relogin: got %v, want ErrLocked", err)
	}
	if _, err := c.Get(ctx, "device/all_list"); !errors.Is(err, ErrLocked) {
		t.Fatalf("get: got %v, want ErrLocked", err)
	}
	if n := f.loginCount(); n != 1 {
		t.Fatalf("server saw %d logins, want 1", n)
	}
}

func TestConcurrentReloginLogsInOnce(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	if err := c.Login(ctx); err != nil {
		t.Fatal(err)
	}
	stale := c.Token()
	f.expire(false)

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Relogin(ctx, stale); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := f.loginCount(); n != 2 {
		t.Fatalf("server saw %d logins, want 2 (first + one relogin)", n)
	}
	if c.Token() == stale {
		t.Fatal("token was not replaced")
	}
}

func TestAdapterHaltsWhenReloginIsRefused(t *testing.T) {
	f, c := newFake(t)
	hub, ctx, done := startAdapter(t, c, time.Minute)
	waitFor(t, ctx, func() bool { d, _ := hub.Get("light-01"); return d.Online })

	// 토큰이 만료되고 비밀번호도 바뀌었다. 명령이 다시 로그인을 부르고 거절된다.
	f.expire(true)
	on := true
	if err := hub.Command("light-01", device.Command{On: &on}); err != nil {
		t.Fatalf("command before refusal: %v", err)
	}

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("adapter kept running after a refused login")
	}
	if n := f.loginCount(); n != 2 {
		t.Fatalf("server saw %d logins, want 2 (first + one refused)", n)
	}
	for _, id := range []string{"light-01", "heater-01"} {
		if d, _ := hub.Get(id); d.Online {
			t.Fatalf("%s still online after halt", id)
		}
	}
	if err := hub.Command("light-01", device.Command{On: &on}); !errors.Is(err, ErrLocked) {
		t.Fatalf("command after halt: got %v, want ErrLocked", err)
	}
	// 멈춘 뒤에는 시간이 지나도 로그인하지 않는다.
	time.Sleep(time.Second)
	if n := f.loginCount(); n != 2 {
		t.Fatalf("server saw %d logins after halt, want 2", n)
	}
}

func TestLightCommandIsSentWithoutReading(t *testing.T) {
	f, c := newFake(t)
	hub, ctx, _ := startAdapter(t, c, time.Hour)
	yes := true

	// 벽 스위치로 켰다. smartria는 아직 꺼짐으로 안다. "켜 줘"는 읽지 않고 그대로 보낸다(이미 켜져 있어도 해가 없다).
	f.wallpad(f.light, "power", "1")
	if err := hub.Command("light-01", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	settle(t, ctx, hub, "light-01", func(d device.Device) bool { return d.State.On })
	if got := f.sent(); !slices.Equal(got, []string{"device/light/01/power/1"}) {
		t.Fatalf("sent %v, want one power/1", got)
	}
}

func TestHeaterCommandIsSentWithoutReading(t *testing.T) {
	f, c := newFake(t)
	hub, ctx, _ := startAdapter(t, c, time.Hour)
	yes := true

	// 월패드에서 난방을 켰다. smartria는 꺼짐으로 안다. "켜 줘"는 읽지 않고 그대로 보낸다.
	// 온수 필드가 비어 있으니 온수 자리는 0이다.
	f.wallpad(f.heater, "powerRoom", "1")
	if err := hub.Command("heater-01", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	settle(t, ctx, hub, "heater-01", func(d device.Device) bool { return d.State.On })
	if got := f.sent(); !slices.Equal(got, []string{"device/boiler/bl/01/power/1/0"}) {
		t.Fatalf("sent %v, want one power/1/0", got)
	}
}

func TestFanCommandReadsDeviceFirst(t *testing.T) {
	f, c := newFake(t)
	hub, ctx, _ := startAdapter(t, c, time.Hour)
	speed := func(want string) func(device.Device) bool {
		return func(d device.Device) bool { return d.State.On && d.State.Speed == want }
	}

	// 월패드에서 환기를 껐다. smartria는 켜짐(중)으로 안다.
	// "환기 세게": 읽어 보니 꺼져 있으니 켜기를 먼저 보내고 단을 바꾼다. 읽지 않으면 단만 바뀌고 꺼진 채로 남는다.
	f.wallpad(f.fan, "power", "0")
	if err := hub.Command("fan-01", device.Command{Speed: device.SpeedHigh}); err != nil {
		t.Fatal(err)
	}
	settle(t, ctx, hub, "fan-01", speed(device.SpeedHigh))
	want := []string{"device/fan/01/power/1", "device/fan/01/one_function/flowrate/1"}
	if got := f.sent(); !slices.Equal(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}

	// 월패드에서 약으로 바꿨다. "약하게": 읽어 보니 이미 약이라 보내지 않는다.
	f.wallpad(f.fan, "flowRate", "3")
	if err := hub.Command("fan-01", device.Command{Speed: device.SpeedLow}); err != nil {
		t.Fatal(err)
	}
	settle(t, ctx, hub, "fan-01", speed(device.SpeedLow))
	if got := f.sent(); !slices.Equal(got, want) {
		t.Fatalf("sent %v, want no new command (already low)", got)
	}
}

func TestFirstPollPublishesAllAtOnce(t *testing.T) {
	f, c := newFake(t)
	open := holdRequests(f, "/device/boiler/bl/all_state")
	defer open()
	hub := device.NewHub()
	hub.Expect(Source)
	a := &Adapter{C: c, Hub: hub, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Poll: time.Hour}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go a.Run(ctx)

	// 조명은 읽었고 난방을 읽는 중이다(서버를 막 켰을 때). 이때 브리지가 목록을 받아도
	// 일부만 보이면 안 된다. 나머지를 빠진 기기로 보기 때문이다.
	select {
	case <-f.atGate:
	case <-ctx.Done():
		t.Fatal("heater all_state never requested")
	}
	if ds := hub.List(); len(ds) != 0 {
		t.Fatalf("hub shows %d devices in the middle of the first poll, want 0", len(ds))
	}
	// 다른 소스(PC 스위치)가 먼저 기기를 내보내도, sHome이 다 읽기 전에는 목록이 완전하지 않다고 알린다
	if hub.Complete() {
		t.Fatal("hub says complete before sHome published")
	}
	open()
	waitFor(t, ctx, func() bool { return len(hub.List()) == 3 })
	waitFor(t, ctx, hub.Complete)
}

func TestFailedFirstPollIsNotComplete(t *testing.T) {
	f, c := newFake(t)
	f.fail("device/fan/all_state")
	hub := device.NewHub()
	hub.Expect(Source)
	a := &Adapter{C: c, Hub: hub, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Poll: 50 * time.Millisecond, pollFloor: time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go a.Run(ctx)
	// 환기를 못 읽은 동안은 조명·난방이 보여도 완전한 목록이 아니다(환기가 빠진 것으로 보면 안 된다)
	waitFor(t, ctx, func() bool { return len(hub.List()) == 2 })
	time.Sleep(200 * time.Millisecond)
	if hub.Complete() {
		t.Fatal("complete although fan states were never read")
	}
	f.fail("")
	waitFor(t, ctx, hub.Complete)
	if len(hub.List()) != 3 {
		t.Fatalf("hub has %d devices, want 3", len(hub.List()))
	}
}

// holdRequests makes the fake hold requests whose path contains part until
// the returned func is called. Call it in a defer too: held requests must be
// let go for the fake server to close.
func holdRequests(f *fakeSHome, part string) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	gate := make(chan struct{})
	f.gate, f.atGate, f.gateOn = gate, make(chan struct{}, 1), part
	var once sync.Once
	return func() { once.Do(func() { close(gate) }) }
}

// fail makes one API path answer HTTP 500 ("" stops it).
func (f *fakeSHome) fail(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failing = path
}

func TestFailingReadsMarkDevicesOffline(t *testing.T) {
	f, c := newFake(t)
	hub := device.NewHub()
	a := &Adapter{C: c, Hub: hub, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Poll: 50 * time.Millisecond, OfflineAfter: 300 * time.Millisecond, pollFloor: time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go a.Run(ctx)
	online := func(id string) bool { d, _ := hub.Get(id); return d.Online }
	waitFor(t, ctx, func() bool { return online("light-01") && online("heater-01") })

	// 조명 상태 읽기가 계속 실패한다(sHome 장애, 네트워크 끊김). 마지막 상태를 온라인으로 두지 않는다.
	f.fail("device/light/all_state")
	start := time.Now()
	waitFor(t, ctx, func() bool { return !online("light-01") })
	if time.Since(start) < 250*time.Millisecond {
		t.Fatalf("went offline after %v, before OfflineAfter", time.Since(start))
	}
	if !online("heater-01") {
		t.Fatal("heater reads still work, but the heater went offline too")
	}
	// 다시 읽히면 바로 돌아온다
	f.fail("")
	waitFor(t, ctx, func() bool { return online("light-01") })
}

func (f *fakeSHome) lightPollCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lightPolls
}

func TestLatePollDoesNotUndoCommand(t *testing.T) {
	f, c := newFake(t)
	hub, ctx, _ := startAdapter(t, c, time.Hour)
	yes := true

	// 폴링이 조명 상태를 요청했는데(꺼짐) 응답이 늦다. 그 사이에 "켜 줘"가 끝났다.
	// 늦게 온 꺼짐 응답이 방금 확인한 켜짐을 덮으면 화면이 잠깐 꺼짐으로 돌아간다.
	open := holdRequests(f, "/device/light/all_state")
	defer open()
	polls := f.lightPollCount()
	if err := hub.Command("heater-01", device.Command{On: &yes}); err != nil { // 끝나면 폴링을 깨운다
		t.Fatal(err)
	}
	select {
	case <-f.atGate:
	case <-ctx.Done():
		t.Fatal("poll never asked for lights")
	}
	if err := hub.Command("light-01", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	settle(t, ctx, hub, "light-01", func(d device.Device) bool { return d.State.On })
	seen := watch(t, hub, "light-01")
	open()
	// 늦은 응답을 받은 폴링이 끝나고 다음 폴링이 시작될 때까지 기다린다.
	waitFor(t, ctx, func() bool { return f.lightPollCount() >= polls+2 })
	for _, d := range seen() {
		if !d.State.On {
			t.Fatalf("a late poll answer turned the light back off: %+v", d)
		}
	}
}

// watch records every state the hub publishes for one device.
func watch(t *testing.T, hub *device.Hub, id string) func() []device.Device {
	t.Helper()
	ch, cancel := hub.Subscribe()
	t.Cleanup(cancel)
	var mu sync.Mutex
	var seen []device.Device
	go func() {
		for d := range ch {
			if d.ID == id {
				mu.Lock()
				seen = append(seen, d)
				mu.Unlock()
			}
		}
	}()
	return func() []device.Device {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

func TestQueuedCommandKeepsLatestState(t *testing.T) {
	f, c := newFake(t)
	hub, ctx, _ := startAdapter(t, c, time.Hour)
	open := holdRequests(f, "/device/light/01/power/")
	defer open()
	yes, no := true, false

	// 켜기를 보냈는데 월패드 반영이 늦다(실제로 약 8초). 그 사이에 끄기를 눌렀다.
	if err := hub.Command("light-01", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.atGate:
	case <-ctx.Done():
		t.Fatal("light command never sent")
	}
	seen := watch(t, hub, "light-01")
	if err := hub.Command("light-01", device.Command{On: &no}); err != nil {
		t.Fatal(err)
	}
	open()
	settle(t, ctx, hub, "light-01", func(d device.Device) bool { return !d.State.On })

	// 켜기가 끝났을 때 '켜짐'으로 잠깐 되돌아가면 안 된다. 끄기를 누른 뒤로는 계속 꺼짐이어야 한다.
	for _, d := range seen() {
		if d.State.On {
			t.Fatalf("hub showed on after off was pressed: %+v", d)
		}
	}
	// 순서대로 보낸다. 끄기가 먼저 나가면 마지막이 켜짐으로 남는다.
	want := []string{"device/light/01/power/1", "device/light/01/power/0"}
	if got := f.sent(); !slices.Equal(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

func TestQueuedCommandsAreMerged(t *testing.T) {
	f, c := newFake(t)
	hub, ctx, _ := startAdapter(t, c, time.Hour)
	open := holdRequests(f, "/device/light/01/power/")
	defer open()
	yes, no := true, false

	// 켜기가 반영되기 전에 끄기, 켜기를 연달아 눌렀다. 기다리는 두 명령은 마지막 것(켜기)으로 합쳐지고,
	// 첫 켜기가 확인된 뒤에는 이미 켜져 있으니 보내지 않는다.
	if err := hub.Command("light-01", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.atGate:
	case <-ctx.Done():
		t.Fatal("light command never sent")
	}
	for _, on := range []*bool{&no, &yes} {
		if err := hub.Command("light-01", device.Command{On: on}); err != nil {
			t.Fatal(err)
		}
	}
	if d, _ := hub.Get("light-01"); !d.State.On || !d.Pending {
		t.Fatalf("hub shows %+v, want on and pending", d)
	}
	open()
	settle(t, ctx, hub, "light-01", func(d device.Device) bool { return d.State.On })
	time.Sleep(time.Second) // 남은 명령이 있다면 이 사이에 나간다(조명은 읽지 않고 바로 보낸다)
	if got := f.sent(); !slices.Equal(got, []string{"device/light/01/power/1"}) {
		t.Fatalf("sent %v, want one power/1", got)
	}
}

func TestMergeCommand(t *testing.T) {
	yes, no, t24 := true, false, 24.0
	cases := []struct {
		name     string
		old, cmd device.Command
		want     device.Command
	}{
		{"light last wins", device.Command{On: &yes}, device.Command{On: &no}, device.Command{On: &no}},
		{"heater keeps both", device.Command{On: &yes}, device.Command{Target: &t24}, device.Command{On: &yes, Target: &t24}},
		{"fan off drops speed", device.Command{Speed: device.SpeedHigh}, device.Command{On: &no}, device.Command{On: &no}},
		{"fan speed turns on", device.Command{On: &no}, device.Command{Speed: device.SpeedLow}, device.Command{Speed: device.SpeedLow}},
	}
	for _, c := range cases {
		got := mergeCommand(c.old, c.cmd)
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(c.want)
		if string(g) != string(w) {
			t.Errorf("%s: got %s, want %s", c.name, g, w)
		}
	}
}

func waitFor(t *testing.T, ctx context.Context, ok func() bool) {
	t.Helper()
	for !ok() {
		select {
		case <-ctx.Done():
			t.Fatal("timed out")
		case <-time.After(50 * time.Millisecond):
		}
	}
}
