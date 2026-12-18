package kwp

import (
	"testing"
)

// Live KW1281 F6 identity dump (when flash 0x23 / KWP 0x1A are unusable).
// Run: ME7_BENCH=1 go test ./log/kwp -run TestLiveIdentProbe -v
func TestLiveIdentProbe(t *testing.T) {
	s, close := liveSession(t)
	defer close()
	t.Log("KW1281 ident")
	lines, err := s.ReadKW1281Ident()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReleaseKW1281(); err != nil {
		t.Fatal(err)
	}
	for i, line := range lines {
		t.Logf("F6[%d]=%q", i, line)
	}
}
