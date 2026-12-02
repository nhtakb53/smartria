// Package feeder shows a Tuya pet feeder (Pebblepet IPF-W100, Tuya category
// cwwsq, protocol 3.4) as one on/off switch per configured portion count, so
// Google Home can feed by voice ("… 5번 켜 줘", or a routine phrase).
// Turning a switch on feeds that many portions; it turns itself off when the
// feeder reports the feed done. Turning it off does nothing.
//
// Data points (from the Tuya cloud data model, 2026-12-03):
//
//	3  manual_feed  rw 1..36 portions
//	4  feed_state   ro standby | feeding | done
//	13 fault        ro bitmap food_jam, food_shortages, food_run_out, desiccant, battery_low, device_stuck, bat_powered
//	14 feed_report  ro portions actually fed
//	24 factory_reset — never written here
package feeder

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
	"github.com/nhtakb53/smartria/internal/tuya"
)

const (
	dpManualFeed = "3"
	dpFeedState  = "4"
	dpFault      = 13
	dpFeedReport = 14
	maxPortions  = 36
)

var faultNames = []string{"사료 막힘", "사료 부족", "사료 없음", "제습제 교체", "배터리 부족", "기기 걸림", "배터리 전원"}

// Conn is what the feeder needs from the device (tuya.Device).
type Conn interface {
	Status(ctx context.Context) (map[string]any, error)
	Set(ctx context.Context, dps map[string]any) (map[string]any, error)
}

// Feeder is one feeder.
type Feeder struct {
	Dev      Conn
	Relocate func(ctx context.Context) error // finds the device again after its IP changed; optional
	Name     string                          // switch names are "<Name> <n>번"
	Buttons  []int                           // portions, one switch each
	Hub      *device.Hub
	Log      *slog.Logger
	Poll     time.Duration // status reads; default 1 minute
	Cooldown time.Duration // a feed this soon after the last is ignored; default 1 minute
	FeedWait time.Duration // how long to watch one feed; default 2 minutes
	StepWait time.Duration // between reads while feeding; default 2 seconds

	mu         sync.Mutex
	online     bool
	fails      int
	fault      int
	feeding    int // portions being fed now, 0 when idle
	lastFeed   time.Time
	lastLocate time.Time
	kick       chan struct{}
	once       sync.Once
}

// Source is the name the feeder reports itself ready under (device.Hub.Ready).
func (f *Feeder) Source() string { return "feeder" }

func switchID(n int) string { return "feeder-" + strconv.Itoa(n) }

func (f *Feeder) init() {
	f.once.Do(func() {
		if f.Poll <= 0 {
			f.Poll = time.Minute
		}
		if f.Cooldown <= 0 {
			f.Cooldown = time.Minute
		}
		if f.FeedWait <= 0 {
			f.FeedWait = 2 * time.Minute
		}
		if f.StepWait <= 0 {
			f.StepWait = 2 * time.Second
		}
		if f.Name == "" {
			f.Name = "급식"
		}
		f.kick = make(chan struct{}, 1)
	})
}

// Run reads the feeder and keeps its switches fresh until ctx ends.
func (f *Feeder) Run(ctx context.Context) {
	f.init()
	f.refresh(ctx)
	f.publish()
	f.Hub.Ready(f.Source())
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.kick:
		case <-time.After(f.Poll):
		}
		f.refresh(ctx)
		f.publish()
	}
}

func (f *Feeder) refresh(ctx context.Context) {
	rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dps, err := f.Dev.Status(rctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		f.fails++
		if f.fails == 2 {
			f.Log.Warn("급식기를 읽지 못함. 연결 끊김으로 표시", "err", err)
		}
		if f.fails >= 2 {
			f.online = false
		}
		f.relocateLocked(ctx)
		return
	}
	if !f.online && f.fails >= 2 {
		f.Log.Info("급식기 다시 연결됨")
	}
	f.fails, f.online = 0, true
	if v, ok := tuya.Int(dps, dpFault); ok && v != f.fault {
		f.fault = v
		f.Log.Info("급식기 알림 바뀜", "fault", describeFault(v))
	}
}

