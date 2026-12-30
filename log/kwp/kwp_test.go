package kwp

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.nyet.org/me7-logger/internal/kwptest"
)

func TestEncodeKnownFrames(t *testing.T) {
	// Captured StartCommunication request / positive reply (headerless).
	var dst [16]byte
	n, err := Encode(dst[:], 0x11, Tester, []byte{0x81})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dst[:n], []byte{0x01, 0x81, 0x82}) {
		t.Fatalf("% X", dst[:n])
	}
	tgt, src, pay, err := Decode([]byte{0x03, 0xC1, 0xEF, 0x8F, 0x42})
	if err != nil || tgt != 0 || src != 0 || !bytes.Equal(pay, []byte{0xC1, 0xEF, 0x8F}) {
		t.Fatalf("decode %02X %02X %X %v", tgt, src, pay, err)
	}
}

func TestDecodeAddressedFrame(t *testing.T) {
	frame := []byte{0x81, 0xF1, 0x11, 0xC1, 0x44}
	tgt, src, pay, err := Decode(frame)
	if err != nil || tgt != 0xF1 || src != 0x11 || !bytes.Equal(pay, []byte{0xC1}) {
		t.Fatalf("decode %02X %02X %X %v", tgt, src, pay, err)
	}
}

func TestEncodeDecodeExtendedLength(t *testing.T) {
	payload := make([]byte, 107)
	for i := range payload {
		payload[i] = byte(i)
	}
	var dst [128]byte
	n, err := Encode(dst[:], 0x11, Tester, payload)
	if err != nil {
		t.Fatal(err)
	}
	if dst[0] != 0x00 || dst[1] != byte(len(payload)) {
		t.Fatalf("header % X", dst[:4])
	}
	_, _, pay, err := Decode(dst[:n])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pay, payload) {
		t.Fatalf("round trip mismatch: got %d bytes, want %d", len(pay), len(payload))
	}
}

func TestSlowAddressBits(t *testing.T) {
	p := &bitPort{}
	if err := SendSlowAddress(p, 0x11, p.mark); err != nil {
		t.Fatal(err)
	}
	// start 0, then 0x11 LSB first (1,0,0,0,1,0,0,0), stop 1. Bit 7 is 0.
	want := []bool{false, true, false, false, false, true, false, false, false, true}
	if len(p.bits) != len(want) {
		t.Fatalf("bits %v", p.bits)
	}
	for i := range want {
		if p.bits[i] != want[i] {
			t.Fatalf("bit %d got %v want %v (%v)", i, p.bits[i], want[i], p.bits)
		}
	}
}

type bitPort struct {
	kwptest.Nop
	bits []bool
}

func (p *bitPort) mark(time.Duration) { p.bits = append(p.bits, true) }
func (p *bitPort) Break(time.Duration) error {
	p.bits = append(p.bits, false)
	return nil
}

func replyFrame(t *testing.T, pay []byte) []byte {
	t.Helper()
	dst := make([]byte, len(pay)+4)
	n, err := Encode(dst, Tester, 0x11, pay)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), dst[:n]...)
}

func TestReadMemoryNoAlloc(t *testing.T) {
	p := &kwptest.Mem{Reply: replyFrame(t, []byte{sidReadMemPos, 0x34, 0x12}), Timeout: ErrTimeout}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	dst := make([]byte, 2)
	var got uint16
	allocs := testing.AllocsPerRun(50, func() {
		p.Reset()
		if err := s.ReadMemory(0x380100, 2, dst); err != nil {
			t.Fatalf("read: %v", err)
		}
		got = Word(dst, 0, 2)
	})
	if allocs != 0 {
		t.Fatalf("allocs %v", allocs)
	}
	if got != 0x1234 {
		t.Fatalf("word %x", got)
	}
}

func TestEchoMismatch(t *testing.T) {
	p := &kwptest.Mem{
		Reply:       replyFrame(t, []byte{sidReadMemPos, 0x34, 0x12}),
		Timeout:     ErrTimeout,
		CorruptEcho: true,
	}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	err := s.ReadMemory(0x380100, 2, make([]byte, 2))
	if err == nil || !strings.Contains(err.Error(), "echo mismatch") {
		t.Fatalf("want echo mismatch, got %v", err)
	}
}

