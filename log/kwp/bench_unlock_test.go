package kwp

import (
	"testing"
)

// TestLiveUnlockDevelopment: SoftContinue EG/DQ — SA then 0x86 then 0x23.
// Cold-boot the ECU. ME7_BENCH=1.
func TestLiveUnlockDevelopment(t *testing.T) {
	s, close := liveSession(t)
	defer close()
	t.Log("slow init 01")
	kb1, kb2, comp, err := s.SlowInit(0x01)
	if err != nil {
		t.Fatalf("SlowInit: %v", err)
	}
	t.Logf("keys %02X %02X comp %02X", kb1, kb2, comp)
	if kw1281Keys(kb1, kb2) {
		releaseWake(t, s, kb1, kb2)
		t.Skip("KW1281 keys; KWP slow-init test")
	}
	s.Tgt = kw1281Addr
	s.sleep(w5)
	if err := s.startComm(); err != nil {
		t.Fatalf("StartComm: %v", err)
	}
	s.SoftContinue = true
	s.Kind = 0x86
	s.Pace()
	if err := s.StartSession(); err != nil {
		t.Fatalf("SoftContinue session: %v", err)
	}
	t.Logf("after soft Active=%02X", s.Active)
	s.Pace()
	if err := s.UnlockDevelopment(); err != nil {
		t.Fatalf("UnlockDevelopment: %v", err)
	}
	t.Logf("after unlock Active=%02X", s.Active)
	if s.Active != 0x86 {
		t.Fatalf("want Active 0x86, got %02X", s.Active)
	}
	s.Pace()
	var ram [2]byte
	err = s.ReadMemory(0x380000, 2, ram[:])
	if n := AsNegResponse(err); n != nil && n.SID == sidReadMemory && n.NRC == 0x11 {
		// EG-5626 ASW: 0x23/0x3D SNS even under live 0x86 (no stock read/write).
		t.Logf("0x23 SNS 0x11 under Active=0x86 (ASW has no ReadMemoryByAddress)")
		return
	}
	if err != nil {
		t.Fatalf("0x23: %v", err)
	}
	t.Logf("0x23 ok % X", ram[:])
}
