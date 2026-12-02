// Package wol shows a PC as an on/off switch. Turning it on sends a
// Wake-on-LAN magic packet from this machine, which sits on the same LAN as
// the PC, so the PC can be woken from anywhere through Google Home without
// opening a port to the internet. The state is whether the PC answers on a
// TCP port; a refused connection also means it is up. It cannot turn the PC off.
package wol

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"syscall"
	"time"

	"github.com/nhtakb53/smartria/internal/device"
)

// Switch is one PC.
type Switch struct {
	ID        string
	Name      string
	MAC       net.HardwareAddr
	Probe     string   // host:port the PC answers on while it is up (e.g. remote desktop)
	Broadcast []string // UDP addresses for the magic packet; default 255.255.255.255:9
	Hub       *device.Hub
	Log       *slog.Logger
	Poll      time.Duration // default 1 minute
	FastPoll  time.Duration // while waking; default 3 seconds
	BootWait  time.Duration // how long to show it waking before giving up; default 3 minutes

	// Dial and Send are replaced in tests.
	Dial func(ctx context.Context, addr string) error
	Send func(addr string, packet []byte) error

	mu        sync.Mutex
	up, known bool
	wakeUntil time.Time
	kick      chan struct{}
	once      sync.Once
}

// Source is the name this switch reports itself ready under (device.Hub.Ready)
// after its first check.
func (s *Switch) Source() string { return "wol/" + s.ID }

// MagicPacket is 6 bytes of 0xFF followed by the MAC address 16 times.
func MagicPacket(mac net.HardwareAddr) []byte {
	p := bytes.Repeat([]byte{0xff}, 6)
	for range 16 {
		p = append(p, mac...)
	}
	return p
}

func (s *Switch) init() {
	s.once.Do(func() {
		if s.Poll <= 0 {
			s.Poll = time.Minute
		}
		if s.FastPoll <= 0 {
			s.FastPoll = 3 * time.Second
		}
		if s.BootWait <= 0 {
			s.BootWait = 3 * time.Minute
		}
		if len(s.Broadcast) == 0 {
			s.Broadcast = []string{"255.255.255.255:9"}
		}
		if s.Dial == nil {
			s.Dial = dialTCP
		}
		if s.Send == nil {
			s.Send = sendUDP
		}
		s.kick = make(chan struct{}, 1)
	})
}

// Run checks the PC and keeps its device fresh until ctx ends.
func (s *Switch) Run(ctx context.Context) {
	s.init()
	for ctx.Err() == nil {
		up := s.probe(ctx)
		s.mu.Lock()
		changed := !s.known || up != s.up
		s.up, s.known = up, true
		if up {
			s.wakeUntil = time.Time{}
		}
		waking := time.Now().Before(s.wakeUntil)
		s.mu.Unlock()
		if changed {
			s.Log.Info("PC 상태", "up", up)
		}
		s.publish()
		s.Hub.Ready(s.Source())

		interval := s.Poll
		if waking {
			interval = s.FastPoll
		}
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
		case <-time.After(interval):
		}
	}
}

func (s *Switch) probe(ctx context.Context) bool {
	err := s.Dial(ctx, s.Probe)
	return err == nil || errors.Is(err, syscall.ECONNREFUSED)
}

func (s *Switch) publish() {
	s.mu.Lock()
	waking := !s.up && time.Now().Before(s.wakeUntil)
	d := device.Device{
		ID: s.ID, Kind: device.KindSwitch, Name: s.Name,
		Online: s.known, Pending: waking,
		State: device.State{On: s.up || waking},
	}
	s.mu.Unlock()
	s.Hub.Put(d, s)
}

// Command sends a magic packet for {"on":true}. Turning the PC off is not possible.
func (s *Switch) Command(id string, cmd device.Command) error {
	s.init()
	if cmd.On == nil {
		return errors.New(`switch needs {"on":bool}`)
	}
	if !*cmd.On {
		return errors.New("PC는 끌 수 없다. 켜기(Wake-on-LAN)만 된다")
	}
	pkt := MagicPacket(s.MAC)
	var errs []error
	sent := 0
	for range 3 { // UDP라 한 번은 잃을 수 있다
		for _, a := range s.Broadcast {
			if err := s.Send(a, pkt); err != nil {
				errs = append(errs, err)
			} else {
				sent++
			}
		}
	}
	if sent == 0 {
		return fmt.Errorf("매직 패킷을 보내지 못했다: %w", errors.Join(errs...))
	}
	s.mu.Lock()
	if !s.up {
		s.wakeUntil = time.Now().Add(s.BootWait)
	}
	s.mu.Unlock()
	s.Log.Info("매직 패킷 보냄", "to", s.Broadcast)
	s.publish()
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}

func dialTCP(ctx context.Context, addr string) error {
	d := net.Dialer{Timeout: 4 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		c.Close()
	}
	return err
}

// sendUDP sends one datagram. Go sockets allow broadcast by default.
func sendUDP(addr string, packet []byte) error {
	c, err := net.Dial("udp4", addr)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.Write(packet)
	return err
}
