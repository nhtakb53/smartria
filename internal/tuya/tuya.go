// Package tuya talks to a Tuya Wi-Fi device on the home network with its
// local protocol 3.4, without the Tuya cloud. It needs the device's local key,
// which the Tuya cloud gives out once (experiments/tuyacheck).
//
// Protocol 3.4, as implemented by tinytuya and tuya-local:
//
//	frame   = 0x000055AA seq cmd length payload HMAC-SHA256(key, header+payload) 0x0000AA55
//	payload = AES-128-ECB(key, PKCS#7)
//
// A connection starts with a session key negotiation (commands 3, 4, 5) using
// the local key; later frames use the session key
// AES-ECB(localKey, localNonce XOR remoteNonce). Frames from the device carry a
// 4-byte return code before the payload.
package tuya

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"time"
)

// Commands.
const (
	cmdSessKeyStart  = 3
	cmdSessKeyResp   = 4
	cmdSessKeyFinish = 5
	cmdStatus        = 8 // device pushes changed data points
	cmdHeartbeat     = 9
	cmdControlNew    = 13 // set data points
	cmdQueryNew      = 16 // read all data points
)

const (
	prefix = 0x000055AA
	suffix = 0x0000AA55
)

// version header put in front of some 3.4 payloads ("3.4" + 12 zero bytes)
var header34 = append([]byte("3.4"), make([]byte, 12)...)

// Device is one Tuya device on the LAN.
type Device struct {
	Addr string // host:port, port is normally 6668; change it with SetAddr once in use
	Key  []byte // 16-byte local key
	// Timeout for one exchange. Default 5s.
	Timeout time.Duration

	mu sync.Mutex
}

// SetAddr changes the address (after the device got a new IP from DHCP).
func (d *Device) SetAddr(addr string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Addr = addr
}

func (d *Device) addr() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Addr
}

// Status reads all data points ("dps"), keyed by DP number.
func (d *Device) Status(ctx context.Context) (map[string]any, error) {
	var dps map[string]any
	err := d.session(ctx, func(s *session) error {
		if err := s.send(cmdQueryNew, []byte("{}")); err != nil {
			return err
		}
		for {
			cmd, body, err := s.recv()
			if err != nil {
				return err
			}
			if cmd != cmdQueryNew && cmd != cmdStatus {
				continue
			}
			got, err := parseDPS(body)
			if err != nil {
				return err
			}
			if got != nil {
				dps = got
				return nil
			}
		}
	})
	return dps, err
}

// ackWait is how long Set waits for the written DP to come back after the
// device has acknowledged the write.
var ackWait = 3 * time.Second

// Set writes data points and returns what the device reported back: the first
// update that mentions a written DP. Some devices acknowledge the write but
// never report the written DP (the feeder reports only its feed state, 2026-12-03);
// then Set succeeds after ackWait and returns the last update it saw, possibly nil.
func (d *Device) Set(ctx context.Context, dps map[string]any) (map[string]any, error) {
	var reply map[string]any
	err := d.session(ctx, func(s *session) error {
		body, err := json.Marshal(map[string]any{
			"protocol": 5,
			"t":        time.Now().Unix(),
			"data":     map[string]any{"dps": dps},
		})
		if err != nil {
			return err
		}
		if err := s.send(cmdControlNew, append(append([]byte{}, header34...), body...)); err != nil {
			return err
		}
		acked := false
		for {
			cmd, body, err := s.recv()
			if err != nil {
				if acked && errors.Is(err, os.ErrDeadlineExceeded) {
					return nil // 기기가 받았다고 답했다. 쓴 DP를 돌려주지 않는 기기다
				}
				if errors.Is(err, os.ErrDeadlineExceeded) {
					return fmt.Errorf("tuya: no acknowledgement of the write: %w", err)
				}
				return err
			}
			if cmd == cmdControlNew && !acked {
				acked = true // recv already refused a non-zero return code
				s.waitAtMost(ackWait)
			}
			if cmd != cmdStatus && cmd != cmdControlNew {
				continue
			}
			got, err := parseDPS(body)
			if err != nil {
				return err
			}
			if got != nil {
				reply = got
			}
			for k := range dps {
				if _, ok := got[k]; ok {
					return nil
				}
			}
		}
	})
	return reply, err
}

