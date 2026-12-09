// Package mate turns a Navien Mate hot-water mat (Bluetooth model) on and off.
//
// The protocol comes from the 나비엔 스마트 app (2.13.0) and a phone's HCI
// log of that app, both read on 2026-12-09 (docs/research/10-navien-mat.md):
// 20-byte packets starting B2 with a checksum at the end, a hello carrying
// the mat's 6-byte ID first, then the mat notifies its status every second.
package mate

// The mat's GATT service and characteristics.
const (
	ServiceUUID = "00001c0d-d102-11e1-9b23-2ce2a80000dd"
	StatusUUID  = "00001c0d-d102-11e1-9b23-2ce2a80100dd" // notifies the status every second
	CommandUUID = "00001c0d-d102-11e1-9b23-2ce2a80200dd" // written; notifies the hello reply
)

// PacketLen is the length of every packet, both ways.
const PacketLen = 20

// ModeOff is the status mode of a mat that is off (1 is heating, 2 a
// reservation, 3 sleep and so on: the app's c7.a).
const ModeOff = 6

// blank is a packet with only its first byte set: the rest is FE, the app's filler.
func blank() []byte {
	b := make([]byte, PacketLen)
	for i := range b {
		b[i] = 0xfe
	}
	b[0] = 0xb2
	return b
}

// checksum is the low byte of the sum of bytes 1 to 18.
func checksum(b []byte) byte {
	var s byte
	for _, x := range b[1 : PacketLen-1] {
		s += x
	}
	return s
}

func seal(b []byte) []byte {
	b[PacketLen-1] = checksum(b)
	return b
}

// valid reports whether b is a whole packet with a good checksum.
func valid(b []byte) bool {
	return len(b) == PacketLen && b[0] == 0xb2 && checksum(b) == b[PacketLen-1]
}

// Hello is the first packet after connecting: B2 01, the mat's ID, filler.
func Hello(id [6]byte) []byte {
	b := blank()
	b[1] = 0x01
	copy(b[2:8], id[:])
	return seal(b)
}

// HelloReply reads the mat's answer to the hello (B2 F1 code ...). The app
// goes on for codes 0, 1 and 2; the mat that knows the ID answers 2.
func HelloReply(b []byte) (code byte, ok bool) {
	if !valid(b) || b[1] != 0xf1 {
		return 0, false
	}
	return b[2], true
}

// Status is one status notification (B2 00 ...).
type Status struct {
	raw [PacketLen]byte
}

// ParseStatus reads a status notification.
func ParseStatus(b []byte) (Status, bool) {
	var s Status
	if !valid(b) || b[1] != 0x00 {
		return s, false
	}
	copy(s.raw[:], b)
	return s, true
}

// Mode is the operation mode: ModeOff, or one of the heating modes.
func (s Status) Mode() byte { return s.raw[2] }

// On reports whether the mat is heating in any mode.
func (s Status) On() bool { return s.raw[2] != ModeOff }

// Bytes is the raw packet.
func (s Status) Bytes() []byte { return append([]byte(nil), s.raw[:]...) }

// Power is the command that turns the mat on or off, built from its last
// status like the app's power button: B2 80 06, the power and lock bits, the
// volume, status bytes 6 to 8 echoed, no reservation. On and off differ only
// in the power bit (0x02).
func Power(s Status, on bool) []byte {
	b := blank()
	b[1] = 0x80
	b[2] = ModeOff          // the app's "POWER_OFF" mode carries both
	bits := s.raw[3] & 0x04 // keep the lock
	if on {
		bits |= 0x02
	}
	b[3] = bits
	b[4] = s.raw[4] & 0xf0 // volume in the high nibble
	copy(b[6:9], s.raw[6:9])
	for i := 10; i <= 14; i++ {
		b[i] = 0 // no power-on reservation, no time
	}
	return seal(b)
}