func TestSlowInitDrainsStaleNoiseAndEcho(t *testing.T) {
	p := &kwptest.Script{Timeout: ErrTimeout, Reads: [][]byte{
		{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}, // address bit-bang leftovers
		nil,    // drain quiet
		{0x55}, // sync
		{0xEF}, // KB1
		{0x8F}, // KB2
		{0x70}, // echo of ^KB2
		{0xEE}, // complement
	}}
	s := &Session{Port: p, Sleep: func(time.Duration) {}}
	kb1, kb2, comp, err := s.SlowInit(0x11)
	if err != nil {
		t.Fatal(err)
	}
	if kb1 != 0xEF || kb2 != 0x8F || comp != 0xEE {
		t.Fatalf("got kb1=%02X kb2=%02X comp=%02X", kb1, kb2, comp)
	}
}

// skipBaud mirrors osPort: identical SetBaud is a no-op (macOS EINVAL).
type skipBaud struct {
	kwptest.Script
	baud int
	real int
}

func (p *skipBaud) SetBaud(baud int) error {
	if baud == p.baud {
		return nil
	}
	p.baud = baud
	p.real++
	return nil
}

func TestSlowInitSkipsRedundantSetBaud(t *testing.T) {
	reads := [][]byte{
		nil,    // soft drain quiet
		{0x55}, // sync
		{0xEF}, {0x8F}, {0x70}, {0xEE},
		nil, {0x55}, {0xEF}, {0x8F}, {0x70}, {0xEE},
	}
	p := &skipBaud{
		Script: kwptest.Script{Timeout: ErrTimeout, Reads: reads},
		baud:   initBaud, // already at initBaud after Open
	}
	s := &Session{Port: p, Sleep: func(time.Duration) {}}
	for i := 0; i < 2; i++ {
		if _, _, _, err := s.SlowInit(0x11); err != nil {
			t.Fatalf("init %d: %v", i, err)
		}
	}
	if p.real != 0 {
		t.Fatalf("real SetBaud calls %d, want 0 (skip same rate)", p.real)
	}
}

func TestSlowInitOneSetBaudPerCall(t *testing.T) {
	sp := &baudScript{
		Script: kwptest.Script{Timeout: ErrTimeout, Reads: [][]byte{
			nil, {0x55}, {0xEF}, {0x8F}, {0x70}, {0xEE},
		}},
	}
	s := &Session{Port: sp, Sleep: func(time.Duration) {}}
	if _, _, _, err := s.SlowInit(0x11); err != nil {
		t.Fatal(err)
	}
	if len(sp.Bauds) != 1 || sp.Bauds[0] != initBaud {
		t.Fatalf("Bauds %v, want one %d", sp.Bauds, initBaud)
	}
}

type baudScript struct {
	kwptest.Script
	Bauds []int
}

func (p *baudScript) SetBaud(baud int) error {
	p.Bauds = append(p.Bauds, baud)
	return nil
}

// flushPort clears junk on ResetInputBuffer so soft drain never sees it.
type flushPort struct {
	kwptest.Nop
	junk    []byte
	reads   [][]byte
	ri      int
	flushed bool
}

func (p *flushPort) ResetInputBuffer() error {
	p.junk = nil
	p.flushed = true
	return nil
}

func (p *flushPort) SetBaud(int) error { return nil }

func (p *flushPort) Read(b []byte) (int, error) {
	if len(p.junk) > 0 {
		n := copy(b, p.junk)
		p.junk = p.junk[n:]
		return n, nil
	}
	if p.ri >= len(p.reads) {
		return 0, ErrTimeout
	}
	chunk := p.reads[p.ri]
	p.ri++
	if chunk == nil {
		return 0, ErrTimeout
	}
	return copy(b, chunk), nil
}

func (p *flushPort) Write(b []byte) (int, error) { return len(b), nil }

func TestSlowInitHardFlush(t *testing.T) {
	p := &flushPort{
		junk:  []byte{0x00, 0x00, 0x00},
		reads: [][]byte{nil, {0x55}, {0xEF}, {0x8F}, {0x70}, {0xEE}},
	}
	s := &Session{Port: p, Sleep: func(time.Duration) {}}
	kb1, kb2, comp, err := s.SlowInit(0x11)
	if err != nil {
		t.Fatal(err)
	}
	if !p.flushed {
		t.Fatal("ResetInputBuffer not called")
	}
	if kb1 != 0xEF || kb2 != 0x8F || comp != 0xEE {
		t.Fatalf("got kb1=%02X kb2=%02X comp=%02X", kb1, kb2, comp)
	}
}

