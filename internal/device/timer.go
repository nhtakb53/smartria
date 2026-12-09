package device

import (
	"errors"
	"time"
)

// ByTimer is Change.By for a device a hub timer turned off.
const ByTimer = "timer"

// MaxTimerMinutes is the longest timer SetTimer takes.
const MaxTimerMinutes = 12 * 60

// Timer is an off timer smartria keeps for a device. The wallpad has none for
// the kitchen fan (sHome reports only power and flow rate), so the hub sends
// "off" itself when the time comes. It lives in memory: a restart drops it.
type Timer struct {
	Until   time.Time `json:"until"`
	Minutes int       `json:"minutes"` // what was asked for, so a screen can show which choice is on
}

type offTimer struct {
	Timer
	stop func() bool
}

// SetTimer turns the device off after the given minutes; 0 removes the timer.
// If speed is given and the device is off, it is first turned on at that
// speed (a fan started for a while). The timer goes when the device is seen
// turning off by any other means.
func (h *Hub) SetTimer(id string, minutes int, speed, by string) error {
	if minutes < 0 || minutes > MaxTimerMinutes {
		return errors.New("minutes must be 0 to 720")
	}
	d, ok := h.Get(id)
	if !ok {
		return ErrUnknownDevice
	}
	if minutes == 0 {
		h.mu.Lock()
		h.dropTimer(id)
		h.mu.Unlock()
		h.republish(id)
		return nil
	}
	if speed != "" && !d.State.On {
		if err := h.CommandFrom(id, Command{Speed: speed}, by); err != nil {
			return err
		}
	}
	h.mu.Lock()
	h.dropTimer(id)
	t := &offTimer{Timer: Timer{Until: h.now().Add(time.Duration(minutes) * h.unit), Minutes: minutes}}
	h.timers[id] = t
	t.stop = h.after(time.Duration(minutes)*h.unit, func() { h.fire(id, t) }).Stop
	h.mu.Unlock()
	h.republish(id)
	return nil
}

// dropTimer forgets the device's timer. Caller holds h.mu.
func (h *Hub) dropTimer(id string) {
	if t := h.timers[id]; t != nil {
		t.stop()
		delete(h.timers, id)
	}
}

// fire turns the device off, unless its timer was replaced or removed meanwhile.
func (h *Hub) fire(id string, t *offTimer) {
	h.mu.Lock()
	if h.timers[id] != t {
		h.mu.Unlock()
		return
	}
	delete(h.timers, id)
	h.mu.Unlock()
	h.republish(id)
	off := false
	if err := h.CommandFrom(id, Command{On: &off}, ByTimer); err != nil && h.TimerFailed != nil {
		h.TimerFailed(id, err)
	}
}

// republish sends the device again after its timer changed.
func (h *Hub) republish(id string) {
	if d, ok := h.Get(id); ok {
		h.Put(d, nil)
	}
}

// SetTimerUnit makes a timer minute last d, for the demo server.
func SetTimerUnit(h *Hub, d time.Duration) {
	h.mu.Lock()
	h.unit = d
	h.mu.Unlock()
}
