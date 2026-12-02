package shome

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

// Adapter exposes sHome lights, floor heating (boiler bl) and ventilation as
// smartria devices. Gas valve and the all-off switch are deliberately left out.
type Adapter struct {
	C     *Client
	Hub   *device.Hub
	Log   *slog.Logger
	Poll  time.Duration     // normal poll interval (>= 30s recommended)
	Names map[string]string // optional display names by device id

	mu        sync.Mutex
	raw       map[string]Entry  // last state row by device id
	locations map[string]string // all_list id (jm01, bl01, vf01) -> location
	pending   map[string]bool
	devLocks  map[string]*sync.Mutex
	fastUntil time.Time
	wake      chan struct{}
}

type kindInfo struct {
	kind   string
	prefix string // all_list id prefix (jm, bl, vf)
	path   string // API path segment
	idBase string // smartria id prefix
}

var kinds = []kindInfo{
	{device.KindLight, "jm", "light", "light-"},
	{device.KindHeater, "bl", "boiler/bl", "heater-"},
	{device.KindFan, "vf", "fan", "fan-"},
}

func kindOf(id string) (kindInfo, string, bool) {
	for _, k := range kinds {
		if addr, ok := strings.CutPrefix(id, k.idBase); ok {
			return k, addr, true
		}
	}
	return kindInfo{}, "", false
}