func TestDefineLocalFrame(t *testing.T) {
	var dst [8]byte
	n := DefineByMemoryAddress(dst[:], 0xF0, 0x380100, 2)
	if !bytes.Equal(dst[:n], []byte{sidDefineLocal, DefineByAddress, 0xF0, 0x38, 0x01, 0x00, 2}) {
		t.Fatalf("% X", dst[:n])
	}
	if ReadLocal(dst[:], 0xF0) != 2 || dst[0] != sidReadLocal {
		t.Fatal(dst[:2])
	}
}

type recPort struct {
	kwptest.Mem
	wrote []byte
}

func (p *recPort) Write(b []byte) (int, error) {
	p.wrote = append(p.wrote, b...)
	return p.Mem.Write(b)
}

func TestStartSlowContinuesOnStartCommSNS(t *testing.T) {
	nrc := replyFrame(t, []byte{sidNeg, sidStartComm, 0x11})
	ok := replyFrame(t, []byte{sidStartSession + 0x40, 0x86})
	p := &kwptest.Script{Timeout: ErrTimeout, Reads: [][]byte{
		nil, {0x55}, {0xDF}, {0x8F}, {0xEE},
		nrc, ok,
	}}
	s := &Session{Port: p, Kind: 0x86, NoEcho: true, Sleep: func(time.Duration) {}}
	if _, err := s.StartSlow(0x11); err != nil {
		t.Fatal(err)
	}
	if s.Active != 0x86 {
		t.Fatalf("Active %02X", s.Active)
	}
}

func TestStartSlowRejectsOtherStartCommNRC(t *testing.T) {
	nrc := replyFrame(t, []byte{sidNeg, sidStartComm, 0x22})
	p := &kwptest.Script{Timeout: ErrTimeout, Reads: [][]byte{
		nil, {0x55}, {0xEF}, {0x8F}, {0xEE},
		nrc,
	}}
	s := &Session{Port: p, NoEcho: true, Sleep: func(time.Duration) {}}
	_, err := s.StartSlow(0x11)
	n := AsNegResponse(err)
	if n == nil || n.SID != sidStartComm || n.NRC != 0x22 {
		t.Fatalf("got %v", err)
	}
}

func TestStartSessionKind(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind byte
		want byte
	}{
		{"default", 0, SessionDefault},
		{"explicit stock", 0x81, 0x81},
		{"development", 0x86, 0x86},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &recPort{Mem: kwptest.Mem{
				Reply:   replyFrame(t, []byte{sidStartSession + 0x40, tc.want}),
				Timeout: ErrTimeout,
			}}
			s := &Session{Port: p, Tgt: 0x11, Src: Tester, Kind: tc.kind, Sleep: func(time.Duration) {}}
			if err := s.StartSession(); err != nil {
				t.Fatal(err)
			}
			if s.Active != tc.want {
				t.Fatalf("Active %02X want %02X", s.Active, tc.want)
			}
			var want [16]byte
			wn, _ := Encode(want[:], 0x11, Tester, []byte{sidStartSession, tc.want})
			if !bytes.Equal(p.wrote, want[:wn]) {
				t.Fatalf("wrote % X, want % X", p.wrote, want[:wn])
			}
		})
	}
}

func TestStartSessionSoftContinue(t *testing.T) {
	neg86 := replyFrame(t, []byte{sidNeg, sidStartSession, 0x33})
	neg81 := replyFrame(t, []byte{sidNeg, sidStartSession, 0x12})
	ok81 := replyFrame(t, []byte{sidStartSession + 0x40, SessionDefault})

	t.Run("retry81", func(t *testing.T) {
		p := &kwptest.Mem{Replies: [][]byte{neg86, ok81}, Timeout: ErrTimeout}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Kind: 0x86, SoftContinue: true, Sleep: func(time.Duration) {}}
		if err := s.StartSession(); err != nil {
			t.Fatal(err)
		}
		if s.Active != SessionDefault {
			t.Fatalf("Active %02X", s.Active)
		}
	})
	t.Run("bothNRC", func(t *testing.T) {
		p := &kwptest.Mem{Replies: [][]byte{neg86, neg81}, Timeout: ErrTimeout}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Kind: 0x86, SoftContinue: true, Sleep: func(time.Duration) {}}
		if err := s.StartSession(); err != nil {
			t.Fatal(err)
		}
		if s.Active != 0 {
			t.Fatalf("Active %02X", s.Active)
		}
	})
	t.Run("hard", func(t *testing.T) {
		p := &kwptest.Mem{Reply: neg86, Timeout: ErrTimeout}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Kind: 0x86, Sleep: func(time.Duration) {}}
		err := s.StartSession()
		n := AsNegResponse(err)
		if n == nil || n.NRC != 0x33 {
			t.Fatalf("%v", err)
		}
	})
	t.Run("timeoutHard", func(t *testing.T) {
		p := &kwptest.Mem{Timeout: ErrTimeout}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Kind: 0x86, SoftContinue: true, Sleep: func(time.Duration) {}}
		if err := s.StartSession(); !errors.Is(err, ErrTimeout) {
			t.Fatalf("%v", err)
		}
	})
}

