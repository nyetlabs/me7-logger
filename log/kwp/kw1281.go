package kwp

import (
	"errors"
	"fmt"
	"time"
)

const (
	kw1281Addr     = 0x01
	kw1281Key1     = 0x01
	kw1281Key2     = 0x8A
	kwpKey1        = 0xEF
	kwpKey2        = 0x8F
	kwpCompAt01    = 0xFE // complement after remapped KWP at 0x01
	kw1281TitleID  = 0xF6
	kw1281TitleACK = 0x09
	kw1281TitleEOC = 0x06
	kw1281BlockEnd = 0x03

	// DefaultDoubleDelay is ME7Logger's default (12 * 100 ms = 1.2 s).
	DefaultDoubleDelay = 12

	// remapGap is the quiet after KW1281 EOC before the next 5-baud wake.
	// NefMoto waits 1500 ms (Galletto); an immediate address times out.
	remapGap = 1500 * time.Millisecond
)

// DoubleDelay returns d*100ms when d is in 1..100; otherwise the default 1.2 s.
func DoubleDelay(d int) time.Duration {
	if d < 1 || d > 100 {
		d = DefaultDoubleDelay
	}
	return time.Duration(d) * 100 * time.Millisecond
}

// StartDoubleSlow is ME7Logger SLOW-0x00: KW1281 at 0x01, idle wait, then KWP
// at 0x01 (keys EF 8F, complement FE), StartCommunication, and Session.
func (s *Session) StartDoubleSlow(delay time.Duration) error {
	s.Src = Tester
	s.Tgt = kw1281Addr
	if err := s.slowKeys(kw1281Addr, kw1281Key1, kw1281Key2, 0, "KW1281"); err != nil {
		return err
	}
	if err := s.kw1281Handoff(); err != nil {
		return err
	}
	s.sleep(delay)
	if err := s.slowKeys(kw1281Addr, kwpKey1, kwpKey2, kwpCompAt01, "KWP"); err != nil {
		return err
	}
	s.sleep(w5)
	if err := s.startComm(); err != nil {
		return Live(err)
	}
	s.sleep(p3)
	return Live(s.startSession(s.sessionKind()))
}

// slowKeys runs SlowInit and checks keywords; wantComp 0 skips the complement check.
func (s *Session) slowKeys(addr, k1, k2, wantComp byte, label string) error {
	kb1, kb2, comp, err := s.SlowInit(addr)
	if err != nil {
		return fmt.Errorf("kwp: double slow %s init: %w", label, err)
	}
	if kb1 != k1 || kb2 != k2 {
		return fmt.Errorf("kwp: double slow %s keys 0x%02X 0x%02X (want 0x%02X 0x%02X)", label, kb1, kb2, k1, k2)
	}
	if wantComp != 0 && comp != wantComp {
		return fmt.Errorf("kwp: double slow complement 0x%02X (want 0x%02X)", comp, wantComp)
	}
	return nil
}

func kw1281Keys(kb1, kb2 byte) bool {
	return kb1 == kw1281Key1 && kb2 == kw1281Key2
}

func kwpKeys(kb1, kb2 byte) bool {
	return kb1 == kwpKey1 && kb2 == kwpKey2
}

func (s *Session) kw1281Handoff() error {
	_, err := s.kw1281IdentBlocks()
	return err
}

// ReadKW1281Ident opens KW1281 at 0x01, returns ASCII F6 blocks, then ACK+EOC.
// EOC can arm SLOW-0x00. The caller runs ReleaseKW1281 before the next init.
func (s *Session) ReadKW1281Ident() ([]string, error) {
	s.Src = Tester
	s.Tgt = kw1281Addr
	if err := s.slowKeys(kw1281Addr, kw1281Key1, kw1281Key2, 0, "KW1281"); err != nil {
		return nil, err
	}
	return s.kw1281IdentBlocks()
}

// ReleaseKW1281 returns the ECU to resting 5-baud after a KW1281 end-of-communication.
// remapGap passes before the 0x01 wake. KWP keys spend the remap arm: StartCommunication,
// then stop. KW1281 keys mean that wake opened a block session. The handoff may arm the
// remap, so one more wake spends it. A second KW1281 gets one handoff and no further
// wake. SettleGap is slept here.
func (s *Session) ReleaseKW1281() error {
	s.sleep(remapGap)
	kb1, kb2, _, err := s.SlowInit(kw1281Addr)
	if err != nil {
		return s.settled(err)
	}
	return s.releaseAfterWake(kb1, kb2)
}

// releaseAfterWake finishes a SlowInit that already returned. KW1281 keys start at
// the handoff; the keyword exchange is not repeated.
func (s *Session) releaseAfterWake(kb1, kb2 byte) error {
	if kwpKeys(kb1, kb2) {
		return s.settled(s.finishRemapWake())
	}
	if kw1281Keys(kb1, kb2) {
		if err := s.kw1281Handoff(); err != nil {
			return s.settled(err)
		}
		s.sleep(remapGap)
		var err error
		kb1, kb2, _, err = s.SlowInit(kw1281Addr)
		if err != nil {
			return s.settled(err)
		}
		if kwpKeys(kb1, kb2) {
			return s.settled(s.finishRemapWake())
		}
		if kw1281Keys(kb1, kb2) {
			return s.settled(s.kw1281Handoff())
		}
	}
	return s.settled(fmt.Errorf("kwp: release keys 0x%02X 0x%02X", kb1, kb2))
}

