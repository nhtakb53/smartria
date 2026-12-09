// Package device keeps the current state of every home device and fans out
// changes to subscribers (the HTTP event stream).
package device

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

// Kinds of devices smartria exposes.
const (
	KindLight  = "light"
	KindHeater = "heater"
	KindFan    = "fan"
	KindSwitch = "switch" // 켜고 끄기만 있는 기기(PC 켜기 등)
)

// Fan speeds.
const (
	SpeedLow    = "low"
	SpeedMedium = "medium"
	SpeedHigh   = "high"
)

// State is the device state. Fields that do not apply to a kind stay empty.
type State struct {
	On      bool     `json:"on"`
	Current *float64 `json:"current,omitempty"` // heater: room temperature °C
	Target  *float64 `json:"target,omitempty"`  // heater: setpoint °C
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Speed   string   `json:"speed,omitempty"` // fan
}

// Who sent a command, for Change.By.
const (
	ByScreen = "screen" // a dashboard screen (Nest Hub, phone)
	ByGoogle = "google" // the Matter bridge: voice or the Google Home app
)

// Change says when a device's state last changed while the server was up,
// and what changed it. By is empty when no smartria command did: the wallpad
// on the wall, the device's own app or its own schedule.
type Change struct {
	At time.Time `json:"at"`
	By string    `json:"by,omitempty"`
}

// Device is what the API and the Matter bridge see.
type Device struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	Online  bool    `json:"online"`
	Pending bool    `json:"pending"`
	State   State   `json:"state"`
	Changed *Change `json:"changed,omitempty"` // kept by the hub; device sources leave it empty
	Timer   *Timer  `json:"timer,omitempty"`   // an off timer, kept by the hub (SetTimer)
}

// Command is a request to change a device. Only the fields set are applied.
type Command struct {
	On     *bool    `json:"on,omitempty"`
	Target *float64 `json:"target,omitempty"`
	Speed  string   `json:"speed,omitempty"`
}

// ErrUnknownDevice is returned for an id the hub does not know.
var ErrUnknownDevice = errors.New("unknown device")

// Controller executes commands for the devices it owns.
type Controller interface {
	Command(id string, cmd Command) error
}

// Hub holds devices and subscribers.
type Hub struct {
	mu      sync.RWMutex
	devices map[string]Device
	owner   map[string]Controller
	subs    map[chan Device]struct{}
	waiting map[string]bool // sources that have not published all their devices yet
	sent    map[string]sent // the last command per device, to say who caused the next change
	timers  map[string]*offTimer
	now     func() time.Time
	unit    time.Duration // a timer minute; shorter in tests
	after   func(time.Duration, func()) stopper

	// TimerFailed, if set, hears about an off command a timer could not send.
	TimerFailed func(id string, err error)
	// TimersChanged, if set, is called (without locks held) after a timer is
	// set, removed or fired, so the server can save Timers to a file.
	TimersChanged func()
}

type stopper interface{ Stop() bool }

type sent struct {
	at time.Time
	by string
}

// commandWindow is how long after a command a state change is put down to
// it. The wallpad takes up to about 15 s, waking the PC about 35 s.
const commandWindow = 2 * time.Minute

func NewHub() *Hub {
	return &Hub{devices: map[string]Device{}, owner: map[string]Controller{}, subs: map[chan Device]struct{}{},
		waiting: map[string]bool{}, sent: map[string]sent{}, timers: map[string]*offTimer{}, now: time.Now,
		unit: time.Minute, after: func(d time.Duration, f func()) stopper { return time.AfterFunc(d, f) }}
}

// Expect registers a device source (sHome, PC switch …) that has not yet
// published all of its devices. Call it before serving the API.
func (h *Hub) Expect(source string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waiting[source] = true
}

// Ready marks a source as having published all of its devices once.
func (h *Hub) Ready(source string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.waiting, source)
}

// Complete reports whether every expected source is ready. Until then List
// may be missing devices, so a reader must not take an absent device as removed
// (right after a server restart the PC switch shows up seconds before sHome).
func (h *Hub) Complete() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.waiting) == 0
}

