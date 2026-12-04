package kwp

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Manual/live only (ME7_BENCH=1). Not CI.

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

func TestLiveFast01Only(t *testing.T) {
	s, close := liveSession(t, 4*time.Second)
	defer close()
	if err := s.FastInit(0x01); err != nil {
		t.Fatal(err)
	}
	s.Pace()
	if err := s.StartSession(); err != nil {
		t.Fatal(err)
	}
	t.Logf("PASS tgt=%02X", s.Tgt)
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
