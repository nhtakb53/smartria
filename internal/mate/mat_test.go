package mate

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

// fakeMat answers like the real one: a status, and a command changes it.
type fakeMat struct {
	mu    sync.Mutex
	on    bool
	fail  int // fail this many calls first
	calls []string
	gate  chan struct{} // if set, each call waits for it
}

func status(on bool) Status {
	b := blank()
	b[1] = 0x00
	if on {
		b[2] = 1
	} else {
		b[2] = ModeOff
	}
	s, _ := ParseStatus(seal(b))
	return s
}

func (f *fakeMat) Do(ctx context.Context, want *bool) (Status, error) {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	call := "read"
	if want != nil {
		call = map[bool]string{true: "on", false: "off"}[*want]
	}
	f.calls = append(f.calls, call)
	if f.fail > 0 {
		f.fail--
		return Status{}, errors.New("connection abort")
	}
	if want != nil {
		f.on = *want
	}
	return status(f.on), nil
}

func (f *fakeMat) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func get(h *device.Hub, id string) device.Device {
	for _, d := range h.List() {
		if d.ID == id {
			return d
		}
	}
	return device.Device{}
}

func TestMatReadsThenTurnsOff(t *testing.T) {
	hub := device.NewHub()
	f := &fakeMat{on: true}
	m := &Mat{ID: "mate", Name: "매트", Client: f, Hub: hub, Poll: time.Hour}
	hub.Expect(m.Source())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitFor(t, "first read", func() bool { return hub.Complete() })
	if d := get(hub, "mate"); !d.Online || !d.State.On || d.Pending || d.Kind != device.KindSwitch {
		t.Fatalf("after read: %+v", d)
	}

	off := false
	if err := hub.Command("mate", device.Command{On: &off}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "mat off", func() bool { d := get(hub, "mate"); return !d.State.On && !d.Pending })
	if got := f.log(); len(got) != 2 || got[1] != "off" {
		t.Errorf("calls %v", got)
	}
}

func TestMatShowsTheAskedStateWhileSending(t *testing.T) {
	hub := device.NewHub()
	f := &fakeMat{on: false, gate: make(chan struct{})}
	m := &Mat{ID: "mate", Name: "매트", Client: f, Hub: hub, Poll: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	f.gate <- struct{}{} // the first read
	waitFor(t, "first read", func() bool { return get(hub, "mate").Online })

	on := true
	m.Command("mate", device.Command{On: &on})
	if d := get(hub, "mate"); !d.State.On || !d.Pending {
		t.Fatalf("while sending: %+v", d)
	}
	f.gate <- struct{}{}
	waitFor(t, "mat on", func() bool { d := get(hub, "mate"); return d.State.On && !d.Pending })
}

func TestMatFailures(t *testing.T) {
	hub := device.NewHub()
	f := &fakeMat{on: true, fail: 1}
	m := &Mat{ID: "mate", Name: "매트", Client: f, Hub: hub, Poll: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	// the first read failed: nothing known yet, so not online
	waitFor(t, "published", func() bool { return get(hub, "mate").ID == "mate" })
	if d := get(hub, "mate"); d.Online {
		t.Fatalf("online before any read: %+v", d)
	}
	m.poke() // read again: now it gets through
	waitFor(t, "read", func() bool { return get(hub, "mate").Online })

	// a failed command goes back to the state the mat last reported
	f.mu.Lock()
	f.fail = 1
	f.mu.Unlock()
	off := false
	m.Command("mate", device.Command{On: &off})
	waitFor(t, "command tried", func() bool { return len(f.log()) == 3 })
	waitFor(t, "settled", func() bool { return !get(hub, "mate").Pending })
	if d := get(hub, "mate"); !d.State.On || !d.Online {
		t.Errorf("after a failed off: %+v", d)
	}
	if got := f.log(); got[2] != "off" {
		t.Errorf("calls %v", got)
	}
}
