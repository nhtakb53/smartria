package device

import (
	"testing"
	"time"
)

func TestCompleteWaitsForEverySource(t *testing.T) {
	h := NewHub()
	if !h.Complete() {
		t.Fatal("a hub with no sources expected is complete")
	}
	h.Expect("shome")
	h.Expect("wol/pc")
	h.Ready("wol/pc") // PC 스위치는 바로 준비된다
	if h.Complete() {
		t.Fatal("complete while sHome has not published yet")
	}
	h.Ready("shome")
	h.Ready("shome") // 여러 번 불러도 된다
	if !h.Complete() {
		t.Fatal("not complete after every source is ready")
	}
}

type nop struct{}

func (nop) Command(string, Command) error { return nil }

func TestChangedSaysWhoAndWhen(t *testing.T) {
	h := NewHub()
	clock := time.Date(2026, 12, 9, 21, 0, 0, 0, time.Local)
	h.now = func() time.Time { return clock }
	light := Device{ID: "light-05", Kind: KindLight, Online: true}
	heater := Device{ID: "heater-01", Kind: KindHeater, Online: true, State: State{Current: F(20), Target: F(5)}}
	h.PutAll([]Device{light, heater}, nop{})
	if d, _ := h.Get("light-05"); d.Changed != nil {
		t.Fatalf("first read is not a change: %+v", d.Changed)
	}

	// a screen command: pending first, then the new state
	if err := h.CommandFrom("light-05", Command{On: new(bool)}, ByScreen); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Second)
	light.Pending = true
	h.Put(light, nil)
	if d, _ := h.Get("light-05"); d.Changed != nil {
		t.Fatal("pending alone is not a change")
	}
	clock = clock.Add(9 * time.Second)
	light.Pending, light.State.On = false, true
	h.Put(light, nil)
	d, _ := h.Get("light-05")
	if d.Changed == nil || d.Changed.By != ByScreen || !d.Changed.At.Equal(clock) {
		t.Fatalf("after the screen's command: %+v", d.Changed)
	}

	// the next change without a command is the wallpad's; an unchanged read keeps the last change
	at := clock
	clock = clock.Add(time.Minute)
	h.Put(light, nil)
	if d, _ := h.Get("light-05"); d.Changed == nil || !d.Changed.At.Equal(at) {
		t.Fatalf("an unchanged read moved Changed: %+v", d.Changed)
	}
	light.State.On = false
	h.Put(light, nil)
	if d, _ := h.Get("light-05"); d.Changed == nil || d.Changed.By != "" || !d.Changed.At.Equal(clock) {
		t.Fatalf("a change with no command: %+v", d.Changed)
	}

	// a command long ago does not claim a later change
	_ = h.CommandFrom("light-05", Command{}, ByGoogle)
	clock = clock.Add(3 * time.Minute)
	light.State.On = true
	h.Put(light, nil)
	if d, _ := h.Get("light-05"); d.Changed.By != "" {
		t.Fatalf("a stale command claimed the change: %+v", d.Changed)
	}

	// sHome shows the asked-for state while pending; once done, the next change is not the command's
	_ = h.CommandFrom("light-05", Command{}, ByGoogle)
	light.Pending, light.State.On = true, false
	h.Put(light, nil)
	if d, _ := h.Get("light-05"); d.Changed.By != ByGoogle {
		t.Fatalf("the asked-for state while pending: %+v", d.Changed)
	}
	light.Pending = false
	h.Put(light, nil)
	clock = clock.Add(30 * time.Second)
	light.State.On = true // the wall switch, half a minute later
	h.Put(light, nil)
	if d, _ := h.Get("light-05"); d.Changed.By != "" {
		t.Fatalf("a change after the command finished was put down to it: %+v", d.Changed)
	}

	// the room temperature moving is not a change
	heater.State.Current = F(21)
	h.Put(heater, nil)
	if d, _ := h.Get("heater-01"); d.Changed != nil {
		t.Fatalf("a new reading counted as a change: %+v", d.Changed)
	}
}
