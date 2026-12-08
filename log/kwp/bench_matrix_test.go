package kwp

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// Manual/live only (ME7_BENCH=1). Not CI. Name by slow-table class
// (kwp11 / kwp01) and FAST target, not box PN suffixes.

// Handoff F6/ACK/EOC can succeed while second init stays KW1281 (keys 01 8A),
// same as NefMoto --slow "held". Prefer SLOW-0x11 on those boxes.
func TestLiveDoubleSlow(t *testing.T) {
	s, close := liveSession(t, 5*time.Second)
	defer close()
	t.Log("double slow")
	err := s.StartDoubleSlow(3500 * time.Millisecond)
	if err == nil {
		t.Log("SLOW-0x00 remap PASS")
		return
	}
	if strings.Contains(err.Error(), "keys") || strings.Contains(err.Error(), "timeout") {
		t.Logf("SLOW-0x00 characterized: %v", err)
		return
	}
	t.Fatalf("SLOW-0x00: %v", err)
}

func TestLiveFast(t *testing.T) {
	skipWrongFast(t, 0x01)
	s, close := liveSession(t, 3*time.Second)
	defer close()
	t.Log("fast connect")
	if err := s.FastConnect(0x01); err != nil {
		t.Fatalf("FastConnect: %v", err)
	}
	s.Pace()
	if err := s.StartSession(); err != nil {
		t.Fatalf("session: %v", err)
	}
	t.Logf("FAST PASS tgt=0x%02X", s.Tgt)
	liveFastTgt = s.Tgt
}

func TestLiveFast01Only(t *testing.T) { liveFastInitSession(t, 0x01) }
func TestLiveFast10Only(t *testing.T) { liveFastInitSession(t, 0x10) }

func liveFastInitSession(t *testing.T, tgt byte) {
	t.Helper()
	skipWrongFast(t, tgt)
	s, close := liveSession(t, 5*time.Second)
	defer close()
	t.Logf("fast init %02X", tgt)
	if err := s.FastInit(tgt); err != nil {
		t.Fatal(err)
	}
	s.Pace()
	if err := s.StartSession(); err != nil {
		t.Fatal(err)
	}
	t.Logf("PASS tgt=%02X", s.Tgt)
}

// kwp01: KWP at 0x01 (no KW1281 / no 0x11); FAST physical 0x10 on this class.

func TestLiveKwp01Fast10Ident(t *testing.T) {
	skipWrongFast(t, 0x10)
	s, close := liveSession(t, 5*time.Second)
	defer close()
	t.Log("fast init 10")
	if err := s.FastInit(0x10); err != nil {
		t.Fatal(err)
	}
	s.Pace()
	data, err := s.ReadECUIdentification(0x9B)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("FAST-0x10 1A 9B %q", data)
}

func TestLiveKwp01Slow01Ident(t *testing.T) {
	s, close := liveSession(t, 5*time.Second)
	defer close()
	t.Log("slow init 01")
	kb1, kb2, comp, err := s.SlowInit(0x01)
	if err != nil {
		t.Fatal(err)
	}
	if kw1281Keys(kb1, kb2) {
		t.Skip("KW1281 keys; KWP slow-init test")
	}
	if kb1 != kwpKey1 || kb2 != kwpKey2 || comp != kwpCompAt01 {
		t.Fatalf("keys %02X %02X comp %02X want EF 8F FE", kb1, kb2, comp)
	}
	s.sleep(w5)
	if err := s.startComm(); err != nil {
		t.Fatal(err)
	}
	s.Pace()
	data, err := s.ReadECUIdentification(0x9B)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("SLOW-0x01 1A 9B %q", data)
}

func TestLiveKwp01Slow00Fail(t *testing.T) {
	s, close := liveSession(t, 5*time.Second)
	defer close()
	t.Log("double slow")
	err := s.StartDoubleSlow(1500 * time.Millisecond)
	if err == nil {
		t.Fatal("unexpected SLOW-0x00 success")
	}
	msg := err.Error()
	if strings.Contains(msg, "KWP keys") || (strings.Contains(msg, "KWP init") && strings.Contains(msg, "timeout")) {
		t.Skip("KW1281 box; KWP stage failed")
	}
	if !strings.Contains(err.Error(), "KW1281 keys") {
		t.Fatalf("want KW1281 key miss, got %v", err)
	}
	t.Logf("SLOW-0x00 fail OK: %v", err)
}