func TestReadMemoryNoEchoAdapter(t *testing.T) {
	reply := replyFrame(t, []byte{sidReadMemPos, 0x34, 0x12})
	dst := make([]byte, 2)

	q := &kwptest.Quiet{Mem: kwptest.Mem{Reply: reply, Timeout: ErrTimeout}}
	if err := (&Session{Port: q, Tgt: 0x11, Src: Tester, NoEcho: true, Sleep: func(time.Duration) {}}).
		ReadMemory(0x380100, 2, dst); err != nil {
		t.Fatalf("NoEcho read: %v", err)
	}
	if Word(dst, 0, 2) != 0x1234 {
		t.Fatalf("word %x", Word(dst, 0, 2))
	}

	q2 := &kwptest.Quiet{Mem: kwptest.Mem{Reply: reply, Timeout: ErrTimeout}}
	err := (&Session{Port: q2, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}).
		ReadMemory(0x380100, 2, dst)
	if err == nil || !strings.Contains(err.Error(), "--no-echo") {
		t.Fatalf("want echo error mentioning --no-echo, got %v", err)
	}
}

func TestWriteMemoryFrame(t *testing.T) {
	p := &recPort{Mem: kwptest.Mem{
		Reply:   replyFrame(t, []byte{sidWriteMemPos}),
		Timeout: ErrTimeout,
	}}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	data := []byte{0xAA, 0xBB, 0xCC}
	if err := s.WriteMemory(0x387B00, data); err != nil {
		t.Fatal(err)
	}
	var want [16]byte
	wn, _ := Encode(want[:], 0x11, Tester, []byte{sidWriteMemory, 0x38, 0x7B, 0x00, 3, 0xAA, 0xBB, 0xCC})
	if !bytes.Equal(p.wrote, want[:wn]) {
		t.Fatalf("wrote % X, want % X", p.wrote, want[:wn])
	}
}

func TestWriteMemoryChunks(t *testing.T) {
	ok := replyFrame(t, []byte{sidWriteMemPos})
	p := &recPort{Mem: kwptest.Mem{
		Replies: [][]byte{ok, ok},
		Timeout: ErrTimeout,
	}}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	const addr = uint32(0x387A00)
	data := make([]byte, MaxWriteMemory+3)
	if err := s.WriteMemory(addr, data); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		addr uint32
		n    int
	}{
		{addr, MaxWriteMemory},
		{addr + uint32(MaxWriteMemory), 3},
	}
	off := 0
	for i, w := range want {
		_, _, pay, err := Decode(p.wrote[off:])
		if err != nil {
			t.Fatalf("chunk %d: %v", i, err)
		}
		need, _ := frameSize(p.wrote[off:])
		off += need
		if len(pay) < 5 || pay[0] != sidWriteMemory {
			t.Fatalf("chunk %d pay % X", i, pay)
		}
		gotAddr := uint32(pay[1])<<16 | uint32(pay[2])<<8 | uint32(pay[3])
		if gotAddr != w.addr || int(pay[4]) != w.n || len(pay) != 5+w.n {
			t.Fatalf("chunk %d: addr=0x%X n=%d len=%d want 0x%X n=%d",
				i, gotAddr, pay[4], len(pay)-5, w.addr, w.n)
		}
	}
	if off != len(p.wrote) {
		t.Fatalf("trailing %d bytes", len(p.wrote)-off)
	}
}