// relocateLocked looks for the device's new address, at most once a minute. Caller holds f.mu.
func (f *Feeder) relocateLocked(ctx context.Context) {
	if f.Relocate == nil || time.Since(f.lastLocate) < time.Minute {
		return
	}
	f.lastLocate = time.Now()
	go func() {
		lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := f.Relocate(lctx); err != nil {
			f.Log.Warn("급식기 주소를 다시 찾지 못함", "err", err)
			return
		}
		select {
		case f.kick <- struct{}{}:
		default:
		}
	}()
}

func describeFault(v int) string {
	var out []string
	for i, name := range faultNames {
		if v&(1<<i) != 0 {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return "없음"
	}
	return strings.Join(out, ", ")
}

func (f *Feeder) publish() {
	f.mu.Lock()
	ds := make([]device.Device, 0, len(f.Buttons))
	for _, n := range f.Buttons {
		busy := f.feeding == n
		ds = append(ds, device.Device{
			ID: switchID(n), Kind: device.KindSwitch, Name: fmt.Sprintf("%s %d번", f.Name, n),
			Online: f.online, Pending: busy, State: device.State{On: busy},
		})
	}
	f.mu.Unlock()
	f.Hub.PutAll(ds, f)
}

// Command feeds for {"on":true}. {"on":false} is accepted and does nothing.
func (f *Feeder) Command(id string, cmd device.Command) error {
	f.init()
	n := 0
	for _, b := range f.Buttons {
		if switchID(b) == id {
			n = b
		}
	}
	if n < 1 || n > maxPortions {
		return device.ErrUnknownDevice
	}
	if cmd.On == nil {
		return errors.New(`switch needs {"on":bool}`)
	}
	if !*cmd.On {
		return nil // 끄기는 할 일이 없다. 급식이 끝나면 스스로 꺼진다
	}
	f.mu.Lock()
	if f.feeding > 0 || time.Since(f.lastFeed) < f.Cooldown {
		f.mu.Unlock()
		f.Log.Info("방금 급식해서 이번 명령은 무시", "portions", n, "cooldown", f.Cooldown)
		return nil
	}
	f.feeding, f.lastFeed = n, time.Now()
	f.mu.Unlock()
	f.publish()
	go f.feed(n)
	return nil
}

// feed sends one manual feed and watches it until the feeder reports it done.
func (f *Feeder) feed(n int) {
	defer func() {
		f.mu.Lock()
		f.feeding = 0
		f.mu.Unlock()
		f.publish()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), f.FeedWait+30*time.Second)
	defer cancel()
	if _, err := f.Dev.Set(ctx, map[string]any{dpManualFeed: n}); err != nil {
		f.Log.Warn("급식 명령 실패", "portions", n, "err", err)
		f.mu.Lock()
		f.relocateLocked(context.Background())
		f.mu.Unlock()
		return
	}
	f.Log.Info("급식 명령 보냄", "portions", n)
	started := time.Now()
	sawFeeding := false
	for time.Since(started) < f.FeedWait {
		select {
		case <-ctx.Done():
			return
		case <-time.After(f.StepWait):
		}
		dps, err := f.Dev.Status(ctx)
		if err != nil {
			continue
		}
		state, _ := dps[dpFeedState].(string)
		if state == "feeding" {
			sawFeeding = true
		}
		if state == "done" || (sawFeeding && state == "standby") {
			report, _ := tuya.Int(dps, dpFeedReport)
			f.Log.Info("급식 끝", "portions", n, "report", report, "took", time.Since(started).Round(time.Second))
			return
		}
	}
	f.Log.Warn("급식이 끝났다는 보고를 받지 못함", "portions", n, "waited", f.FeedWait)
}

// ParseButtons reads "5" or "1,3,5" into portion counts.
func ParseButtons(s string) ([]int, error) {
	var out []int
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > maxPortions {
			return nil, fmt.Errorf("급식 횟수 %q는 1~%d 사이 정수여야 한다", p, maxPortions)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, errors.New("급식 횟수가 비어 있다")
	}
	return out, nil
}
