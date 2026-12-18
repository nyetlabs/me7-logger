package kwp

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"go.nyet.org/me7-logger/internal/kwptest"
)

func TestDoubleDelayDefault(t *testing.T) {
	if DoubleDelay(0) != 1200*time.Millisecond || DoubleDelay(15) != 1500*time.Millisecond {
		t.Fatal(DoubleDelay(0), DoubleDelay(15))
	}
}

// kw1281BlockWire is length, counter, title, 0x03 end (length includes end).
func kw1281BlockWire(counter, title byte) [][]byte {
	return [][]byte{{3}, {counter}, {title}, {kw1281BlockEnd}}
}

func kw1281IdentWire(counter byte) [][]byte {
	return kw1281BlockWire(counter, kw1281TitleID)
}

// complementAcks is ECU complements for length/counter/title of a sent block
// (no complement after the tester's 0x03 end).
func complementAcks(n, ctr, title byte) [][]byte {
	return [][]byte{{^n}, {^ctr}, {^title}}
}

// doubleSlowThroughEOC is KW1281 init + one F6, per-block ACK, ECU ACK, EOC.
// KW1281 has no address complement after ~KB2 (first block length follows).
func doubleSlowThroughEOC() [][]byte {
	reads := [][]byte{nil, {0x55}, {kw1281Key1}, {kw1281Key2}}
	reads = append(reads, kw1281IdentWire(0)...)
	reads = append(reads, complementAcks(3, 1, kw1281TitleACK)...)
	reads = append(reads, kw1281BlockWire(2, kw1281TitleACK)...) // ECU end-of-idents
	reads = append(reads, complementAcks(3, 3, kw1281TitleEOC)...)
	return reads
}

func TestStartDoubleSlow(t *testing.T) {
	reads := doubleSlowThroughEOC()
	reads = append(reads, nil, []byte{0x55}, []byte{kwpKey1}, []byte{kwpKey2}, []byte{kwpCompAt01})
	reads = append(reads,
		replyFrame(t, []byte{sidStartComm + 0x40, 0xEF, 0x8F}),
		replyFrame(t, []byte{sidStartSession + 0x40, 0x86}),
	)
	s := &Session{Port: &kwptest.Script{Timeout: ErrTimeout, Reads: reads}, NoEcho: true, Kind: 0x86, Sleep: func(time.Duration) {}}
	if err := s.StartDoubleSlow(0); err != nil {
		t.Fatal(err)
	}
}

func TestStartDoubleSlowWrongKW1281Keys(t *testing.T) {
	s := &Session{Port: &kwptest.Script{Timeout: ErrTimeout, Reads: [][]byte{nil, {0x55}, {0xEF}, {0x8F}, {0xEE}}}, NoEcho: true, Sleep: func(time.Duration) {}}
	err := s.StartDoubleSlow(0)
	if err == nil || !strings.Contains(err.Error(), "KW1281 keys") {
		t.Fatalf("got %v", err)
	}
}

func TestStartDoubleSlowWrongKWPKeys(t *testing.T) {
	reads := append(doubleSlowThroughEOC(), nil, []byte{0x55}, []byte{0x01}, []byte{0x8A}, []byte{0xFE})
	s := &Session{Port: &kwptest.Script{Timeout: ErrTimeout, Reads: reads}, NoEcho: true, Sleep: func(time.Duration) {}, Now: fastNow()}
	err := s.StartDoubleSlow(0)
	if err == nil || !strings.Contains(err.Error(), "KWP keys") {
		t.Fatalf("got %v", err)
	}
}

func TestKW1281ReadBlockEnd(t *testing.T) {
	// length 5: counter, title, two data bytes, end
	reads := [][]byte{{5}, {1}, {kw1281TitleID}, {0x41}, {0x42}, {kw1281BlockEnd}}
	s := &Session{Port: &kwptest.Script{Timeout: ErrTimeout, Reads: reads}, NoEcho: true, Sleep: func(time.Duration) {}}
	ctr, title, data, err := s.kw1281ReadBlock()
	if err != nil || ctr != 1 || title != kw1281TitleID || string(data) != "AB" {
		t.Fatalf("ctr=%d title=%02X data=%q err=%v", ctr, title, data, err)
	}
}

