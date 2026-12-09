package mate

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func pkt(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The packets below are from the phone's HCI log of 2026-12-09: the app
// turning the mat off, then on again.
func TestPowerFromTheLog(t *testing.T) {
	on, ok := ParseStatus(pkt(t, "b2 00 01 02 02 02 2e 19 19 23 1f 20 fe fe fe 15 60 13 04 4f"))
	if !ok || !on.On() || on.Mode() != 1 {
		t.Fatalf("status on: ok %v on %v mode %d", ok, on.On(), on.Mode())
	}
	if got, want := Power(on, false), pkt(t, "b2 80 06 00 00 fe 2e 19 19 fe 00 00 00 00 00 fe fe fe fe da"); !bytes.Equal(got, want) {
		t.Errorf("off:\n got % x\nwant % x", got, want)
	}

	off, ok := ParseStatus(pkt(t, "b2 00 06 00 02 00 2f 19 19 fe 00 00 00 00 00 00 60 13 04 de"))
	if !ok || off.On() {
		t.Fatalf("status off: ok %v on %v", ok, off.On())
	}
	if got, want := Power(off, true), pkt(t, "b2 80 06 02 00 fe 2f 19 19 fe 00 00 00 00 00 fe fe fe fe dd"); !bytes.Equal(got, want) {
		t.Errorf("on:\n got % x\nwant % x", got, want)
	}
}

func TestHello(t *testing.T) {
	// a made-up ID; the real one lives only in the Jetson's settings
	got := Hello([6]byte{1, 2, 3, 4, 5, 6})
	want := pkt(t, "b2 01 01 02 03 04 05 06 fe fe fe fe fe fe fe fe fe fe fe 00")
	if !bytes.Equal(got, want) {
		t.Errorf("hello:\n got % x\nwant % x", got, want)
	}
	code, ok := HelloReply(pkt(t, "b2 f1 02 ff ff ff ff ff ff ff ff ff ff ff ff ff ff ff ff e3"))
	if !ok || code != 2 {
		t.Errorf("reply: code %d ok %v", code, ok)
	}
}

func TestBadPackets(t *testing.T) {
	good := pkt(t, "b2 00 01 02 02 02 2e 19 19 23 1f 20 fe fe fe 15 60 13 04 4f")
	bad := append([]byte(nil), good...)
	bad[19]++
	for name, b := range map[string][]byte{"checksum": bad, "short": good[:19], "reply as status": pkt(t, "b2 f1 02 ff ff ff ff ff ff ff ff ff ff ff ff ff ff ff ff e3")} {
		if _, ok := ParseStatus(b); ok {
			t.Errorf("%s: parsed", name)
		}
	}
	if _, ok := HelloReply(good); ok {
		t.Error("status read as a hello reply")
	}
}
