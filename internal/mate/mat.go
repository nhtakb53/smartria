package mate

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

// Doer is what Mat needs from the Bluetooth client (Client; a fake in tests).
type Doer interface {
	Do(ctx context.Context, want *bool) (Status, error)
}

// Mat shows the mat as an on/off switch, for Google Home through the Matter
// bridge (2026-12-09 사용자: 음성으로 켜고 끄기). Each read or command is one
// short Bluetooth connection, so the status is read only now and then (Poll)
// and the phone app can still get in between.
type Mat struct {
	ID     string
	Name   string
	Client Doer
	Hub    *device.Hub
	Log    *slog.Logger
	Poll   time.Duration // default 10 minutes
	Retry  time.Duration // after a failed read; default 1 minute

	mu       sync.Mutex
	on       bool // last state the mat reported
	known    bool
	failures int   // reads and commands in a row that did not get through
	want     *bool // a command waiting or on its way
	kick     chan struct{}
	once     sync.Once
}

// LostAfter is how many failed tries in a row show the mat as unreachable;
// a single one is common (the mat drops many first connections).
const LostAfter = 3

// Source is the name the mat reports itself ready under (device.Hub.Ready).
func (m *Mat) Source() string { return "mate/" + m.ID }

func (m *Mat) init() {
	m.once.Do(func() {
		if m.Poll <= 0 {
			m.Poll = 10 * time.Minute
		}
		if m.Retry <= 0 {
			m.Retry = time.Minute
		}
		if m.Log == nil {
			m.Log = slog.Default()
		}
		m.kick = make(chan struct{}, 1)
	})
}

// Run reads the mat, carries out commands and keeps its device fresh until ctx ends.
func (m *Mat) Run(ctx context.Context) {
	m.init()
	m.step(ctx)
	m.Hub.Ready(m.Source())
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.kick:
		case <-time.After(m.wait()):
		}
		m.step(ctx)
	}
}

// step sends the waiting command if there is one, else reads the status.
func (m *Mat) step(ctx context.Context) {
	m.mu.Lock()
	want := m.want
	m.mu.Unlock()

	c, cancel := context.WithTimeout(ctx, 2*time.Minute)
	s, err := m.Client.Do(c, want)
	cancel()

	m.mu.Lock()
	if want != nil && m.want == want {
		m.want = nil // done, or given up: a new command would have replaced it
	}
	again := m.want != nil
	if err != nil {
		m.failures++
		if want != nil {
			m.Log.Warn("매트 명령 실패", "on", *want, "err", err)
		} else {
			m.Log.Info("매트 읽기 실패", "failures", m.failures, "err", err)
		}
	} else {
		if !m.known || s.On() != m.on {
			m.Log.Info("매트 상태", "on", s.On(), "mode", s.Mode())
		}
		m.on, m.known, m.failures = s.On(), true, 0
	}
	m.mu.Unlock()
	m.publish()
	if again {
		m.poke()
	}
}

// wait is the time to the next read: sooner while reads fail.
func (m *Mat) wait() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failures > 0 {
		return m.Retry
	}
	return m.Poll
}

func (m *Mat) publish() {
	m.mu.Lock()
	d := device.Device{
		ID: m.ID, Kind: device.KindSwitch, Name: m.Name,
		Online:  m.known && m.failures < LostAfter,
		Pending: m.want != nil,
		State:   device.State{On: m.on},
	}
	if m.want != nil {
		d.State.On = *m.want // like the wallpad's devices: the asked-for state while on its way
	}
	m.mu.Unlock()
	m.Hub.Put(d, m)
}

func (m *Mat) poke() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// Command takes {"on":bool} and returns at once; Run sends it (8 to 10 s).
func (m *Mat) Command(id string, cmd device.Command) error {
	m.init()
	if cmd.On == nil {
		return errors.New(`매트는 {"on":bool}만 된다`)
	}
	on := *cmd.On
	m.mu.Lock()
	m.want = &on
	m.mu.Unlock()
	m.publish()
	m.poke()
	return nil
}