func (s *Session) finishRemapWake() error {
	s.Src = Tester
	s.Tgt = kw1281Addr
	s.sleep(w5)
	if err := s.startComm(); err != nil {
		return err
	}
	s.Pace()
	return s.StopCommunication()
}

func (s *Session) settled(err error) error {
	s.sleep(SettleGap)
	s.Tgt = 0
	s.Active = 0
	return err
}

func (s *Session) kw1281IdentBlocks() ([]string, error) {
	// M set_kwp71_bits: four F6 blocks (SGIDB1..3 + coding). b0 is set only
	// while preparing the fourth. Each F6 needs a tester ACK (0x09) before the
	// next; ACK of the fourth (b0 set, nmot==0) sets b1; EOC (0x06) with b1
	// sets b2 for SLOW-0x00 remap.
	var lines []string
	var lastAckCtr byte
	gotF6 := false
	ecuEnd := false
	var ecuCtr byte
	for {
		ctr, title, data, err := s.kw1281ReadBlock()
		if err != nil {
			if gotF6 && errors.Is(err, ErrTimeout) {
				break
			}
			return nil, fmt.Errorf("kwp: KW1281 ident: %w", err)
		}
		if title != kw1281TitleID {
			ecuEnd = true
			ecuCtr = ctr
			break
		}
		gotF6 = true
		if n := len(data); n > 0 {
			for n > 0 && (data[n-1] == 0 || data[n-1] == ' ') {
				n--
			}
			if n > 0 {
				lines = append(lines, string(data[:n]))
			}
		}
		lastAckCtr = ctr + 1
		if err := s.kw1281SendBlock(lastAckCtr, kw1281TitleACK); err != nil {
			return nil, fmt.Errorf("kwp: KW1281 ACK: %w", err)
		}
	}
	if !gotF6 {
		return nil, fmt.Errorf("kwp: KW1281 ident: no blocks")
	}
	if !ecuEnd {
		// After the fourth ACK the ECU may still send title 0x09; use it for EOC.
		ctr, title, _, err := s.kw1281ReadBlock()
		if err == nil {
			ecuEnd = true
			ecuCtr = ctr
			_ = title
		}
	}
	eocCtr := lastAckCtr + 1
	if ecuEnd {
		eocCtr = ecuCtr + 1
	}
	if err := s.kw1281SendBlock(eocCtr, kw1281TitleEOC); err != nil {
		return nil, fmt.Errorf("kwp: KW1281 EOC: %w", err)
	}
	return lines, nil
}

func (s *Session) kw1281In() (byte, error) {
	b, err := s.readByte(w1)
	if err != nil {
		return 0, err
	}
	return b, s.writeWithEcho([]byte{^b})
}

func (s *Session) kw1281Out(b byte) error {
	if err := s.writeWithEcho([]byte{b}); err != nil {
		return err
	}
	ack, err := s.readByte(w1)
	if err != nil {
		return err
	}
	if ack != ^b {
		return fmt.Errorf("KW1281 ack 0x%02X for 0x%02X", ack, b)
	}
	return nil
}

// kw1281OutEnd writes the block-end byte without expecting a complement.
func (s *Session) kw1281OutEnd(b byte) error {
	return s.writeWithEcho([]byte{b})
}

// kw1281ReadBlock reads one KW1281 block. Length counts counter, title, data,
// and the trailing 0x03 end byte (not a checksum). Complement ACKs are sent for
// every byte except the end.
func (s *Session) kw1281ReadBlock() (counter, title byte, data []byte, err error) {
	ln, err := s.kw1281In()
	if err != nil {
		return 0, 0, nil, err
	}
	if ln < 3 {
		return 0, 0, nil, fmt.Errorf("KW1281 block length %d", ln)
	}
	if counter, err = s.kw1281In(); err != nil {
		return 0, 0, nil, err
	}
	if title, err = s.kw1281In(); err != nil {
		return 0, 0, nil, err
	}
	n := int(ln) - 3
	if n > 0 {
		data = make([]byte, n)
		for i := 0; i < n; i++ {
			if data[i], err = s.kw1281In(); err != nil {
				return 0, 0, nil, err
			}
		}
	}
	end, err := s.readByte(w1)
	if err != nil {
		return 0, 0, nil, err
	}
	if end != kw1281BlockEnd {
		return 0, 0, nil, fmt.Errorf("KW1281 block end 0x%02X", end)
	}
	return counter, title, data, nil
}

// kw1281SendBlock sends a no-data KW1281 block (ACK or EOC). Length is 3
// (counter + title + end); the end byte is 0x03 with no complement expected.
func (s *Session) kw1281SendBlock(counter, title byte) error {
	const n = 3
	if err := s.kw1281Out(n); err != nil {
		return err
	}
	if err := s.kw1281Out(counter); err != nil {
		return err
	}
	if err := s.kw1281Out(title); err != nil {
		return err
	}
	return s.kw1281OutEnd(kw1281BlockEnd)
}
