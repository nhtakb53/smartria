package shome

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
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
	Poll  time.Duration     // normal poll interval; commands read the device themselves, so this only keeps displays fresh
	Names map[string]string // optional display names by device id
	// OfflineAfter: a kind whose state reads keep failing this long is shown
	// offline until a read works again. Default 3 minutes.
	OfflineAfter time.Duration

	mu        sync.Mutex
	raw       map[string]Entry  // last state row read from sHome, by device id
	locations map[string]string // all_list id (jm01, bl01, vf01) -> location
	pending   map[string]bool
	queue     map[string][]device.Command // per device: [0] is being applied, the rest wait in order
	want      map[string]Entry            // fields the queued commands will set, shown until they finish
	confirmed map[string]time.Time        // when a command last left a confirmed row in raw
	failSince map[string]time.Time        // by kind: first failed read in the current run of failures
	downSaid  map[string]bool             // by kind: "offline" was already logged
	fastUntil time.Time
	wake      chan struct{}
	pollFloor time.Duration // smallest Poll allowed; tests lower it
}

// Source is the name the adapter reports itself ready under (device.Hub.Ready)
// once one poll has read every kind.
const Source = "shome"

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
	a.queue = map[string][]device.Command{}
	a.want = map[string]Entry{}
	a.confirmed = map[string]time.Time{}
	a.failSince = map[string]time.Time{}
	a.downSaid = map[string]bool{}
	a.wake = make(chan struct{}, 1)
	floor := a.pollFloor
	if floor == 0 {
		floor = 15 * time.Second
	}
	if a.Poll < floor {
		a.Poll = time.Minute
	}
	if a.OfflineAfter <= 0 {
		a.OfflineAfter = 3 * time.Minute
	}
	backoff := 30 * time.Second
	for ctx.Err() == nil {
		err := a.C.Login(ctx)
		if err == nil {
			break
		}
		if errors.Is(err, ErrLocked) {
			a.halt(err)
			return
		}
		// 네트워크 오류나 서버 오류: 로그인 판정이 아니라서 간격을 늘려 가며 다시 시도한다.
		wait := backoff
		if backoff < 5*time.Minute {
			backoff *= 2
		}
		a.Log.Error("sHome 로그인 실패", "err", err, "retry_in", wait)
		if !sleep(ctx, wait) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	a.Log.Info("sHome 로그인", "mhps", a.C.IsMHPS())
	a.loadLocations(ctx)

	for ctx.Err() == nil {
		if err := a.poll(ctx); err != nil {
			a.halt(err)
			return
		}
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

// halt stops all sHome traffic after a refused login. Trying again would
// extend the lock, so it waits for a person to check the account and restart.
// The process keeps running: exiting would make systemd restart it and log in again.
func (a *Adapter) halt(err error) {
	a.setAllOnline(false)
	a.Log.Error("sHome이 로그인을 거절했다. 잠금이 늘지 않게 sHome 연결을 멈춘다. "+
		"sHome 앱에서 계정과 비밀번호를 확인하고 설정 파일을 고친 뒤 서버를 다시 시작한다", "err", err)
}

// call runs an API call and logs in again once if the token expired.
// Concurrent callers with the same expired token share one login.
func (a *Adapter) call(ctx context.Context, path string, args ...string) (map[string]any, error) {
	stale := a.C.Token()
	v, err := a.C.Get(ctx, path, args...)
	if errors.Is(err, ErrUnauthorized) {
		a.Log.Info("sHome 토큰 만료, 다시 로그인")
		if lerr := a.C.Relogin(ctx, stale); lerr != nil {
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

// poll refreshes every kind. It returns an error only when sHome refused a login.
//
// It publishes everything it read in one go after the last kind. Reading takes
// several seconds (heaters alone took about 5s), and right after a restart a
// reader that came in between kinds would see only some devices; the bridge
// would take the rest as removed. Now a reader sees none or all of them.
func (a *Adapter) poll(ctx context.Context) error {
	var ids []string
	readAll := true
	for _, k := range kinds {
		asked := time.Now()
		v, err := a.call(ctx, "device/"+k.path+"/all_state")
		if errors.Is(err, ErrLocked) {
			return err
		}
		if err != nil {
			readAll = false
			a.Log.Warn("상태 조회 실패", "kind", k.kind, "err", err)
			a.mu.Lock()
			if a.failSince[k.kind].IsZero() {
				a.failSince[k.kind] = asked
			}
			a.mu.Unlock()
			continue
		}
		a.mu.Lock()
		recovered := a.downSaid[k.kind]
		delete(a.failSince, k.kind)
		delete(a.downSaid, k.kind)
		a.mu.Unlock()
		if recovered {
			a.Log.Info("sHome 응답이 돌아왔다. 다시 연결됨으로 표시", "kind", k.kind)
		}
		for _, e := range List(v) {
			addr := e.S("address")
			if addr == "" {
				continue
			}
			id := k.idBase + addr
			a.mu.Lock()
			// 명령을 적용 중인 기기, 그리고 이 응답을 요청한 뒤에 명령이 끝나 더 새 상태를
			// 아는 기기는 덮지 않는다. 덮으면 방금 확인한 상태가 옛 상태로 잠깐 되돌아간다.
			skip := a.pending[id] || a.confirmed[id].After(asked)
			if !skip {
				a.raw[id] = e
			}
			a.mu.Unlock()
			if !skip {
				ids = append(ids, id)
			}
		}
	}
	// 읽기가 오래 실패한 종류의 기기는 연결 끊김으로 내보낸다. 마지막 상태를 계속 온라인으로
	// 보여 주면 네트워크나 sHome이 멈춘 것을 모른 채 명령을 보내게 된다.
	for _, k := range kinds {
		a.mu.Lock()
		down := a.downLocked(k.kind)
		first := down && !a.downSaid[k.kind]
		if first {
			a.downSaid[k.kind] = true
		}
		since := a.failSince[k.kind]
		if down {
			for id := range a.raw {
				if strings.HasPrefix(id, k.idBase) {
					ids = append(ids, id)
				}
			}
		}
		a.mu.Unlock()
		if first {
			a.Log.Warn("sHome에서 상태를 계속 읽지 못해 연결 끊김으로 표시", "kind", k.kind, "since", since.Format(time.TimeOnly))
		}
	}
	var ds []device.Device
	for _, id := range ids {
		if d, ok := a.build(id); ok {
			ds = append(ds, d)
		}
	}
	a.Hub.PutAll(ds, a)
	if readAll {
		// 모든 종류를 한 번 읽어 내보냈다. 이제부터 목록에 없는 sHome 기기는 정말 없는 것이다.
		a.Hub.Ready(Source)
	}
	return nil
}

// downLocked reports whether reads of kind have failed for OfflineAfter or longer. Caller holds a.mu.
func (a *Adapter) downLocked(kind string) bool {
	t := a.failSince[kind]
	return !t.IsZero() && time.Since(t) >= a.OfflineAfter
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
	if w := a.want[id]; w != nil {
		e = merge(e, w) // 명령이 남아 있으면 마지막으로 요청한 상태를 보여 준다
	}
	loc := a.locations[k.prefix+addr]
	pend := a.pending[id]
	down := a.downLocked(k.kind)
	a.mu.Unlock()
	if !have {
		return device.Device{}, false
	}
	online := a.C.Refused() == nil && !down && (e.S("status") == "0" || e.S("status") == "")
	d := device.Device{ID: id, Kind: k.kind, Online: online, Pending: pend}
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
	if err := a.C.Refused(); err != nil {
		return err
	}
	steps, err := plan(k, addr, e, cmd)
	if err != nil {
		return err
	}

	// 낙관적 표시: 바로 바뀐 것처럼 보여 주고 pending을 켠다. 앞 명령이 끝나도
	// 뒤에 줄 선 명령이 있으면 이 표시를 유지한다(끝난 명령의 결과로 잠깐 되돌아가지 않게).
	a.mu.Lock()
	w := a.want[id]
	if w == nil {
		w = Entry{}
		a.want[id] = w
	}
	for _, s := range steps {
		w[s.key] = s.want
	}
	a.pending[id] = true
	q := a.queue[id]
	if len(q) >= 2 {
		// 아직 시작하지 않은 명령과 합친다. 켜기·끄기·온도는 마지막 값만 보내면 된다.
		q[len(q)-1] = mergeCommand(q[len(q)-1], cmd)
	} else {
		q = append(q, cmd)
	}
	a.queue[id] = q
	start := len(q) == 1
	a.mu.Unlock()
	a.publish(id)

	if start {
		go a.work(id, k, addr)
	}
	return nil
}

// mergeCommand folds cmd into an earlier command that has not started yet.
// For each field, the newer command wins.
func mergeCommand(old, cmd device.Command) device.Command {
	out := old
	if cmd.Target != nil {
		out.Target = cmd.Target
	}
	if cmd.Speed != "" {
		out.Speed, out.On = cmd.Speed, nil // 단 지정은 켜기를 포함한다
	}
	if cmd.On != nil {
		out.On = cmd.On
		if !*cmd.On {
			out.Speed = ""
		}
	}
	return out
}

// work applies one device's commands in the order they came, one at a time.
// (sync.Mutex does not keep order: on, off, on could end up off.)
func (a *Adapter) work(id string, k kindInfo, addr string) {
	fresh := false
	for {
		a.mu.Lock()
		cmd, base := a.queue[id][0], a.raw[id]
		a.mu.Unlock()

		last, sent, known := a.apply(id, k, addr, cmd, base, fresh)

		a.mu.Lock()
		a.raw[id] = last
		if known {
			a.confirmed[id] = time.Now()
		}
		a.queue[id] = a.queue[id][1:]
		done := len(a.queue[id]) == 0
		if done {
			delete(a.queue, id)
			delete(a.want, id)
			a.pending[id] = false
		}
		if sent {
			a.fastUntil = time.Now().Add(15 * time.Second)
		}
		a.mu.Unlock()
		a.publish(id)
		// 보낸 게 있으면 빠르게 다시 읽고, 로그인이 거절됐으면 Run이 바로 멈추게 깨운다.
		if sent || a.C.Refused() != nil {
			select {
			case a.wake <- struct{}{}:
			default:
			}
		}
		if done {
			return
		}
		fresh = known
	}
}

// plan turns a command into API steps. e is the device row the steps rely on
// (the hot water flag of a heater, whether a fan is on). It keeps steps that
// are already true; apply drops those after reading the device.
func plan(k kindInfo, addr string, e Entry, cmd device.Command) ([]step, error) {
	var steps []step
	switch k.kind {
	case device.KindLight:
		if cmd.On == nil {
			return nil, errors.New(`light needs {"on":bool}`)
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
			return nil, errors.New(`heater needs {"on":bool} or {"target":number}`)
		}
	case device.KindFan:
		if cmd.Speed != "" {
			flow, ok := speedToFlow[cmd.Speed]
			if !ok {
				return nil, fmt.Errorf("unknown speed %q", cmd.Speed)
			}
			if e.S("power") != "1" {
				steps = append(steps, step{"power 1", fmt.Sprintf("device/fan/%s/power/1", addr), []string{addr, "1"}, "power", "1"})
			}
			steps = append(steps, step{"flow " + flow, fmt.Sprintf("device/fan/%s/one_function/flowrate/%s", addr, flow), []string{addr, "flowrate", flow}, "flowRate", flow})
		} else if cmd.On != nil {
			p := b2s(*cmd.On)
			steps = append(steps, step{"power " + p, fmt.Sprintf("device/fan/%s/power/%s", addr, p), []string{addr, p}, "power", p})
		} else {
			return nil, errors.New(`fan needs {"on":bool} or {"speed":"low|medium|high"}`)
		}
	}
	return steps, nil
}

func b2s(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// apply sends a command and confirms each step. The last poll may be a minute
// old and the wall switch or the wallpad may have changed the device since.
//
// Lights and heaters are sent straight away: their commands are absolute
// values (power 0/1, setpoint), so sending one that is already true does
// nothing, and the extra read costs about 2s (measured). A heater's power
// command also carries a hot water flag; this home has district heating and
// every hot water field is empty, so it is always 0 and a stale row cannot
// flip it. Fans are read first: a fan that is off must be switched on before
// its speed is set. Steps the fresh read shows are already true are not sent.
//
// fresh means base was confirmed moments ago by the previous command for the
// same device; then nothing is read and steps already true are skipped.
// It returns the device row it ended with, whether anything was sent, and
// whether that row is known to be current (read or confirmed just now).
func (a *Adapter) apply(id string, k kindInfo, addr string, cmd device.Command, base Entry, fresh bool) (last Entry, sent, known bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	last = base
	steps, _ := plan(k, addr, base, cmd)
	if k.kind == device.KindFan && !fresh {
		row, err := a.readState(ctx, k, addr)
		switch {
		case err == nil:
			last, fresh = merge(base, row), true
			steps, _ = plan(k, addr, last, cmd)
		case errors.Is(err, ErrLocked):
			return last, false, false
		default:
			a.Log.Warn("명령 전 상태 읽기 실패, 마지막으로 안 상태 기준으로 보냄", "device", id, "err", err)
		}
	}
	if fresh {
		steps = slices.DeleteFunc(steps, func(s step) bool { return sameValue(last.S(s.key), s.want) })
		if len(steps) == 0 {
			a.Log.Info("이미 그 상태라 보내지 않음", "device", id)
			return last, false, true
		}
	}

	known = true
	for _, s := range steps {
		start := time.Now()
		got, err := a.runStep(ctx, k, addr, s)
		sent = true
		if got != nil {
			last = merge(last, got)
		}
		if err != nil {
			a.Log.Warn("명령 실패", "device", id, "step", s.label, "err", err)
			return last, sent, false
		}
		a.Log.Info("명령 완료", "device", id, "step", s.label, "took", time.Since(start).Round(100*time.Millisecond))
	}
	return last, sent, known
}

// readState reads one device's current row.
func (a *Adapter) readState(ctx context.Context, k kindInfo, addr string) (Entry, error) {
	v, err := a.call(ctx, fmt.Sprintf("device/%s/%s/state", k.path, addr), addr)
	if err != nil {
		return nil, err
	}
	if l := List(v); len(l) > 0 {
		return l[0], nil
	}
	return Entry(v), nil
}

// merge returns base overlaid with top. A one-device state answer may lack
// fields that all_state has (the hot water flag, say); those keep base's value.
func merge(base, top Entry) Entry {
	out := maps.Clone(base)
	if out == nil {
		out = Entry{}
	}
	maps.Copy(out, top)
	return out
}

// sameValue compares API values loosely: "22", "22.0" and 22 are the same.
func sameValue(a, b string) bool {
	if a == b {
		return true
	}
	x, errX := strconv.ParseFloat(a, 64)
	y, errY := strconv.ParseFloat(b, 64)
	return errX == nil && errY == nil && x == y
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
		got, err := a.readState(ctx, k, addr)
		if errors.Is(err, ErrLocked) {
			return last, err
		}
		if err == nil {
			last = got
			if sameValue(last.S(s.key), s.want) {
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
