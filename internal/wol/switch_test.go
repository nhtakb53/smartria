package wol

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

var pcMAC = net.HardwareAddr{0x02, 0x00, 0x00, 0xaa, 0xbb, 0xcc}

// fakePC answers probes like a PC that is on or off and records magic packets.
type fakePC struct {
	mu      sync.Mutex
	up      bool
	refuse  bool // up, but the probed port is closed (connection refused)
	packets []string
}

func (f *fakePC) dial(ctx context.Context, addr string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.up && f.refuse:
		return syscall.ECONNREFUSED
	case f.up:
		return nil
	}
	return syscall.EHOSTUNREACH
}

func (f *fakePC) send(addr string, p []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !bytes.Equal(p, MagicPacket(pcMAC)) {
		return errors.New("wrong packet")
	}
	f.packets = append(f.packets, addr)
	return nil
}

func (f *fakePC) set(up bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.up = up
}

func (f *fakePC) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.packets)
}

func start(t *testing.T, pc *fakePC, bootWait time.Duration) (*device.Hub, context.Context) {
	t.Helper()
	hub := device.NewHub()
	s := &Switch{
		ID: "pc", Name: "컴퓨터", MAC: pcMAC, Probe: "pc:9728",
		Broadcast: []string{"255.255.255.255:9"},
		Hub:       hub, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Poll: time.Hour, FastPoll: 20 * time.Millisecond, BootWait: bootWait,
		Dial: pc.dial, Send: pc.send,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	go s.Run(ctx)
	waitFor(t, ctx, func() bool { _, ok := hub.Get("pc"); return ok })
	return hub, ctx
}

func TestMagicPacket(t *testing.T) {
	p := MagicPacket(pcMAC)
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xff}, 6)) {
		t.Fatalf("bad header or length %d", len(p))
	}
	for i := range 16 {
		if !bytes.Equal(p[6+i*6:12+i*6], pcMAC) {
			t.Fatalf("copy %d is not the MAC", i)
		}
	}
}

func TestOnWakesPC(t *testing.T) {
	pc := &fakePC{}
	hub, ctx := start(t, pc, time.Minute)
	if d, _ := hub.Get("pc"); d.State.On || !d.Online || d.Kind != device.KindSwitch {
		t.Fatalf("PC is off, hub shows %+v", d)
	}

	yes := true
	if err := hub.Command("pc", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	if got := pc.sent(); len(got) != 3 {
		t.Fatalf("sent %d magic packets, want 3", len(got))
	}
	// 부팅하는 동안은 켜는 중(pending)으로 보인다
	if d, _ := hub.Get("pc"); !d.State.On || !d.Pending {
		t.Fatalf("while booting hub shows %+v, want on and pending", d)
	}
	pc.set(true)
	waitFor(t, ctx, func() bool { d, _ := hub.Get("pc"); return d.State.On && !d.Pending })
}

func TestWakeGivesUp(t *testing.T) {
	pc := &fakePC{}
	hub, ctx := start(t, pc, 100*time.Millisecond)
	yes := true
	if err := hub.Command("pc", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	// 켜지지 않으면(BIOS 설정, 전원 등) 기다리다가 꺼짐으로 돌아간다
	waitFor(t, ctx, func() bool { d, _ := hub.Get("pc"); return !d.State.On && !d.Pending })
}

func TestOffIsRefused(t *testing.T) {
	pc := &fakePC{up: true}
	hub, _ := start(t, pc, time.Minute)
	no := false
	if err := hub.Command("pc", device.Command{On: &no}); err == nil {
		t.Fatal("turning the PC off should fail")
	}
	if d, _ := hub.Get("pc"); !d.State.On {
		t.Fatalf("PC is still on, hub shows %+v", d)
	}
	if len(pc.sent()) != 0 {
		t.Fatal("off sent a magic packet")
	}
}

func TestRefusedConnectionMeansUp(t *testing.T) {
	pc := &fakePC{up: true, refuse: true}
	hub, _ := start(t, pc, time.Minute)
	if d, _ := hub.Get("pc"); !d.State.On {
		t.Fatalf("a refused connection means the PC answered, hub shows %+v", d)
	}
}

func waitFor(t *testing.T, ctx context.Context, ok func() bool) {
	t.Helper()
	for !ok() {
		select {
		case <-ctx.Done():
			t.Fatal("timed out")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
