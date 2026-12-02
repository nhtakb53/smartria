package feeder

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

// fakeConn is an in-memory feeder: a manual feed goes feeding → done.
type fakeConn struct {
	mu     sync.Mutex
	dps    map[string]any
	fed    []int
	broken bool
}

func (c *fakeConn) Status(context.Context) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.broken {
		return nil, errors.New("no route to host")
	}
	return maps.Clone(c.dps), nil
}

func (c *fakeConn) Set(_ context.Context, dps map[string]any) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.broken {
		return nil, errors.New("no route to host")
	}
	n := dps["3"].(int)
	c.fed = append(c.fed, n)
	c.dps["3"], c.dps["4"] = float64(n), "feeding"
	go func() {
		time.Sleep(50 * time.Millisecond)
		c.mu.Lock()
		c.dps["4"], c.dps["14"] = "done", float64(n)
		c.mu.Unlock()
	}()
	return map[string]any{"3": float64(n)}, nil
}

func (c *fakeConn) feeds() []int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.fed)
}

func start(t *testing.T, c *fakeConn, poll time.Duration) (*device.Hub, context.Context) {
	t.Helper()
	hub := device.NewHub()
	f := &Feeder{Dev: c, Name: "급식", Buttons: []int{5}, Hub: hub, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Poll: poll, StepWait: 10 * time.Millisecond, FeedWait: 5 * time.Second}
	hub.Expect(f.Source())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	go f.Run(ctx)
	waitFor(t, ctx, hub.Complete)
	return hub, ctx
}

func newConn() *fakeConn {
	return &fakeConn{dps: map[string]any{"3": float64(1), "4": "standby", "13": float64(0), "14": float64(3)}}
}

func TestFeedPortions(t *testing.T) {
	c := newConn()
	hub, ctx := start(t, c, time.Hour)
	if d, _ := hub.Get("feeder-5"); d.Name != "급식 5번" || !d.Online || d.State.On {
		t.Fatalf("idle switch: %+v", d)
	}
	yes := true
	if err := hub.Command("feeder-5", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	if d, _ := hub.Get("feeder-5"); !d.State.On || !d.Pending {
		t.Fatalf("while feeding: %+v", d)
	}
	// 급식기가 끝났다고 보고하면 스스로 꺼진다
	waitFor(t, ctx, func() bool { d, _ := hub.Get("feeder-5"); return !d.State.On && !d.Pending })
	if got := c.feeds(); !slices.Equal(got, []int{5}) {
		t.Fatalf("fed %v, want [5]", got)
	}
}

func TestSecondFeedWithinCooldownIsIgnored(t *testing.T) {
	c := newConn()
	hub, ctx := start(t, c, time.Hour)
	yes := true
	for range 3 { // 루틴과 직접 명령이 겹치거나 두 번 말한 경우
		if err := hub.Command("feeder-5", device.Command{On: &yes}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, ctx, func() bool { d, _ := hub.Get("feeder-5"); return !d.State.On })
	if err := hub.Command("feeder-5", device.Command{On: &yes}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := c.feeds(); !slices.Equal(got, []int{5}) {
		t.Fatalf("fed %v, want one feed of 5 within the cooldown", got)
	}
}

func TestOffDoesNothing(t *testing.T) {
	c := newConn()
	hub, _ := start(t, c, time.Hour)
	no := false
	if err := hub.Command("feeder-5", device.Command{On: &no}); err != nil {
		t.Fatalf("off should be accepted: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := c.feeds(); len(got) != 0 {
		t.Fatalf("off fed %v", got)
	}
}

func TestUnreachableFeederGoesOffline(t *testing.T) {
	c := newConn()
	hub, ctx := start(t, c, 20*time.Millisecond)
	waitFor(t, ctx, func() bool { d, _ := hub.Get("feeder-5"); return d.Online })
	c.mu.Lock()
	c.broken = true
	c.mu.Unlock()
	waitFor(t, ctx, func() bool { d, _ := hub.Get("feeder-5"); return !d.Online })
	c.mu.Lock()
	c.broken = false
	c.mu.Unlock()
	waitFor(t, ctx, func() bool { d, _ := hub.Get("feeder-5"); return d.Online })
}

func TestParseButtons(t *testing.T) {
	if got, err := ParseButtons("5"); err != nil || !slices.Equal(got, []int{5}) {
		t.Fatalf("got %v %v", got, err)
	}
	if got, err := ParseButtons(" 1, 3 ,5"); err != nil || !slices.Equal(got, []int{1, 3, 5}) {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{"", "0", "37", "x"} {
		if _, err := ParseButtons(bad); err == nil {
			t.Fatalf("%q should fail", bad)
		}
	}
}

func waitFor(t *testing.T, ctx context.Context, ok func() bool) {
	t.Helper()
	for !ok() {
		select {
		case <-ctx.Done():
			t.Fatal("timed out")
		case <-time.After(5 * time.Millisecond):
		}
	}
}