func TestReadKW1281Ident(t *testing.T) {
	reads := [][]byte{nil, {0x55}, {kw1281Key1}, {kw1281Key2}}
	part := []byte("8D0907551M  ")
	block := [][]byte{{byte(3 + len(part))}, {0}, {kw1281TitleID}}
	for _, b := range part {
		block = append(block, []byte{b})
	}
	block = append(block, []byte{kw1281BlockEnd})
	reads = append(reads, block...)
	reads = append(reads, complementAcks(3, 1, kw1281TitleACK)...)
	ver := []byte("0002")
	block2 := [][]byte{{byte(3 + len(ver))}, {2}, {kw1281TitleID}}
	for _, b := range ver {
		block2 = append(block2, []byte{b})
	}
	block2 = append(block2, []byte{kw1281BlockEnd})
	reads = append(reads, block2...)
	reads = append(reads, complementAcks(3, 3, kw1281TitleACK)...)
	reads = append(reads, kw1281BlockWire(4, kw1281TitleACK)...)
	reads = append(reads, complementAcks(3, 5, kw1281TitleEOC)...)
	s := &Session{Port: &kwptest.Script{Timeout: ErrTimeout, Reads: reads}, NoEcho: true, Sleep: func(time.Duration) {}}
	lines, err := s.ReadKW1281Ident()
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0] != "8D0907551M" || lines[1] != "0002" {
		t.Fatalf("%q", lines)
	}
}

func TestEncodePhysicalStartComm(t *testing.T) {
	var dst [16]byte
	n, err := EncodePhysical(dst[:], 0x01, Tester, []byte{sidStartComm})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dst[:n], []byte{0x81, 0x01, 0xF1, 0x81, 0xF4}) {
		t.Fatalf("% X", dst[:n])
	}
	n, err = EncodePhysical(dst[:], 0x10, Tester, []byte{sidStartComm})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dst[:n], []byte{0x81, 0x10, 0xF1, 0x81, 0x03}) {
		t.Fatalf("% X", dst[:n])
	}
}

func remapStopWire(t *testing.T) [][]byte {
	t.Helper()
	return [][]byte{
		replyFrame(t, []byte{sidStartComm + 0x40}),
		nil,
		replyFrame(t, []byte{sidStartComm + 1 + 0x40}),
	}
}

func TestReleaseKW1281KWP(t *testing.T) {
	reads := [][]byte{nil, {0x55}, {kwpKey1}, {kwpKey2}, {kwpCompAt01}}
	reads = append(reads, remapStopWire(t)...)
	s := &Session{Port: &kwptest.Script{Timeout: ErrTimeout, Reads: reads}, NoEcho: true, Sleep: func(time.Duration) {}, Tgt: 0x11, Active: 0x86}
	if err := s.ReleaseKW1281(); err != nil {
		t.Fatal(err)
	}
	if s.Tgt != 0 || s.Active != 0 {
		t.Fatalf("tgt %02X active %02X", s.Tgt, s.Active)
	}
}

func TestReleaseKW1281ThenKWP(t *testing.T) {
	reads := doubleSlowThroughEOC()
	reads = append(reads, nil, []byte{0x55}, []byte{kwpKey1}, []byte{kwpKey2}, []byte{kwpCompAt01})
	reads = append(reads, remapStopWire(t)...)
	s := &Session{Port: &kwptest.Script{Timeout: ErrTimeout, Reads: reads}, NoEcho: true, Sleep: func(time.Duration) {}}
	if err := s.ReleaseKW1281(); err != nil {
		t.Fatal(err)
	}
	if s.Tgt != 0 || s.Active != 0 {
		t.Fatalf("tgt %02X active %02X", s.Tgt, s.Active)
	}
}

func fastNow() func() time.Time {
	base := time.Now()
	n := 0
	return func() time.Time {
		n++
		return base.Add(time.Duration(n) * time.Second)
	}
}
