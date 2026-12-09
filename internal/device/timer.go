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
// "off" itself when the time comes. The server saves the timers to a file
// (TimersChanged, Timers) and puts them back after a restart (RestoreTimers).
type Timer struct {
	Until   time.Time `json:"until"`
	Minutes int       `json:"minutes"` // what was asked for, so a screen can show which choice is on
}

type offTimer struct {
	Timer
	stop func() bool
}

// MaxOverdue is how late a restored timer may still turn its device off. A
// timer that came due while the server was down acts as soon as the device is
// seen on again, unless it is older than this: by then a fan that is on was
// more likely turned on afresh than left running.
const MaxOverdue = time.Hour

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
		h.timersChanged()
		return nil
	}
	if speed != "" && !d.State.On {
		if err := h.CommandFrom(id, Command{Speed: speed}, by); err != nil {
			return err
		}
	}
	h.mu.Lock()
	h.dropTimer(id)
	h.startTimer(id, Timer{Until: h.now().Add(time.Duration(minutes) * h.unit), Minutes: minutes})
	h.mu.Unlock()
	h.republish(id)
	h.timersChanged()
	return nil
}

// startTimer sets the device's timer to go off at tt.Until. Caller holds h.mu.
func (h *Hub) startTimer(id string, tt Timer) {
	t := &offTimer{Timer: tt}
	h.timers[id] = t
	wait := tt.Until.Sub(h.now())
	if wait < 0 {
		wait = 0
	}
	t.stop = h.after(wait, func() { h.fire(id, t) }).Stop
}

// dropTimer forgets the device's timer and reports whether it had one. Caller holds h.mu.
func (h *Hub) dropTimer(id string) bool {
	t := h.timers[id]
	if t == nil {
		return false
	}
	t.stop()
	delete(h.timers, id)
	return true
}

// fire turns the device off, unless its timer was replaced or removed meanwhile.
// Right after a restart the device may not be known yet: the timer then stays,
// and PutAll fires it when the device is seen on.
func (h *Hub) fire(id string, t *offTimer) {
	h.mu.Lock()
	if h.timers[id] != t || h.owner[id] == nil {
		h.mu.Unlock()
		return
	}
	delete(h.timers, id)
	h.mu.Unlock()
	h.republish(id)
	h.timersChanged()
	off := false
	if err := h.CommandFrom(id, Command{On: &off}, ByTimer); err != nil && h.TimerFailed != nil {
		h.TimerFailed(id, err)
	}
}

// Timers returns the timers that are set, by device id, for saving.
func (h *Hub) Timers() map[string]Timer {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string]Timer, len(h.timers))
	for id, t := range h.timers {
		out[id] = t.Timer
	}
	return out
}

// RestoreTimers puts saved timers back after a restart, before the devices
// are known. A timer still to come runs on; one that came due while the
// server was down turns its device off once the device is seen on, unless it
// is more than MaxOverdue late (then it is dropped). A device seen off loses
// its timer as usual. It returns the ids of the timers it dropped.
func (h *Hub) RestoreTimers(saved map[string]Timer) (dropped []string) {
	h.mu.Lock()
	now := h.now()
	for id, tt := range saved {
		if tt.Minutes <= 0 || tt.Minutes > MaxTimerMinutes || now.Sub(tt.Until) > MaxOverdue {
			dropped = append(dropped, id)
			continue
		}
		h.dropTimer(id)
		h.startTimer(id, tt)
	}
	h.mu.Unlock()
	if len(dropped) > 0 {
		h.timersChanged()
	}
	return dropped
}

// timersChanged tells TimersChanged, if set, that the timers changed.
func (h *Hub) timersChanged() {
	if h.TimersChanged != nil {
		h.TimersChanged()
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
