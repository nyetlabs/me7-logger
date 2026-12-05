package kwp

import (
	"encoding/binary"
	"fmt"
)

const (
	sidSecurityAccess    = 0x27
	sidSecurityAccessPos = 0x67

	// Level3AddDefault is seed+add for SoftContinue images (EG/DQ flash word
	// after the VAG key table). Override with Session.Level3Add from .ecu.
	Level3AddDefault = 0xA05B
)

// SecurityAccess unlocks level 3 (request seed 0x03 / send key 0x04).
// Key is seed + Session.Level3Add (or Level3AddDefault). One wrong key
// starts a delay (NRC 0x37).
func (s *Session) SecurityAccess(level byte) error {
	if level != 0x03 {
		return fmt.Errorf("kwp: security access level 0x%02X (only 0x03 implemented)", level)
	}
	pay, err := s.saExchange(0x03, nil)
	if err != nil {
		return err
	}
	seed := pay[2:]
	if len(seed) < 4 {
		for _, b := range seed {
			if b != 0 {
				return fmt.Errorf("kwp: unexpected security seed % X", seed)
			}
		}
		return nil
	}
	add := s.Level3Add
	if add == 0 {
		add = Level3AddDefault
	}
	var key [4]byte
	binary.BigEndian.PutUint32(key[:], binary.BigEndian.Uint32(seed[:4])+add)
	s.Pace()
	_, err = s.saExchange(0x04, key[:])
	return err
}

func (s *Session) saExchange(mode byte, key []byte) ([]byte, error) {
	s.tx[0] = sidSecurityAccess
	s.tx[1] = mode
	n := 2
	if len(key) > 0 {
		copy(s.tx[2:], key)
		n += len(key)
	}
	pay, err := s.exchange(n)
	if err != nil {
		return nil, err
	}
	if len(pay) < 2 || pay[0] != sidSecurityAccessPos || pay[1] != mode {
		return nil, fmt.Errorf("kwp: security access response % X", pay)
	}
	return pay, nil
}

// UnlockDevelopment unlocks level 3 once, then retries StartDiagnosticSession 0x86.
func (s *Session) UnlockDevelopment() error {
	if err := s.SecurityAccess(0x03); err != nil {
		return err
	}
	s.Pace()
	prev := s.SoftContinue
	s.SoftContinue = false
	s.Kind = 0x86
	err := s.startSession(0x86)
	s.SoftContinue = prev
	return err
}