// TestLiveSessionNRCProbe logs full SID 0x10 / 0x23 / 0x1A / 0xBE payloads after
// SLOW-0x01 StartComm. Used to close EG/DQ ASW-vs-live Session contradictions.
// Cold-boot the ECU (no flasher) before ME7_BENCH=1.
func TestLiveSessionNRCProbe(t *testing.T) {
	s, close := liveSession(t, 5*time.Second)
	defer close()
	t.Log("slow init 01")
	kb1, kb2, comp, err := s.SlowInit(0x01)
	if err != nil {
		t.Fatalf("SlowInit 0x01: %v", err)
	}
	t.Logf("keys %02X %02X comp %02X", kb1, kb2, comp)
	if kw1281Keys(kb1, kb2) {
		t.Skip("KW1281 keys; KWP slow-init test")
	}
	s.sleep(w5)
	if err := s.startComm(); err != nil {
		t.Fatalf("StartComm: %v", err)
	}
	for _, kind := range []byte{0x81, 0x85, 0x86} {
		s.Pace()
		s.tx[0] = sidStartSession
		s.tx[1] = kind
		pay, err := s.exchangeRaw(2)
		if err != nil {
			t.Logf("10 %02X err %v", kind, err)
			continue
		}
		t.Logf("10 %02X -> % X", kind, pay)
	}
	s.Pace()
	var ram [2]byte
	if err := s.ReadMemory(0x380000, 2, ram[:]); err != nil {
		t.Logf("0x23: %v", err)
	} else {
		t.Logf("0x23 ok % X", ram[:])
	}
	s.Pace()
	if data, err := s.ReadECUIdentification(0x9B); err != nil {
		t.Logf("0x1A 9B: %v", err)
	} else {
		t.Logf("0x1A 9B %q", data)
	}
	s.Pace()
	s.tx[0] = sidHandler
	if pay, err := s.exchangeRaw(1); err != nil {
		t.Logf("0xBE: %v", err)
	} else {
		t.Logf("0xBE -> % X", pay)
	}
}

func liveSession(t *testing.T, idle time.Duration) (*Session, func()) {
	t.Helper()
	port := livePort(t)
	if idle > 0 {
		t.Logf("idle %s", idle)
		time.Sleep(idle)
	}
	t.Logf("open %s", port)
	p, err := Open(port)
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		Port: p, Src: Tester, Kind: 0x86,
		NoEcho: os.Getenv("ME7_BENCH_NO_ECHO") == "1",
	}
	return s, func() {
		// SlowInit alone does not set Tgt. A KWP 0x82 there is not a stop.
		if s.Active != 0 || s.Tgt != 0 {
			_ = s.End()
		}
		_ = p.Close()
	}
}

func kw1281Keys(kb1, kb2 byte) bool {
	return kb1 == kw1281Key1 && kb2 == kw1281Key2
}

func kwpKeys(kb1, kb2 byte) bool {
	return kb1 == kwpKey1 && kb2 == kwpKey2
}

var (
	liveClassOnce sync.Once
	liveSawKW1281 bool
	liveSawKWP    bool
	liveFastTgt   byte
)

// liveFastClass slow-inits once per process. Later FAST tests reuse the result.
func liveFastClass(t *testing.T) (kw1281, kwpBox bool) {
	t.Helper()
	liveClassOnce.Do(func() {
		s, done := liveSession(t, 5*time.Second)
		defer done()
		t.Log("class slow init")
		kb1, kb2, _, err := s.SlowInit(0x01)
		if err != nil {
			t.Logf("class: %v", err)
			return
		}
		liveSawKW1281 = kw1281Keys(kb1, kb2)
		liveSawKWP = kwpKeys(kb1, kb2)
		t.Logf("class keys %02X %02X", kb1, kb2)
	})
	return liveSawKW1281, liveSawKWP
}

func skipWrongFast(t *testing.T, tgt byte) {
	t.Helper()
	if liveFastTgt != 0 {
		if tgt != liveFastTgt {
			t.Skipf("fast target 0x%02X; skip 0x%02X", liveFastTgt, tgt)
		}
		return
	}
	kw1281, kwpBox := liveFastClass(t)
	if kw1281 && tgt == 0x10 {
		t.Skip("KW1281 box; FAST 0x10 is the other class")
	}
	if kwpBox && tgt == 0x01 {
		t.Skip("KWP box; FAST 0x01 is the other class")
	}
}

func livePort(t *testing.T) string {
	t.Helper()
	if os.Getenv("ME7_BENCH") != "1" {
		t.Skip("set ME7_BENCH=1")
	}
	port := os.Getenv("ME7_BENCH_PORT")
	if port == "" {
		port = FindUSBSerial()
	}
	if port == "" {
		t.Fatal("no port")
	}
	return port
}