func TestProbeHandlerNRC(t *testing.T) {
	for _, tc := range []struct {
		name string
		nrc  byte
		want error
	}{
		{"installed", 0x13, nil},
		{"missing", 0x11, ErrHandlerMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &burstPort{Mem: kwptest.Mem{
				Reply:   replyFrame(t, []byte{sidNeg, sidHandler, tc.nrc}),
				Timeout: ErrTimeout,
			}}
			s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
			err := s.ProbeHandler()
			var long bool
			for _, d := range p.tos {
				if d > p2 {
					long = true
				}
			}
			if !long {
				t.Fatalf("reply window %v", p.tos)
			}
			if tc.want == nil {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

// phasePort echoes the write, then returns the response one byte at a time.
// first is a sleep before the first response byte. rest is a sleep before each
// byte after that.
type phasePort struct {
	kwptest.Nop
	frame       []byte
	first, rest time.Duration
	echo        []byte
	eOff, rOff  int
}

func (p *phasePort) Write(b []byte) (int, error) {
	// writeGap hands the frame over one byte at a time. Keep every byte.
	p.echo = append(p.echo, b...)
	return len(b), nil
}

func (p *phasePort) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	if p.eOff < len(p.echo) {
		n := copy(b, p.echo[p.eOff:])
		p.eOff += n
		return n, nil
	}
	if p.rOff >= len(p.frame) {
		return 0, ErrTimeout
	}
	if p.rOff == 0 {
		if p.first > 0 {
			time.Sleep(p.first)
		}
	} else if p.rest > 0 {
		time.Sleep(p.rest)
	}
	b[0] = p.frame[p.rOff]
	p.rOff++
	return 1, nil
}

func TestExchangePhases(t *testing.T) {
	frame := replyFrame(t, []byte{sidHandlerPos, 0x34, 0x12})
	t.Run("turnaround", func(t *testing.T) {
		p := &phasePort{frame: frame, first: 25 * time.Millisecond}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Phases: &Phases{}, Sleep: func(time.Duration) {}}
		if err := s.HandlerRead(0x7C00, 2, make([]byte, 2)); err != nil {
			t.Fatal(err)
		}
		ph := s.Phases
		if ph.Write > 5*time.Millisecond || ph.Echo > 5*time.Millisecond || ph.Frame > 10*time.Millisecond {
			t.Fatalf("write=%s echo=%s frame=%s", ph.Write, ph.Echo, ph.Frame)
		}
		if ph.First < 20*time.Millisecond {
			t.Fatalf("first %s", ph.First)
		}
	})
	t.Run("body", func(t *testing.T) {
		p := &phasePort{frame: frame, rest: 8 * time.Millisecond}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Phases: &Phases{}, Sleep: func(time.Duration) {}}
		if err := s.HandlerRead(0x7C00, 2, make([]byte, 2)); err != nil {
			t.Fatal(err)
		}
		ph := s.Phases
		if ph.First > 5*time.Millisecond {
			t.Fatalf("first %s", ph.First)
		}
		// 5-byte frame: four bytes after the first, 8 ms each.
		if ph.Frame < 20*time.Millisecond {
			t.Fatalf("frame %s", ph.Frame)
		}
	})
	t.Run("noecho", func(t *testing.T) {
		p := &kwptest.Quiet{Mem: kwptest.Mem{Reply: frame, Timeout: ErrTimeout}}
		s := &Session{
			Port: p, Tgt: 0x11, Src: Tester, NoEcho: true,
			Phases: &Phases{}, Sleep: func(time.Duration) {},
		}
		if err := s.HandlerRead(0x7C00, 2, make([]byte, 2)); err != nil {
			t.Fatal(err)
		}
		if s.Phases.Echo > time.Millisecond {
			t.Fatalf("echo %s", s.Phases.Echo)
		}
	})
	t.Run("alloc", func(t *testing.T) {
		p := &kwptest.Mem{Reply: frame, Timeout: ErrTimeout}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Phases: &Phases{}, Sleep: func(time.Duration) {}}
		dst := make([]byte, 2)
		allocs := testing.AllocsPerRun(50, func() {
			p.Reset()
			if err := s.HandlerRead(0x7C00, 2, dst); err != nil {
				t.Fatalf("read: %v", err)
			}
		})
		if allocs != 0 {
			t.Fatalf("allocs %v", allocs)
		}
	})
}

