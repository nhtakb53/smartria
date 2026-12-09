//go:build linux

package mate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"tinygo.org/x/bluetooth"
)

// Client talks to one mat through BlueZ (bluetoothd, over D-Bus). It
// connects for each call and disconnects after: the mat takes one
// connection at a time, and the phone app should still get in.
type Client struct {
	Addr  string  // the mat's Bluetooth address
	ID    [6]byte // the ID the app registered with the mat (its hello)
	Tries int     // connection attempts per call; the mat often drops the first ones
	Log   *slog.Logger

	once    sync.Once
	enabled error
	adapter *bluetooth.Adapter
	mu      sync.Mutex // one call at a time
	trusted bool
}

// Do connects, says hello and waits for a status. With want set and the mat
// not already so, it sends the power command and waits for a status that
// shows it. It returns the last status seen.
func (c *Client) Do(ctx context.Context, want *bool) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.once.Do(func() {
		c.adapter = bluetooth.DefaultAdapter
		c.enabled = c.adapter.Enable()
	})
	if c.enabled != nil {
		return Status{}, fmt.Errorf("bluetooth: %w", c.enabled)
	}
	mac, err := bluetooth.ParseMAC(c.Addr)
	if err != nil {
		return Status{}, err
	}
	addr := bluetooth.Address{MACAddress: bluetooth.MACAddress{MAC: mac}}
	tries := c.Tries
	if tries <= 0 {
		tries = 8
	}

	last := errors.New("doesn't exist") // look for the mat once if bluetoothd does not know it
	if c.known() {
		last = nil
	}
	for i := 1; i <= tries; i++ {
		if err := ctx.Err(); err != nil {
			return Status{}, err
		}
		if unknown(last) {
			// bluetoothd does not know the mat (first run, or it was forgotten):
			// scan for it. The mat is trusted after the first connection so that
			// it is kept. This dongle hears the mat's advertising poorly but
			// connects fine, so scan only then.
			if err := c.find(ctx, strings.ToUpper(c.Addr)); err != nil {
				return Status{}, err
			}
		}
		s, err := c.once1(ctx, addr, want)
		if err == nil {
			if !c.trusted {
				// kept by bluetoothd from now on, so later calls need no scan
				if err := c.trust(); err != nil {
					c.log().Warn("매트를 신뢰 기기로 못 남김", "err", err)
				} else {
					c.trusted = true
				}
			}
			return s, nil
		}
		last = err
		c.log().Info("매트 연결 다시", "try", i, "err", err)
		if strings.Contains(err.Error(), "in progress") {
			c.cancel() // a connect that bluetoothd is still trying
			time.Sleep(2 * time.Second)
		} else {
			time.Sleep(400 * time.Millisecond)
		}
	}
	return Status{}, fmt.Errorf("mate: %d tries: %w", tries, last)
}

func (c *Client) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

// known reports whether bluetoothd has an object for the mat.
func (c *Client) known() bool {
	bus, err := dbus.SystemBus()
	if err != nil {
		return false
	}
	_, err = bus.Object("org.bluez", c.path()).GetProperty("org.bluez.Device1.Address")
	return err == nil
}

// unknown reports whether err says bluetoothd has no object for the mat.
func unknown(err error) bool {
	m := fmt.Sprint(err)
	return strings.Contains(m, "UnknownObject") || strings.Contains(m, "doesn't exist")
}

// trust marks the mat trusted in bluetoothd, which also stops it being a
// temporary device that is dropped some seconds after it was last seen.
func (c *Client) trust() error {
	bus, err := dbus.SystemBus()
	if err != nil {
		return err
	}
	return bus.Object("org.bluez", c.path()).SetProperty("org.bluez.Device1.Trusted", dbus.MakeVariant(true))
}

// find scans until bluetoothd has seen the mat (at most 40 seconds).
func (c *Client) find(ctx context.Context, addr string) error {
	found := make(chan struct{})
	var once sync.Once
	done := make(chan error, 1)
	go func() {
		done <- c.adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
			if strings.EqualFold(r.Address.String(), addr) {
				once.Do(func() { close(found); a.StopScan() })
			}
		})
	}()
	t := time.NewTimer(40 * time.Second)
	defer t.Stop()
	select {
	case <-found:
		<-done
		return nil
	case err := <-done:
		return fmt.Errorf("mate: scan: %v", err)
	case <-t.C:
		c.adapter.StopScan()
		<-done
		return errors.New("mate: not seen in 40 s")
	case <-ctx.Done():
		c.adapter.StopScan()
		<-done
		return ctx.Err()
	}
}

