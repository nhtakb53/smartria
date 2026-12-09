package device

import (
	"sync"
	"testing"
	"time"
)

// fan is a controller that records commands and, like the sHome adapter,
// shows the asked-for state at once while the command is pending.
type fan struct {
	h    *Hub
	mu   sync.Mutex
	cmds []Command
}

func (f *fan) Command(id string, c Command) error {
	f.mu.Lock()
	f.cmds = append(f.cmds, c)
	f.mu.Unlock()
	d, _ := f.h.Get(id)
	d.Pending = true
	if c.Speed != "" {
		d.State.On, d.State.Speed = true, c.Speed
	}
	if c.On != nil {
		d.State.On = *c.On
	}
	f.h.Put(d, nil)
	return nil
}

// done finishes the pending command the way the wallpad does.
func (f *fan) done(id string) {
	d, _ := f.h.Get(id)
	d.Pending = false
	f.h.Put(d, nil)
}

// manual fires timers only when the test says so.
type manual struct {
	fns []func()
}

type stopped struct{ on *bool }

func (s stopped) Stop() bool { *s.on = false; return true }

func (m *manual) after(_ time.Duration, f func()) stopper {
	on := true
	m.fns = append(m.fns, func() {
		if on {
			f()
		}
	})
	return stopped{&on}
}

func newFanHub(t *testing.T) (*Hub, *fan, *manual) {
	t.Helper()
	h := NewHub()
	m := &manual{}
	h.after = m.after
	f := &fan{h: h}
	h.Put(Device{ID: "fan-01", Kind: KindFan, Online: true, State: State{Speed: SpeedMedium}}, f)
	return h, f, m
}

func TestTimerStartsAnOffFanAndTurnsItOff(t *testing.T) {
	h, f, m := newFanHub(t)
	if err := h.SetTimer("fan-01", 30, SpeedMedium, ByScreen); err != nil {
		t.Fatal(err)
	}
	d, _ := h.Get("fan-01")
	if !d.State.On || d.Timer == nil || d.Timer.Minutes != 30 {
		t.Fatalf("after setting a timer on an off fan: %+v timer %+v", d.State, d.Timer)
	}
	f.done("fan-01")
	if d, _ := h.Get("fan-01"); d.Timer == nil {
		t.Fatal("the timer went when the fan came on")
	}

	m.fns[0]() // the time has come
	f.done("fan-01")
	d, _ = h.Get("fan-01")
	if d.State.On || d.Timer != nil {
		t.Fatalf("after the timer: %+v timer %+v", d.State, d.Timer)
	}
	if len(f.cmds) != 2 || f.cmds[1].On == nil || *f.cmds[1].On {
		t.Fatalf("commands: %+v; want speed, then off", f.cmds)
	}
	if d.Changed == nil || d.Changed.By != ByTimer {
		t.Fatalf("changed: %+v; want by timer", d.Changed)
	}
}

func TestTimerGoesWhenTheFanIsTurnedOff(t *testing.T) {
	h, f, m := newFanHub(t)
	d, _ := h.Get("fan-01")
	d.State.On = true
	h.Put(d, nil)
	if err := h.SetTimer("fan-01", 60, SpeedMedium, ByScreen); err != nil {
		t.Fatal(err)
	}
	if len(f.cmds) != 0 {
		t.Fatalf("a running fan got commands: %+v", f.cmds)
	}
	// someone turns it off at the wallpad; the next read shows it off
	d, _ = h.Get("fan-01")
	d.State.On = false
	h.Put(d, nil)
	if d, _ := h.Get("fan-01"); d.Timer != nil {
		t.Fatal("the timer stayed after the fan was turned off")
	}
	m.fns[0]()
	if len(f.cmds) != 0 {
		t.Fatalf("a removed timer still sent: %+v", f.cmds)
	}
}

func TestTimerCanBeRemovedOrReplaced(t *testing.T) {
	h, f, m := newFanHub(t)
	_ = h.SetTimer("fan-01", 30, SpeedMedium, ByScreen)
	f.done("fan-01")
	_ = h.SetTimer("fan-01", 120, SpeedMedium, ByScreen)
	if d, _ := h.Get("fan-01"); d.Timer == nil || d.Timer.Minutes != 120 {
		t.Fatalf("replaced timer: %+v", d.Timer)
	}
	m.fns[0]() // the first timer, replaced: nothing happens
	if d, _ := h.Get("fan-01"); !d.State.On {
		t.Fatal("a replaced timer turned the fan off")
	}
	_ = h.SetTimer("fan-01", 0, "", ByScreen)
	if d, _ := h.Get("fan-01"); d.Timer != nil {
		t.Fatal("timer 0 did not remove it")
	}
	m.fns[1]()
	if d, _ := h.Get("fan-01"); !d.State.On || len(f.cmds) != 1 {
		t.Fatalf("a removed timer acted: on=%v cmds=%+v", d.State.On, f.cmds)
	}
	if err := h.SetTimer("fan-01", MaxTimerMinutes+1, "", ByScreen); err == nil {
		t.Fatal("a timer over 12 hours was taken")
	}
	if err := h.SetTimer("nope", 30, "", ByScreen); err != ErrUnknownDevice {
		t.Fatalf("unknown device: %v", err)
	}
}
