package kwp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Live KW1281 F6 identity dump (when flash 0x23 / KWP 0x1A are unusable).
// Run: ME7_BENCH=1 go test ./log/kwp -run TestLiveIdentProbe -v
func TestLiveIdentProbe(t *testing.T) {
	if os.Getenv("ME7_BENCH") == "" {
		t.Skip("set ME7_BENCH=1 to probe live ECU identity")
	}
	port := os.Getenv("ME7_BENCH_PORT")
	if port == "" {
		port = findUSBSerial()
	}
	if port == "" {
		t.Fatal("no port")
	}
	p, err := Open(port)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	s := &Session{Port: p, Src: Tester}
	lines, err := s.ReadKW1281Ident()
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range lines {
		t.Logf("F6[%d]=%q", i, line)
	}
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
