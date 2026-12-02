package tuya

import (
	"crypto/aes"
	"encoding/binary"
	"testing"
)

// announcement builds a broadcast packet the way a device does on port 6667.
func announcement(t *testing.T, json string) []byte {
	t.Helper()
	plain := []byte(json)
	pad := 16 - len(plain)%16
	for range pad {
		plain = append(plain, byte(pad))
	}
	c, _ := aes.NewCipher(udpKey)
	enc := make([]byte, len(plain))
	for i := 0; i < len(plain); i += 16 {
		c.Encrypt(enc[i:i+16], plain[i:i+16])
	}
	b := binary.BigEndian.AppendUint32(nil, prefix)
	b = binary.BigEndian.AppendUint32(b, 0)    // seq
	b = binary.BigEndian.AppendUint32(b, 0x13) // cmd
	b = binary.BigEndian.AppendUint32(b, uint32(4+len(enc)+8))
	b = binary.BigEndian.AppendUint32(b, 0) // return code
	b = append(b, enc...)
	b = binary.BigEndian.AppendUint32(b, 0) // CRC(검사하지 않음)
	return binary.BigEndian.AppendUint32(b, suffix)
}

func TestDecodeAnnouncement(t *testing.T) {
	pkt := announcement(t, `{"ip":"172.30.1.10","gwId":"dev123","active":2,"encrypt":true,"productKey":"pk","version":"3.4"}`)
	a, err := decodeAnnouncement(pkt, true)
	if err != nil {
		t.Fatal(err)
	}
	if a.IP != "172.30.1.10" || a.GwID != "dev123" || a.Version != "3.4" {
		t.Fatalf("got %+v", a)
	}
	if _, err := decodeAnnouncement([]byte("not a packet at all, really"), true); err == nil {
		t.Fatal("garbage should not decode")
	}
}