// Run logs in, polls and keeps devices fresh until ctx ends.
func (a *Adapter) Run(ctx context.Context) {
	a.raw = map[string]Entry{}
	a.locations = map[string]string{}
	a.pending = map[string]bool{}
	a.devLocks = map[string]*sync.Mutex{}
	a.wake = make(chan struct{}, 1)
	if a.Poll < 15*time.Second {
		a.Poll = 30 * time.Second
	}
	backoff := 30 * time.Second
	for ctx.Err() == nil {
		err := a.C.Login(ctx)
		if err == nil {
			break
		}
		a.setAllOnline(false)
		wait := backoff
		if errors.Is(err, ErrLocked) {
			// 잠금이나 비밀번호 오류: 다시 시도하면 잠금이 늘어난다. 길게 쉰다.
			wait = 30 * time.Minute
		} else if backoff < 5*time.Minute {
			backoff *= 2
		}
		a.Log.Error("sHome 로그인 실패", "err", err, "retry_in", wait)
		if !sleep(ctx, wait) {
			return
		}
	}
	a.Log.Info("sHome 로그인", "mhps", a.C.IsMHPS())
	a.loadLocations(ctx)

	for ctx.Err() == nil {
		a.poll(ctx)
		a.mu.Lock()
		interval := a.Poll
		if time.Now().Before(a.fastUntil) {
			interval = 3 * time.Second
		}
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-a.wake:
		case <-time.After(interval):
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// call runs an API call and re-logs in once if the token expired.
func (a *Adapter) call(ctx context.Context, path string, args ...string) (map[string]any, error) {
	v, err := a.C.Get(ctx, path, args...)
	if errors.Is(err, ErrUnauthorized) {
		a.Log.Info("sHome 토큰 만료, 다시 로그인")
		if lerr := a.C.Login(ctx); lerr != nil {
			return nil, lerr
		}
		v, err = a.C.Get(ctx, path, args...)
	}
	return v, err
}

func (a *Adapter) loadLocations(ctx context.Context) {
	v, err := a.call(ctx, "device/all_list")
	if err != nil {
		a.Log.Warn("기기 목록 조회 실패", "err", err)
		return
	}
	a.mu.Lock()
	for _, e := range List(v) {
		a.locations[e.S("id")] = e.S("location")
	}
	a.mu.Unlock()
}

func (a *Adapter) poll(ctx context.Context) {
	for _, k := range kinds {
		v, err := a.call(ctx, "device/"+k.path+"/all_state")
		if err != nil {
			a.Log.Warn("상태 조회 실패", "kind", k.kind, "err", err)
			continue
		}
		for _, e := range List(v) {
			addr := e.S("address")
			if addr == "" {
				continue
			}
			id := k.idBase + addr
			a.mu.Lock()
			a.raw[id] = e
			busy := a.pending[id]
			a.mu.Unlock()
			if !busy {
				a.publish(id)
			}
		}
	}
}

func (a *Adapter) setAllOnline(on bool) {
	for _, d := range a.Hub.List() {
		if _, _, ok := kindOf(d.ID); ok && d.Online != on {
			d.Online = on
			a.Hub.Put(d, nil)
		}
	}
}

func num(s string) *float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &f
}

var flowToSpeed = map[string]string{"1": device.SpeedHigh, "2": device.SpeedMedium, "3": device.SpeedLow}
var speedToFlow = map[string]string{device.SpeedHigh: "1", device.SpeedMedium: "2", device.SpeedLow: "3"}

// build turns the last raw row into a Device. Caller must not hold a.mu.
func (a *Adapter) build(id string) (device.Device, bool) {
	k, addr, ok := kindOf(id)
	if !ok {
		return device.Device{}, false
	}
	a.mu.Lock()
	e, have := a.raw[id]
	loc := a.locations[k.prefix+addr]
	pend := a.pending[id]
	a.mu.Unlock()
	if !have {
		return device.Device{}, false
	}
	d := device.Device{ID: id, Kind: k.kind, Online: e.S("status") == "0" || e.S("status") == "", Pending: pend}
	name := a.Names[id]
	switch k.kind {
	case device.KindLight:
		if name == "" {
			name = loc
		}
		d.State.On = e.S("power") == "1"
	case device.KindHeater:
		if name == "" {
			name = strings.TrimSpace(loc + " 난방")
		}
		d.State.On = e.S("powerRoom") == "1"
		d.State.Current = num(e.S("heatingRoom"))
		d.State.Target = num(e.S("heatingDesireRoom"))
		d.State.Min, d.State.Max = device.F(5), device.F(40)
	case device.KindFan:
		if name == "" {
			name = strings.TrimSpace(loc + " 환기")
		}
		d.State.On = e.S("power") == "1"
		d.State.Speed = flowToSpeed[e.S("flowRate")]
	}
	if name == "" {
		name = id
	}
	d.Name = name
	return d, true
}

func (a *Adapter) publish(id string) {
	if d, ok := a.build(id); ok {
		a.Hub.Put(d, a)
	}
}

// ---------------------------------------------------------------- commands

type step struct {
	label     string
	path      string
	args      []string
	key, want string // state field to verify
}

// Command validates a command, shows it optimistically and applies it in the background.
func (a *Adapter) Command(id string, cmd device.Command) error {
	k, addr, ok := kindOf(id)
	if !ok {
		return device.ErrUnknownDevice
	}
	a.mu.Lock()
	e, have := a.raw[id]
	a.mu.Unlock()
	if !have {
		return device.ErrUnknownDevice
	}
	var steps []step
	switch k.kind {
	case device.KindLight:
		if cmd.On == nil {
			return errors.New(`light needs {"on":bool}`)
		}
		p := b2s(*cmd.On)
		steps = append(steps, step{"power " + p, fmt.Sprintf("device/light/%s/power/%s", addr, p), []string{addr, p}, "power", p})
	case device.KindHeater:
		water := "0"
		if e.S("powerWater") == "1" {
			water = "1"
		}
		if cmd.On != nil {
			p := b2s(*cmd.On)
			steps = append(steps, step{"power " + p, fmt.Sprintf("device/boiler/bl/%s/power/%s/%s", addr, p, water), []string{addr, p, water}, "powerRoom", p})
		}
		if cmd.Target != nil {
			t := strconv.Itoa(int(math.Max(5, math.Min(40, math.Round(*cmd.Target)))))
			steps = append(steps, step{"target " + t, fmt.Sprintf("device/boiler/bl/%s/one_function/heatingdesireroom/%s", addr, t), []string{addr, "heatingdesireroom", t}, "heatingDesireRoom", t})
		}
		if len(steps) == 0 {
			return errors.New(`heater needs {"on":bool} or {"target":number}`)
		}
	case device.KindFan:
		if cmd.Speed != "" {
			flow, ok := speedToFlow[cmd.Speed]
			if !ok {
				return fmt.Errorf("unknown speed %q", cmd.Speed)
			}
			if e.S("power") != "1" {
				steps = append(steps, step{"power 1", fmt.Sprintf("device/fan/%s/power/1", addr), []string{addr, "1"}, "power", "1"})
			}
			steps = append(steps, step{"flow " + flow, fmt.Sprintf("device/fan/%s/one_function/flowrate/%s", addr, flow), []string{addr, "flowrate", flow}, "flowRate", flow})
		} else if cmd.On != nil {
			p := b2s(*cmd.On)
			steps = append(steps, step{"power " + p, fmt.Sprintf("device/fan/%s/power/%s", addr, p), []string{addr, p}, "power", p})
		} else {
			return errors.New(`fan needs {"on":bool} or {"speed":"low|medium|high"}`)
		}
	}

	// 낙관적 표시: 바로 바뀐 것처럼 보여 주고 pending을 켠다.
	a.mu.Lock()
	opt := Entry{}
	for k2, v := range e {
		opt[k2] = v
	}
	for _, s := range steps {
		opt[s.key] = s.want
	}
	a.raw[id] = opt
	a.pending[id] = true
	lock := a.devLocks[id]
	if lock == nil {
		lock = &sync.Mutex{}
		a.devLocks[id] = lock
	}
	a.mu.Unlock()
	a.publish(id)

	go a.apply(id, k, addr, steps, lock)
	return nil
}

func b2s(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (a *Adapter) apply(id string, k kindInfo, addr string, steps []step, lock *sync.Mutex) {
	lock.Lock()
	defer lock.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var last Entry
	for _, s := range steps {
		start := time.Now()
		got, err := a.runStep(ctx, k, addr, s)
		if got != nil {
			last = got
		}
		if err != nil {
			a.Log.Warn("명령 실패", "device", id, "step", s.label, "err", err)
			break
		}
		a.Log.Info("명령 완료", "device", id, "step", s.label, "took", time.Since(start).Round(100*time.Millisecond))
	}
	a.mu.Lock()
	if last != nil {
		a.raw[id] = last
	}
	a.pending[id] = false
	a.fastUntil = time.Now().Add(15 * time.Second)
	a.mu.Unlock()
	a.publish(id)
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// runStep sends one command and polls the device until the state matches.
// It resends once if nothing changed after 8s, like the reference integration.
func (a *Adapter) runStep(ctx context.Context, k kindInfo, addr string, s step) (Entry, error) {
	if _, err := a.call(ctx, s.path, s.args...); err != nil {
		return nil, err
	}
	start := time.Now()
	resent := false
	var last Entry
	for time.Since(start) < 30*time.Second {
		if !sleep(ctx, 2*time.Second) {
			return last, ctx.Err()
		}
		v, err := a.call(ctx, fmt.Sprintf("device/%s/%s/state", k.path, addr), addr)
		if err == nil {
			if l := List(v); len(l) > 0 {
				last = l[0]
			} else {
				last = Entry(v)
			}
			if last.S(s.key) == s.want {
				return last, nil
			}
		}
		if !resent && time.Since(start) > 8*time.Second {
			resent = true
			a.Log.Info("반영되지 않아 다시 보냄", "path", s.path)
			if _, err := a.call(ctx, s.path, s.args...); err != nil {
				return last, err
			}
		}
	}
	return last, fmt.Errorf("%s=%s 반영 확인 실패", s.key, s.want)
}