func TestHandlerReadNoAlloc(t *testing.T) {
	p := &kwptest.Mem{Reply: replyFrame(t, []byte{sidHandlerPos, 0x34, 0x12}), Timeout: ErrTimeout}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	dst := make([]byte, 2)
	var got uint16
	allocs := testing.AllocsPerRun(50, func() {
		p.Reset()
		if err := s.HandlerRead(0x7C00, 2, dst); err != nil {
			t.Fatalf("read: %v", err)
		}
		got = Word(dst, 0, 2)
	})
	if allocs != 0 {
		t.Fatalf("allocs %v", allocs)
	}
	if got != 0x1234 {
		t.Fatalf("word %x", got)
	}
}

func TestEndReturnsTo10400(t *testing.T) {
	p := &kwptest.Mem{
		Reply:   replyFrame(t, []byte{sidStartComm + 1 + 0x40}),
		Timeout: ErrTimeout,
	}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Tight: true, Sleep: func(time.Duration) {}}
	if err := s.End(); err != nil {
		t.Fatal(err)
	}
	if s.Tight || len(p.Bauds) != 1 || p.Bauds[0] != initBaud {
		t.Fatalf("tight %v bauds %v", s.Tight, p.Bauds)
	}
}

func TestReleaseTriesBothBauds(t *testing.T) {
	c2 := replyFrame(t, []byte{sidStartComm + 1 + 0x40})
	p := &recPort{Mem: kwptest.Mem{
		Replies: [][]byte{nil, append([]byte(nil), c2...)},
		Timeout: ErrTimeout,
	}}
	var waited time.Duration
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(d time.Duration) {
		if d > waited {
			waited = d
		}
	}}
	var lines []string
	s.Log = func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}
	s.Release()
	if waited != w5 {
		t.Fatalf("settle %s", waited)
	}
	got := strings.Join(lines, "\n")
	if !strings.Contains(got, "release 0x82 at 10400") || !strings.Contains(got, "release 0x82 at 56000") {
		t.Fatalf("log %q", got)
	}
	if n := bytes.Count(p.wrote, []byte{0x82}); n != 2 {
		t.Fatalf("stops %d in % X", n, p.wrote)
	}
	if len(p.Bauds) != 3 || p.Bauds[0] != initBaud || p.Bauds[1] != 56000 || p.Bauds[2] != initBaud {
		t.Fatalf("bauds %v", p.Bauds)
	}
}

func TestReleaseSkips56000After10400(t *testing.T) {
	p := &recPort{Mem: kwptest.Mem{
		Reply:   replyFrame(t, []byte{sidStartComm + 1 + 0x40}),
		Timeout: ErrTimeout,
	}}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	s.Release()
	if n := bytes.Count(p.wrote, []byte{0x82}); n != 1 {
		t.Fatalf("stops %d in % X", n, p.wrote)
	}
	if len(p.Bauds) != 2 || p.Bauds[0] != initBaud || p.Bauds[1] != initBaud {
		t.Fatalf("bauds %v", p.Bauds)
	}
}

type fail56000 struct{ recPort }

func (p *fail56000) SetBaud(b int) error {
	p.Bauds = append(p.Bauds, b)
	if b == 56000 {
		return fmt.Errorf("unsupported")
	}
	return nil
}

func TestReleaseLogsBaudFailure(t *testing.T) {
	p := &fail56000{recPort: recPort{Mem: kwptest.Mem{Timeout: ErrTimeout}}}
	var lines []string
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}, Log: func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}}
	s.Release()
	got := strings.Join(lines, "\n")
	if !strings.Contains(got, "SetBaud 56000") {
		t.Fatalf("log %q", got)
	}
	if n := bytes.Count(p.wrote, []byte{0x82}); n != 1 {
		t.Fatalf("stops %d in % X", n, p.wrote)
	}
}

