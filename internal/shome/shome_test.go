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

	// gate, if set, holds the heater all_state answer until it is closed;
	// atGate gets a signal when that request arrives.
	gate, atGate chan struct{}
}

func (f *fakeSHome) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.gate != nil && strings.HasSuffix(r.URL.Path, "/device/boiler/bl/all_state") {
		select {
		case f.atGate <- struct{}{}:
		default:
		}
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	rows := func(row map[string]any) map[string]any { return map[string]any{"deviceList": []any{maps.Clone(row)}} }
	if r.URL.Path == "/v18/users/login" {
		f.logins++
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
	switch {
	case path == "device/all_list":
		reply(map[string]any{"deviceList": []any{
			map[string]any{"id": "jm01", "location": "거실"},
			map[string]any{"id": "bl01", "location": "거실"},
			map[string]any{"id": "vf01", "location": "주방"},
		}})
	case path == "device/light/all_state", path == "device/light/01/state":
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
	f.gate, f.atGate = make(chan struct{}), make(chan struct{}, 1)
	// 실패해도 붙잡아 둔 요청을 풀어야 가짜 서버가 닫힌다
	var release sync.Once
	open := func() { release.Do(func() { close(f.gate) }) }
	defer open()
	hub := device.NewHub()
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
	open()
	waitFor(t, ctx, func() bool { return len(hub.List()) == 3 })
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
