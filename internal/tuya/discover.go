package tuya

import (
	"context"
	"crypto/aes"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

// Tuya devices announce themselves on the LAN every few seconds by UDP
// broadcast: port 6666 in plain JSON (old firmware), port 6667 encrypted with
// a key that is the same for every device. Seen 2026-12-02 from the feeder
// (protocol 3.4): a 55AA frame with a 4-byte return code and a CRC instead of
// an HMAC, payload AES-ECB(md5("yGAdlopoPVldABfn")).
var udpKey = func() []byte { k := md5.Sum([]byte("yGAdlopoPVldABfn")); return k[:] }()

// Announcement is what a device broadcasts.
type Announcement struct {
	IP      string `json:"ip"`
	GwID    string `json:"gwId"`
	Version string `json:"version"`
}

// decodeAnnouncement reads one broadcast packet.
func decodeAnnouncement(pkt []byte, encrypted bool) (Announcement, error) {
	var a Announcement
	if len(pkt) < 28 || binary.BigEndian.Uint32(pkt) != prefix {
		return a, errors.New("tuya: not an announcement")
	}
	body := pkt[20 : len(pkt)-8] // 헤더 16 + 반환 코드 4, 끝의 CRC 4 + 꼬리 4
	if encrypted {
		if len(body)%16 != 0 {
			return a, errors.New("tuya: announcement length")
		}
		c, _ := aes.NewCipher(udpKey)
		out := make([]byte, len(body))
		for i := 0; i < len(body); i += 16 {
			c.Decrypt(out[i:i+16], body[i:i+16])
		}
		pad := int(out[len(out)-1])
		if pad == 0 || pad > 16 {
			return a, errors.New("tuya: announcement padding")
		}
		body = out[:len(out)-pad]
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return a, fmt.Errorf("tuya: announcement JSON: %w", err)
	}
	return a, nil
}

// Discover waits for the device with id to announce itself and returns its IP.
func Discover(ctx context.Context, id string) (string, error) {
	found := make(chan string, 1)
	var conns []net.PacketConn
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()
	for _, p := range []struct {
		addr      string
		encrypted bool
	}{{":6666", false}, {":6667", true}} {
		c, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp4", p.addr)
		if err != nil {
			continue // 다른 프로그램이 쓰고 있으면 남은 포트로 찾는다
		}
		conns = append(conns, c)
		go func(c net.PacketConn, encrypted bool) {
			buf := make([]byte, 2048)
			for {
				n, _, err := c.ReadFrom(buf)
				if err != nil {
					return
				}
				if a, err := decodeAnnouncement(buf[:n], encrypted); err == nil && a.GwID == id && a.IP != "" {
					select {
					case found <- a.IP:
					default:
					}
					return
				}
			}
		}(c, p.encrypted)
	}
	if len(conns) == 0 {
		return "", errors.New("tuya: cannot listen on UDP 6666/6667")
	}
	select {
	case ip := <-found:
		return ip, nil
	case <-ctx.Done():
		return "", fmt.Errorf("tuya: device did not announce itself: %w", ctx.Err())
	case <-time.After(30 * time.Second):
		return "", errors.New("tuya: device did not announce itself in 30s")
	}
}