func TestStartSessionBaud(t *testing.T) {
	t.Run("accept", func(t *testing.T) {
		p := &recPort{Mem: kwptest.Mem{
			Reply:   replyFrame(t, []byte{sidStartSession + 0x40, 0x86, BaudByte56000}),
			Timeout: ErrTimeout,
		}}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
		if err := s.StartSessionBaud(0x86, BaudByte56000); err != nil {
			t.Fatal(err)
		}
		var want [16]byte
		wn, _ := Encode(want[:], 0x11, Tester, []byte{sidStartSession, 0x86, BaudByte56000})
		if !bytes.Equal(p.wrote, want[:wn]) {
			t.Fatalf("wrote % X, want % X", p.wrote, want[:wn])
		}
	})
	t.Run("refuse", func(t *testing.T) {
		p := &kwptest.Mem{
			Reply:   replyFrame(t, []byte{sidNeg, sidStartSession, 0x12}),
			Timeout: ErrTimeout,
		}
		s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
		err := s.StartSessionBaud(0x86, BaudByte56000)
		if !errors.Is(err, ErrBaudRefused) {
			t.Fatalf("got %v", err)
		}
		if len(p.Bauds) != 0 {
			t.Fatalf("bauds %v", p.Bauds)
		}
	})
}

func TestTightWriteMemoryBurst(t *testing.T) {
	ok := replyFrame(t, []byte{sidWriteMemPos})
	p := &burstPort{Mem: kwptest.Mem{Reply: ok, Timeout: ErrTimeout}}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Tight: true, Sleep: func(time.Duration) {
		t.Fatal("P4 on a tight write chunk")
	}}
	if err := s.WriteMemory(0x387A00, make([]byte, MaxWriteMemory)); err != nil {
		t.Fatal(err)
	}
	if p.writes != 1 || p.max != maxTightBurst {
		t.Fatalf("writes %d max %d", p.writes, p.max)
	}
	var long bool
	for _, d := range p.tos {
		if d > p2 {
			long = true
		}
	}
	if !long {
		t.Fatalf("reply window %v", p.tos)
	}
}

type burstPort struct {
	kwptest.Mem
	writes int
	max    int
	tos    []time.Duration
}

func (p *burstPort) Write(b []byte) (int, error) {
	p.writes++
	if len(b) > p.max {
		p.max = len(b)
	}
	return p.Mem.Write(b)
}

func (p *burstPort) SetReadTimeout(d time.Duration) error {
	p.tos = append(p.tos, d)
	return nil
}

func TestStopDrainsLateWriteAck(t *testing.T) {
	p := &kwptest.Mem{
		Stale:   []byte{0x04, 0x7D, 0x38, 0x7A, 0x00, 0x33},
		Reply:   replyFrame(t, []byte{sidStartComm + 1 + 0x40}),
		Timeout: ErrTimeout,
	}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Tight: true, Sleep: func(time.Duration) {}}
	if err := s.End(); err != nil {
		t.Fatal(err)
	}
}

func TestStopEchoMismatchStillReadsReply(t *testing.T) {
	p := &kwptest.Mem{
		CorruptEcho: true,
		Reply:       replyFrame(t, []byte{sidStartComm + 1 + 0x40}),
		Timeout:     ErrTimeout,
	}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	if err := s.StopCommunication(); err != nil {
		t.Fatal(err)
	}
}

func TestStopLateWriteAckThenReply(t *testing.T) {
	c2 := replyFrame(t, []byte{sidStartComm + 1 + 0x40})
	p := &lateFramePort{after: append([]byte{0x04, 0x7D, 0x38, 0x7A, 0x00, 0x33}, c2...)}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	if err := s.StopCommunication(); err != nil {
		t.Fatal(err)
	}
}

func TestStopWriteAckOmitsNoEcho(t *testing.T) {
	p := &lateFramePort{after: []byte{0x04, 0x7D, 0x38}}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Sleep: func(time.Duration) {}}
	err := s.StopCommunication()
	if err == nil || !strings.Contains(err.Error(), "04 7D 38") || strings.Contains(err.Error(), "--no-echo") {
		t.Fatalf("%v", err)
	}
	if p.reads < 3 {
		t.Fatalf("reply window not read (%d)", p.reads)
	}
}

// lateFramePort is idle until Write, then serves after in order.
type lateFramePort struct {
	kwptest.Nop
	after []byte
	off   int
	wrote bool
	reads int
}

func (p *lateFramePort) Write(b []byte) (int, error) {
	p.wrote = true
	return len(b), nil
}

func (p *lateFramePort) Read(b []byte) (int, error) {
	p.reads++
	if !p.wrote || p.off >= len(p.after) {
		return 0, ErrTimeout
	}
	n := copy(b, p.after[p.off:])
	p.off += n
	return n, nil
}

