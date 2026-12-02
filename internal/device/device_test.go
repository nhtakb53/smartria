package device

import "testing"

func TestCompleteWaitsForEverySource(t *testing.T) {
	h := NewHub()
	if !h.Complete() {
		t.Fatal("a hub with no sources expected is complete")
	}
	h.Expect("shome")
	h.Expect("wol/pc")
	h.Ready("wol/pc") // PC 스위치는 바로 준비된다
	if h.Complete() {
		t.Fatal("complete while sHome has not published yet")
	}
	h.Ready("shome")
	h.Ready("shome") // 여러 번 불러도 된다
	if !h.Complete() {
		t.Fatal("not complete after every source is ready")
	}
}