// Put stores a device and notifies subscribers if anything changed.
func (h *Hub) Put(d Device, owner Controller) {
	h.PutAll([]Device{d}, owner)
}

// PutAll stores several devices at once, so List never shows only some of
// them, then notifies subscribers of the ones that changed.
func (h *Hub) PutAll(ds []Device, owner Controller) {
	h.mu.Lock()
	var changed []Device
	var due []*offTimer
	var dueIDs []string
	dropped := false
	now := h.now()
	for _, d := range ds {
		old, existed := h.devices[d.ID]
		d.Changed = old.Changed
		c, commanded := h.sent[d.ID]
		if commanded && now.Sub(c.at) >= commandWindow {
			delete(h.sent, d.ID)
			commanded = false
		}
		if existed && !sameSetting(old.State, d.State) {
			d.Changed = &Change{At: now}
			if commanded {
				d.Changed.By = c.by
			}
		}
		// The command is done once the device stops waiting on it (sHome shows
		// the asked-for state while pending), or once it changed without waiting.
		// Later changes are someone else's.
		if commanded && !d.Pending && (old.Pending || d.Changed != old.Changed) {
			delete(h.sent, d.ID)
		}
		// a device seen off (and not on its way to on) needs no off timer
		if !d.State.On && !d.Pending && h.dropTimer(d.ID) {
			dropped = true
		}
		d.Timer = nil
		if t := h.timers[d.ID]; t != nil {
			tt := t.Timer
			d.Timer = &tt
		}
		h.devices[d.ID] = d
		if owner != nil {
			h.owner[d.ID] = owner
		}
		// a restored timer that came due before the device was known
		if t := h.timers[d.ID]; t != nil && d.State.On && h.owner[d.ID] != nil && !now.Before(t.Until) {
			due = append(due, t)
			dueIDs = append(dueIDs, d.ID)
		}
		if !existed || !same(old, d) {
			changed = append(changed, d)
		}
	}
	var subs []chan Device
	if len(changed) > 0 {
		for ch := range h.subs {
			subs = append(subs, ch)
		}
	}
	h.mu.Unlock()
	if dropped {
		h.timersChanged()
	}
	for i, t := range due {
		go h.fire(dueIDs[i], t) // a command can take seconds; the caller may be the adapter's poll loop
	}
	for _, ch := range subs {
		for _, d := range changed {
			select {
			case ch <- d:
			default: // slow subscriber: drop, it will get the next change
			}
		}
	}
}

// sameSetting compares what someone can set (on, target, speed), not readings
// such as the room temperature, which change on their own.
func sameSetting(a, b State) bool {
	eq := func(x, y *float64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.On == b.On && eq(a.Target, b.Target) && a.Speed == b.Speed
}

func same(a, b Device) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Get returns one device.
func (h *Hub) Get(id string) (Device, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	d, ok := h.devices[id]
	return d, ok
}

// List returns all devices sorted by id.
func (h *Hub) List() []Device {
	h.mu.RLock()
	out := make([]Device, 0, len(h.devices))
	for _, d := range h.devices {
		out = append(out, d)
	}
	h.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Command routes a command to the device's controller.
func (h *Hub) Command(id string, cmd Command) error {
	return h.CommandFrom(id, cmd, "")
}

// CommandFrom is Command with who sent it (ByScreen, ByGoogle), so the state
// change it causes is put down to them in Device.Changed.
func (h *Hub) CommandFrom(id string, cmd Command, by string) error {
	h.mu.Lock()
	c := h.owner[id]
	prev, had := h.sent[id]
	if c != nil {
		h.sent[id] = sent{at: h.now(), by: by}
	}
	h.mu.Unlock()
	if c == nil {
		return ErrUnknownDevice
	}
	err := c.Command(id, cmd)
	if err != nil {
		h.mu.Lock()
		if had {
			h.sent[id] = prev
		} else {
			delete(h.sent, id)
		}
		h.mu.Unlock()
	}
	return err
}

// Subscribe returns a channel of device changes. Call the cancel func when done.
func (h *Hub) Subscribe() (<-chan Device, func()) {
	ch := make(chan Device, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// F returns a pointer to f, for optional state fields.
func F(f float64) *float64 { return &f }