func TestTightWriteBurst(t *testing.T) {
	p := &recPort{Mem: kwptest.Mem{
		Reply:   replyFrame(t, []byte{sidReadMemPos, 0x00}),
		Timeout: ErrTimeout,
	}}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, Tight: true, Sleep: func(d time.Duration) {
		t.Fatalf("P4 sleep %v with Tight", d)
	}}
	if err := s.ReadMemory(0x380100, 1, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	var want [16]byte
	wn, _ := Encode(want[:], 0x11, Tester, []byte{sidReadMemory, 0x38, 0x01, 0x00, 1})
	if !bytes.Equal(p.wrote, want[:wn]) {
		t.Fatalf("wrote % X want % X", p.wrote, want[:wn])
	}
}

func TestUnlockDevelopmentMock(t *testing.T) {
	seedPay := replyFrame(t, []byte{sidSecurityAccessPos, 0x03, 0x11, 0x22, 0x33, 0x44})
	keyPay := replyFrame(t, []byte{sidSecurityAccessPos, 0x04})
	ok86 := replyFrame(t, []byte{sidStartSession + 0x40, 0x86})
	p := &recPort{Mem: kwptest.Mem{Replies: [][]byte{seedPay, keyPay, ok86}, Timeout: ErrTimeout}}
	s := &Session{Port: p, Tgt: 0x11, Src: Tester, SoftContinue: true, Kind: 0x86, Level3Add: 0xA05B, Sleep: func(time.Duration) {}}
	if err := s.UnlockDevelopment(); err != nil {
		t.Fatal(err)
	}
	if s.Active != 0x86 {
		t.Fatalf("Active %02X", s.Active)
	}
	wantKey := uint32(0x11223344) + 0xA05B
	var want [16]byte
	wn, _ := Encode(want[:], 0x11, Tester, []byte{
		sidSecurityAccess, 0x04,
		byte(wantKey >> 24), byte(wantKey >> 16), byte(wantKey >> 8), byte(wantKey),
	})
	if !bytes.Contains(p.wrote, want[:wn]) {
		t.Fatalf("key write missing in % X want % X", p.wrote, want[:wn])
	}
}

// scanPort echoes 5-byte StartCommunication frames. fail10 bad 0x10 echoes
// come first; a later 0x10 is answered when answer10 is set. Other targets mismatch.
type scanPort struct {
	kwptest.Nop
	fail10   int
	answer10 bool
	acc, rx  []byte
	tgts     []byte
}

func (p *scanPort) Write(b []byte) (int, error) {
	p.acc = append(p.acc, b...)
	for len(p.acc) >= 5 {
		f := append([]byte(nil), p.acc[:5]...)
		p.acc = p.acc[5:]
		p.tgts = append(p.tgts, f[1])
		bad := f[1] != 0x10 || p.fail10 > 0
		if f[1] == 0x10 && p.fail10 > 0 {
			p.fail10--
		}
		if bad {
			f[1] ^= 0xFF
		} else if p.answer10 {
			f = append(f, 0x81, 0xF1, 0x10, 0xC1, 0x43)
		}
		p.rx = append(p.rx, f...)
	}
	return len(b), nil
}

func (p *scanPort) Read(b []byte) (int, error) {
	if len(p.rx) == 0 {
		return 0, ErrTimeout
	}
	n := copy(b, p.rx)
	p.rx = p.rx[n:]
	return n, nil
}

func TestFastConnectLead(t *testing.T) {
	var tick int64
	now := func() time.Time { tick++; return time.Unix(0, tick*int64(time.Millisecond)) }
	for _, tc := range []struct {
		fail int
		ok   bool
		want []byte
	}{
		{2, true, []byte{0x10, 0x10, 0x10}},
		{fastInitLeadTries, false, []byte{0x10, 0x10, 0x10, 0x01, 0x11}},
	} {
		p := &scanPort{fail10: tc.fail, answer10: tc.ok}
		s := &Session{Port: p, Sleep: func(time.Duration) {}, Now: now}
		err := s.FastConnect(0x10)
		if tc.ok != (err == nil) || (tc.ok && s.Tgt != 0x10) || !bytes.Equal(p.tgts, tc.want) {
			t.Fatalf("fail %d err %v tgt %02X tgts % X", tc.fail, err, s.Tgt, p.tgts)
		}
		if err != nil && (!strings.Contains(err.Error(), "fast init 0x10") || !strings.Contains(err.Error(), "fast init 0x11")) {
			t.Fatal(err)
		}
	}
}