// parseDPS reads {"dps":{…}} or {"data":{"dps":{…}}}, with or without the 3.4 header.
func parseDPS(body []byte) (map[string]any, error) {
	body = bytes.TrimPrefix(body, header34)
	if i := bytes.IndexByte(body, '{'); i > 0 {
		body = body[i:] // some devices send other short headers
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, nil // plain acknowledgement
	}
	var v struct {
		DPS  map[string]any `json:"dps"`
		Data struct {
			DPS map[string]any `json:"dps"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("tuya: reply is not JSON: %q", truncate(body, 60))
	}
	if v.DPS != nil {
		return v.DPS, nil
	}
	return v.Data.DPS, nil
}

func truncate(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}

// session opens a connection, negotiates a session key and runs fn.
func (d *Device) session(ctx context.Context, fn func(*session) error) error {
	if len(d.Key) != 16 {
		return errors.New("tuya: local key must be 16 bytes")
	}
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, 3*timeout)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", d.addr())
	if err != nil {
		return fmt.Errorf("tuya: %w", err)
	}
	defer conn.Close()
	dl, _ := ctx.Deadline() // always set: ctx has a timeout above
	_ = conn.SetDeadline(dl)
	s := &session{conn: conn, nc: conn, deadline: dl, key: d.Key}
	if err := s.negotiate(d.Key); err != nil {
		return err
	}
	return fn(s)
}

type session struct {
	conn     io.ReadWriter
	nc       net.Conn  // the same connection, for deadlines
	deadline time.Time // deadline of the whole exchange
	key      []byte    // key for the next frames (local key, then session key)
	seq      uint32
}

// waitAtMost makes the next reads give up after d, never later than the exchange deadline.
func (s *session) waitAtMost(d time.Duration) {
	dl := time.Now().Add(d)
	if !s.deadline.IsZero() && s.deadline.Before(dl) {
		dl = s.deadline
	}
	_ = s.nc.SetReadDeadline(dl)
}

func (s *session) negotiate(localKey []byte) error {
	local := make([]byte, 16)
	if _, err := rand.Read(local); err != nil {
		return err
	}
	if err := s.send(cmdSessKeyStart, local); err != nil {
		return err
	}
	cmd, body, err := s.recv()
	if err != nil {
		return fmt.Errorf("tuya: key negotiation: %w", err)
	}
	if cmd != cmdSessKeyResp || len(body) < 48 {
		return fmt.Errorf("tuya: key negotiation: unexpected reply cmd %d, %d bytes", cmd, len(body))
	}
	remote := body[:16]
	if !hmac.Equal(body[16:48], mac(localKey, local)) {
		return errors.New("tuya: key negotiation: device did not prove the local key (wrong key?)")
	}
	if err := s.send(cmdSessKeyFinish, mac(localKey, remote)); err != nil {
		return err
	}
	x := make([]byte, 16)
	for i := range x {
		x[i] = local[i] ^ remote[i]
	}
	s.key = ecbEncrypt(localKey, x) // 16 bytes in, 16 out (no padding)
	return nil
}

func (s *session) send(cmd uint32, plain []byte) error {
	s.seq++
	_, err := s.conn.Write(pack(s.seq, cmd, encrypt(s.key, plain), s.key))
	return err
}

// recv reads one frame and returns its decrypted payload (return code removed).
func (s *session) recv() (uint32, []byte, error) {
	cmd, payload, err := unpack(s.conn, s.key)
	if err != nil {
		return 0, nil, err
	}
	// 기기에서 온 프레임은 앞에 4바이트 반환 코드가 붙는다(없는 기기도 있다)
	if len(payload)%16 == 4 {
		if code := binary.BigEndian.Uint32(payload); code != 0 {
			return cmd, nil, fmt.Errorf("tuya: device returned code %d for cmd %d", code, cmd)
		}
		payload = payload[4:]
	}
	if len(payload) == 0 {
		return cmd, nil, nil
	}
	plain, err := decrypt(s.key, payload)
	if err != nil {
		return cmd, nil, err
	}
	if cmd == cmdHeartbeat {
		return s.recv()
	}
	return cmd, plain, nil
}

// pack builds a 3.4 frame around an already encrypted payload.
func pack(seq, cmd uint32, payload, key []byte) []byte {
	b := make([]byte, 16, 16+len(payload)+36)
	binary.BigEndian.PutUint32(b[0:], prefix)
	binary.BigEndian.PutUint32(b[4:], seq)
	binary.BigEndian.PutUint32(b[8:], cmd)
	binary.BigEndian.PutUint32(b[12:], uint32(len(payload)+32+4))
	b = append(b, payload...)
	b = append(b, mac(key, b)...)
	return binary.BigEndian.AppendUint32(b, suffix)
}

// unpack reads one 3.4 frame, checks its HMAC and returns cmd and the raw payload.
func unpack(r io.Reader, key []byte) (uint32, []byte, error) {
	head := make([]byte, 16)
	if _, err := io.ReadFull(r, head); err != nil {
		return 0, nil, fmt.Errorf("tuya: read: %w", err)
	}
	if binary.BigEndian.Uint32(head) != prefix {
		return 0, nil, errors.New("tuya: bad frame prefix")
	}
	n := binary.BigEndian.Uint32(head[12:])
	if n < 36 || n > 64*1024 {
		return 0, nil, fmt.Errorf("tuya: bad frame length %d", n)
	}
	rest := make([]byte, n)
	if _, err := io.ReadFull(r, rest); err != nil {
		return 0, nil, fmt.Errorf("tuya: read: %w", err)
	}
	payload, sum, tail := rest[:n-36], rest[n-36:n-4], rest[n-4:]
	if binary.BigEndian.Uint32(tail) != suffix {
		return 0, nil, errors.New("tuya: bad frame suffix")
	}
	if !hmac.Equal(sum, mac(key, append(head, payload...))) {
		return 0, nil, errors.New("tuya: bad frame HMAC (wrong key?)")
	}
	return binary.BigEndian.Uint32(head[8:]), payload, nil
}

func mac(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

func ecbEncrypt(key, plain []byte) []byte {
	c, _ := aes.NewCipher(key)
	out := make([]byte, len(plain))
	for i := 0; i < len(plain); i += 16 {
		c.Encrypt(out[i:i+16], plain[i:i+16])
	}
	return out
}

// encrypt pads with PKCS#7 and encrypts with AES-128-ECB.
func encrypt(key, plain []byte) []byte {
	pad := 16 - len(plain)%16
	p := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	return ecbEncrypt(key, p)
}

func decrypt(key, enc []byte) ([]byte, error) {
	if len(enc) == 0 || len(enc)%16 != 0 {
		return nil, fmt.Errorf("tuya: encrypted payload of %d bytes", len(enc))
	}
	c, _ := aes.NewCipher(key)
	out := make([]byte, len(enc))
	for i := 0; i < len(enc); i += 16 {
		c.Decrypt(out[i:i+16], enc[i:i+16])
	}
	pad := int(out[len(out)-1])
	if pad == 0 || pad > 16 || pad > len(out) {
		return nil, errors.New("tuya: bad padding (wrong key?)")
	}
	return out[:len(out)-pad], nil
}

// Int reads a numeric data point.
func Int(dps map[string]any, dp int) (int, bool) {
	switch v := dps[strconv.Itoa(dp)].(type) {
	case float64:
		return int(v), true
	case json.Number:
		n, err := v.Int64()
		return int(n), err == nil
	}
	return 0, false
}