// once1 is one connection: hello, status, maybe the power command.
func (c *Client) once1(ctx context.Context, addr bluetooth.Address, want *bool) (Status, error) {
	dev, err := c.connect(ctx, addr)
	if err != nil {
		return Status{}, err
	}
	defer dev.Disconnect()

	svcUUID, _ := bluetooth.ParseUUID(ServiceUUID)
	stUUID, _ := bluetooth.ParseUUID(StatusUUID)
	cmdUUID, _ := bluetooth.ParseUUID(CommandUUID)
	svcs, err := dev.DiscoverServices([]bluetooth.UUID{svcUUID})
	if err != nil {
		return Status{}, fmt.Errorf("services: %w", err)
	}
	if len(svcs) == 0 {
		return Status{}, errors.New("no mat service")
	}
	chars, err := svcs[0].DiscoverCharacteristics([]bluetooth.UUID{stUUID, cmdUUID})
	if err != nil || len(chars) != 2 {
		return Status{}, fmt.Errorf("characteristics: %d, %v", len(chars), err)
	}
	var st, cmd bluetooth.DeviceCharacteristic
	for _, ch := range chars {
		if ch.UUID() == stUUID {
			st = ch
		} else {
			cmd = ch
		}
	}

	statuses := make(chan Status, 16)
	replies := make(chan byte, 4)
	if err := st.EnableNotifications(func(b []byte) {
		if s, ok := ParseStatus(b); ok {
			select {
			case statuses <- s:
			default:
			}
		}
	}); err != nil {
		return Status{}, fmt.Errorf("status notify: %w", err)
	}
	if err := cmd.EnableNotifications(func(b []byte) {
		if code, ok := HelloReply(b); ok {
			select {
			case replies <- code:
			default:
			}
		}
	}); err != nil {
		return Status{}, fmt.Errorf("reply notify: %w", err)
	}
	if _, err := cmd.Write(Hello(c.ID)); err != nil {
		return Status{}, fmt.Errorf("hello: %w", err)
	}
	select {
	case code := <-replies:
		if code > 2 {
			return Status{}, fmt.Errorf("hello refused: %d", code)
		}
	case <-time.After(4 * time.Second):
		return Status{}, errors.New("no hello reply")
	case <-ctx.Done():
		return Status{}, ctx.Err()
	}

	s, err := next(ctx, statuses, 4*time.Second)
	if err != nil {
		return Status{}, err
	}
	if want == nil || s.On() == *want {
		return s, nil
	}
	// the app's first command sometimes goes unanswered (the log has it sent twice)
	for send := 1; send <= 2; send++ {
		if _, err := cmd.Write(Power(s, *want)); err != nil {
			return s, fmt.Errorf("power: %w", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			n, err := next(ctx, statuses, time.Until(deadline))
			if err != nil {
				break
			}
			s = n
			if s.On() == *want {
				return s, nil
			}
		}
	}
	return s, fmt.Errorf("mat still %s", map[bool]string{true: "on", false: "off"}[s.On()])
}

// cancel drops the mat's connection, or a connect still being tried.
func (c *Client) cancel() {
	bus, err := dbus.SystemBus()
	if err != nil {
		return
	}
	bus.Object("org.bluez", c.path()).Call("org.bluez.Device1.Disconnect", 0)
}

func (c *Client) path() dbus.ObjectPath {
	return dbus.ObjectPath("/org/bluez/hci0/dev_" + strings.ReplaceAll(strings.ToUpper(c.Addr), ":", "_"))
}

// connect asks bluetoothd to connect, giving up after 30 seconds.
func (c *Client) connect(ctx context.Context, addr bluetooth.Address) (bluetooth.Device, error) {
	type result struct {
		dev bluetooth.Device
		err error
	}
	r := make(chan result, 1)
	go func() {
		d, err := c.adapter.Connect(addr, bluetooth.ConnectionParams{})
		r <- result{d, err}
	}()
	select {
	case x := <-r:
		return x.dev, x.err
	case <-time.After(30 * time.Second):
		c.cancel()
		return bluetooth.Device{}, errors.New("connect timed out")
	case <-ctx.Done():
		c.cancel()
		return bluetooth.Device{}, ctx.Err()
	}
}

func next(ctx context.Context, ch <-chan Status, wait time.Duration) (Status, error) {
	select {
	case s := <-ch:
		return s, nil
	case <-time.After(wait):
		return Status{}, errors.New("no status")
	case <-ctx.Done():
		return Status{}, ctx.Err()
	}
}
