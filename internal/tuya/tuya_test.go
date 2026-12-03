package tuya

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"
)

// fakeDevice plays the device side of protocol 3.4.
type fakeDevice struct {
	key  []byte
	mu   sync.Mutex
	dps  map[string]any
	sets []map[string]any
	ln   net.Listener
	// noEcho: acknowledge a write but report another DP, not the written one.
	// silent: neither acknowledge nor report a write.
	noEcho, silent bool
}

func startFake(t *testing.T, key []byte, dps map[string]any) *fakeDevice {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeDevice{key: key, dps: dps, ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

// devFrame packs a frame the way a device does: return code, then the encrypted payload.
func devFrame(seq, cmd uint32, key, plain []byte) []byte {
	payload := binary.BigEndian.AppendUint32(nil, 0)
	if plain != nil {
		payload = append(payload, encrypt(key, plain)...)
	}
	return pack(seq, cmd, payload, key)
}

func (f *fakeDevice) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	cmd, payload, err := unpack(c, f.key)
	if err != nil || cmd != cmdSessKeyStart {
		return
	}
	local, err := decrypt(f.key, payload)
	if err != nil {
		return
	}
	remote := []byte("fedcba9876543210")
	if _, err := c.Write(devFrame(1, cmdSessKeyResp, f.key, append(append([]byte{}, remote...), mac(f.key, local)...))); err != nil {
		return
	}
	cmd, payload, err = unpack(c, f.key)
	if err != nil || cmd != cmdSessKeyFinish {
		return
	}
	if got, err := decrypt(f.key, payload); err != nil || !bytes.Equal(got, mac(f.key, remote)) {
		return
	}
	x := make([]byte, 16)
	for i := range x {
		x[i] = local[i] ^ remote[i]
	}
	sk := ecbEncrypt(f.key, x)

	for {
		cmd, payload, err := unpack(c, sk)
		if err != nil {
			return
		}
		plain, err := decrypt(sk, payload)
		if err != nil {
			return
		}
		f.mu.Lock()
		switch cmd {
		case cmdQueryNew:
			body, _ := json.Marshal(map[string]any{"dps": f.dps})
			c.Write(devFrame(2, cmdQueryNew, sk, body))
		case cmdControlNew:
			var req struct {
				Data struct {
					DPS map[string]any `json:"dps"`
				} `json:"data"`
			}
			if !bytes.HasPrefix(plain, header34) || json.Unmarshal(plain[len(header34):], &req) != nil {
				f.mu.Unlock()
				return
			}
			f.sets = append(f.sets, req.Data.DPS)
			for k, v := range req.Data.DPS {
				f.dps[k] = v
			}
			if f.silent {
				break
			}
			c.Write(devFrame(3, cmdControlNew, sk, nil)) // 받았다는 응답(빈 본문)
			report := req.Data.DPS
			if f.noEcho {
				report = map[string]any{"4": "feeding"} // 실제 급식기처럼 쓴 DP는 돌려주지 않는다
			}
			body, _ := json.Marshal(map[string]any{"protocol": 4, "t": 1, "data": map[string]any{"dps": report}})
			c.Write(devFrame(4, cmdStatus, sk, append(append([]byte{}, header34...), body...)))
		}
		f.mu.Unlock()
	}
}

var testKey = []byte("0123456789abcdef")

func TestStatus(t *testing.T) {
	f := startFake(t, testKey, map[string]any{"3": 1, "4": "standby", "14": 3})
	d := &Device{Addr: f.ln.Addr().String(), Key: testKey}
	dps, err := d.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if dps["4"] != "standby" {
		t.Fatalf("dps = %v", dps)
	}
	if n, ok := Int(dps, 14); !ok || n != 3 {
		t.Fatalf("DP 14 = %v %v", n, ok)
	}
}

func TestSet(t *testing.T) {
	f := startFake(t, testKey, map[string]any{"3": 1})
	d := &Device{Addr: f.ln.Addr().String(), Key: testKey}
	reply, err := d.Set(context.Background(), map[string]any{"3": 5})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := Int(reply, 3); n != 5 {
		t.Fatalf("reply = %v", reply)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sets) != 1 {
		t.Fatalf("device got %d writes, want 1", len(f.sets))
	}
}

// The real feeder acknowledges a feed but never reports DP 3 back (2026-12-03).
func TestSetAckWithoutEcho(t *testing.T) {
	defer func(w time.Duration) { ackWait = w }(ackWait)
	ackWait = 200 * time.Millisecond
	f := startFake(t, testKey, map[string]any{"3": 1})
	f.mu.Lock()
	f.noEcho = true
	f.mu.Unlock()
	d := &Device{Addr: f.ln.Addr().String(), Key: testKey}
	start := time.Now()
	reply, err := d.Set(context.Background(), map[string]any{"3": 5})
	if err != nil {
		t.Fatalf("an acknowledged write should succeed: %v", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v, want about ackWait", took)
	}
	if reply["4"] != "feeding" {
		t.Fatalf("reply = %v, want the last update", reply)
	}
}

func TestSetWithoutAckFails(t *testing.T) {
	f := startFake(t, testKey, map[string]any{"3": 1})
	f.mu.Lock()
	f.silent = true
	f.mu.Unlock()
	d := &Device{Addr: f.ln.Addr().String(), Key: testKey, Timeout: 300 * time.Millisecond}
	if _, err := d.Set(context.Background(), map[string]any{"3": 5}); err == nil {
		t.Fatal("a write nobody acknowledged should fail")
	}
}

func TestWrongKeyIsRefused(t *testing.T) {
	f := startFake(t, testKey, map[string]any{"3": 1})
	d := &Device{Addr: f.ln.Addr().String(), Key: []byte("wrongwrongwrong!"), Timeout: time.Second}
	if _, err := d.Status(context.Background()); err == nil {
		t.Fatal("a wrong key should fail")
	}
}
