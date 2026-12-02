// Package device keeps the current state of every home device and fans out
// changes to subscribers (the HTTP event stream).
package device

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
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

// Device is what the API and the Matter bridge see.
type Device struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Online  bool   `json:"online"`
	Pending bool   `json:"pending"`
	State   State  `json:"state"`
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
}

func NewHub() *Hub {
	return &Hub{devices: map[string]Device{}, owner: map[string]Controller{}, subs: map[chan Device]struct{}{}, waiting: map[string]bool{}}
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
	for _, d := range ds {
		old, existed := h.devices[d.ID]
		h.devices[d.ID] = d
		if owner != nil {
			h.owner[d.ID] = owner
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
	for _, ch := range subs {
		for _, d := range changed {
			select {
			case ch <- d:
			default: // slow subscriber: drop, it will get the next change
			}
		}
	}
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
	h.mu.RLock()
	c := h.owner[id]
	h.mu.RUnlock()
	if c == nil {
		return ErrUnknownDevice
	}
	return c.Command(id, cmd)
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
