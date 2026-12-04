package kwp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	err := s.StartDoubleSlow(3500 * time.Millisecond)
	if err == nil {
		t.Log("SLOW-0x00 remap PASS")
		return
	}
	if strings.Contains(err.Error(), "KWP keys") || strings.Contains(err.Error(), "timeout") {
		t.Logf("SLOW-0x00 characterized: %v", err)
		return
	}
	t.Fatalf("SLOW-0x00: %v", err)
}

func TestLiveFast(t *testing.T) {
	s, close := liveSession(t, 3*time.Second)
	defer close()
	if err := s.FastConnect(0x01); err != nil {
		t.Fatalf("FastConnect: %v", err)
	}
	s.Pace()
	if err := s.StartSession(); err != nil {
		t.Fatalf("session: %v", err)
	}
	t.Logf("FAST PASS tgt=0x%02X", s.Tgt)
}

func TestLiveFast01Only(t *testing.T) { liveFastInitSession(t, 0x01) }
func TestLiveFast10Only(t *testing.T) { liveFastInitSession(t, 0x10) }

func liveFastInitSession(t *testing.T, tgt byte) {
	t.Helper()
	s, close := liveSession(t, 4*time.Second)
	defer close()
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
	s, close := liveSession(t, 5*time.Second)
	defer close()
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
	kb1, kb2, comp, err := s.SlowInit(0x01)
	if err != nil {
		t.Fatal(err)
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
	err := s.StartDoubleSlow(1500 * time.Millisecond)
	if err == nil {
		t.Fatal("unexpected SLOW-0x00 success")
	}
	if !strings.Contains(err.Error(), "KW1281 keys") {
		t.Fatalf("want KW1281 key miss, got %v", err)
	}
	t.Logf("SLOW-0x00 fail OK: %v", err)
}

func liveSession(t *testing.T, idle time.Duration) (*Session, func()) {
	t.Helper()
	port := livePort(t)
	time.Sleep(idle)
	p, err := Open(port)
	if err != nil {
		t.Fatal(err)
	}
	return &Session{Port: p, Src: Tester, Kind: 0x86}, func() { _ = p.Close() }
}

func livePort(t *testing.T) string {
	t.Helper()
	if os.Getenv("ME7_BENCH") == "" {
		t.Skip("set ME7_BENCH=1")
	}
	port := os.Getenv("ME7_BENCH_PORT")
	if port == "" {
		port = findUSBSerial()
	}
	if port == "" {
		t.Fatal("no port")
	}
	return port
}

func findUSBSerial() string {
	var pats []string
	if runtime.GOOS == "darwin" {
		pats = []string{"/dev/cu.usbserial*", "/dev/cu.usbmodem*"}
	} else {
		pats = []string{"/dev/ttyUSB*", "/dev/ttyACM*"}
	}
	for _, pat := range pats {
		m, _ := filepath.Glob(pat)
		if len(m) > 0 {
			return m[0]
		}
	}
	return ""
}
