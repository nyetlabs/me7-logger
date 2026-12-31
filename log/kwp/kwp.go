// Package kwp is a clean-room ISO 14230 / KWP2000 client for stock services
// plus the ME7 RAM-handler path (0x3D / 0xBE). SecurityAccess (0x27) unlocks
// SoftContinue layouts so development session 0x86 can stick; programming
// download is still out of scope. A caller can opt into a development session
// via Session.Kind when stock 0x81 rejects ReadMemoryByAddress.
package kwp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

const (
	// Tester is the tester source address.
	Tester = 0xF1

	sidStartComm    = 0x81
	sidStartSession = 0x10
	// SessionDefault is the stock diagnostic session, used unless Session.Kind
	// overrides it. Programming (0x85) and development (0x86) are not
	// requested by default.
	SessionDefault  = 0x81
	sidReadMemory   = 0x23
	sidReadMemPos   = 0x63
	sidWriteMemory  = 0x3D
	sidWriteMemPos  = 0x7D
	sidHandler      = 0xBE
	sidHandlerPos   = 0xFE
	sidDefineLocal  = 0x2C
	sidReadLocal    = 0x21
	sidReadIdent    = 0x1A
	sidReadIdentPos = 0x5A
	sidNeg          = 0x7F

	// DefineByAddress is ISO 14230-3 definitionMode for a memory address.
	DefineByAddress = 0x02

	// MaxWriteMemory is the max data bytes in one 0x3D request (ME7Logger
	// uses 0x80; larger Tight bursts overrun FTDI RX while echo is pending).
	MaxWriteMemory = 0x80
	// maxTightBurst is one MaxWriteMemory 0x3D frame (136 bytes). A check
	// against the 128-byte data cap sent that chunk a byte at a time.
	maxTightBurst = 2 + 5 + MaxWriteMemory + 1
	// MaxHandlerData is the max data bytes in one 0xBE response.
	MaxHandlerData = 254

	// BaudByte56000 is the ISO 14230 baud parameter for 56000.
	BaudByte56000 = 0x63

	p2 = 150 * time.Millisecond
	// NefMoto raises P2 to 1s after send for long replies (e.g. 0x1A).
	p2Long = time.Second
	p3     = 55 * time.Millisecond
	p4     = 5 * time.Millisecond
	// NefMoto P4TesterInterByteTimeMinMsWhenConnecting — required after fast wake.
	p4Connect = 17 * time.Millisecond
	w1        = 450 * time.Millisecond
	w4        = 25 * time.Millisecond
	w5        = 300 * time.Millisecond
	bitTime   = 200 * time.Millisecond

	initBaud = 10400

	// SettleGap is the quiet after stop communication, before the next 5-baud init.
	SettleGap = 5 * time.Second
)

// ErrTimeout is a read that produced no byte inside the KWP window.
var ErrTimeout = errors.New("kwp: timeout")

// ErrBaudRefused means StartSessionBaud got a negative response.
var ErrBaudRefused = errors.New("kwp: baud switch refused")

// ErrHandlerMissing means ProbeHandler saw SNS (7F BE 11).
var ErrHandlerMissing = errors.New("kwp: handler not installed")

// ErrLive marks a failure after the diagnostic session was opened.
// A 5-baud or keyword timeout does not set it.
var ErrLive = errors.New("kwp: session left open")

type liveError struct{ err error }

func (e liveError) Error() string        { return e.err.Error() }
func (e liveError) Unwrap() error        { return e.err }
func (e liveError) Is(target error) bool { return target == ErrLive }

// Live marks err with ErrLive. The error text stays err's text. A nil err stays nil.
func Live(err error) error {
	if err == nil {
		return nil
	}
	return liveError{err}
}

// errEchoMismatch is the echo-compare failure. The text keeps the sent and read bytes.
var errEchoMismatch = errors.New("kwp: echo mismatch")

// NegResponseError is a KWP negative response (7F SID NRC).
type NegResponseError struct {
	SID byte
	NRC byte
}

func (e *NegResponseError) Error() string {
	return fmt.Sprintf("kwp: negative response to 0x%02X code 0x%02X", e.SID, e.NRC)
}

// AsNegResponse returns the NegResponseError if err wraps one.
func AsNegResponse(err error) *NegResponseError {
	var n *NegResponseError
	if errors.As(err, &n) {
		return n
	}
	return nil
}

// Port is the OS serial line. Break holds space for the duration, then returns
// the line to mark. Implementations must not be required for tests.
type Port interface {
	SetBaud(int) error
	Break(time.Duration) error
	SetDTR(bool) error
	SetRTS(bool) error
	SetReadTimeout(time.Duration) error
	Write([]byte) (int, error)
	Read([]byte) (int, error)
	Close() error
}

// Session is one K-line conversation. Buffers are reused so the read loop does
// not allocate.
type Session struct {
	Port Port
	Tgt  byte
	Src  byte
	// Kind overrides SessionDefault for StartSession and StartSlow when
	// nonzero. Some ECUs reject ReadMemoryByAddress under stock 0x81 and only
	// allow it under development 0x86; set Kind from .ecu Session or --session.
	Kind byte
	// SoftContinue: on SID 0x10 NRC, retry 0x81 then proceed with Active=0.
	SoftContinue bool
	// Level3Add is seed+add for SecurityAccess level 0x03 (0 = Level3AddDefault).
	Level3Add uint32
	// Active is the diagnostic session kind that returned 50 XX; 0 if none.
	Active byte
	// NoEcho skips TX echo verify (adapters that do not loop bytes back).
	// FirmwareWake cables skip echo even when this is false.
	NoEcho bool
	// Tight skips inter-byte P4 spacing (after a successful high-baud switch).
	Tight bool
	// Phases, when set, records the split of each exchange. Nil in the sample loop.
	Phases *Phases
	// Log, when set, reports a recovery step. Nil stays quiet.
	Log func(string, ...any)
	tx  [280]byte
	rx  [280]byte
	// Sleep replaces time.Sleep. Tests pass a no-op.
	Sleep func(time.Duration)
	// Now replaces time.Now for the read deadline.
	Now func() time.Time
}

func (s *Session) sessionKind() byte {
	if s.Kind != 0 {
		return s.Kind
	}
	return SessionDefault
}

func (s *Session) sleep(d time.Duration) {
	if d <= 0 {
		return
	}
	if s.Sleep != nil {
		s.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (s *Session) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Phases is one exchange, from the write through the last response byte.
// Write ends when the port accepts the frame. Echo ends when the half-duplex
// echo matches, and is near zero with NoEcho. First ends at the first response
// byte. Frame is the rest of the response. A nil Session.Phases skips this.
type Phases struct {
	Write, Echo, First, Frame time.Duration
	at                        time.Time
	on, saw                   bool
}

func (s *Session) armPhases() {
	if s.Phases == nil {
		return
	}
	*s.Phases = Phases{at: s.now(), on: true}
}

func (s *Session) disarmPhases() {
	if s.Phases == nil {
		return
	}
	s.Phases.on = false
}

const (
	phaseWrite = iota
	phaseEcho
	phaseFirst
	phaseFrame
)

func (s *Session) stamp(which int) {
	if s.Phases == nil || !s.Phases.on {
		return
	}
	if which == phaseFirst && s.Phases.saw {
		return
	}
	now := s.now()
	d := now.Sub(s.Phases.at)
	s.Phases.at = now
	switch which {
	case phaseWrite:
		s.Phases.Write = d
	case phaseEcho:
		s.Phases.Echo = d
	case phaseFirst:
		s.Phases.saw = true
		s.Phases.First = d
	case phaseFrame:
		s.Phases.Frame = d
	}
}

// SendSlowAddress bit-bangs a 5-baud address as 8N1 with bit 7 clear.
func SendSlowAddress(p Port, addr byte, sleep func(time.Duration)) error {
	if sleep == nil {
		sleep = time.Sleep
	}
	addr &^= 0x80
	if err := p.Break(bitTime); err != nil {
		return err
	}
	for i := 0; i < 8; i++ {
		if addr&(1<<uint(i)) != 0 {
			sleep(bitTime)
			continue
		}
		if err := p.Break(bitTime); err != nil {
			return err
		}
	}
	sleep(bitTime)
	return nil
}

// SlowInit performs 5-baud init and the keyword exchange at 10400 baud.
// The address complement is returned. 0xEE means the session came in on 0x11.
func (s *Session) SlowInit(addr byte) (byte, byte, byte, error) {
	if fw, ok := s.Port.(FirmwareWake); ok {
		return s.slowInitFirmware(addr, fw)
	}
	if err := SendSlowAddress(s.Port, addr, s.sleep); err != nil {
		return 0, 0, 0, err
	}
	// Reconfigure UART after Break bit-bang; no-op when already at initBaud.
	if err := s.Port.SetBaud(initBaud); err != nil {
		return 0, 0, 0, err
	}
	s.drainAddressEcho()
	sync, err := s.readByte(w1)
	if err != nil {
		return 0, 0, 0, err
	}
	if sync != 0x55 {
		return 0, 0, 0, fmt.Errorf("kwp: sync 0x%02X", sync)
	}
	kb1, err := s.readByte(20 * time.Millisecond)
	if err != nil {
		return 0, 0, 0, err
	}
	kb2, err := s.readByte(20 * time.Millisecond)
	if err != nil {
		return 0, 0, 0, err
	}
	s.sleep(w4)
	inv := ^kb2
	if err := s.writeWithEcho([]byte{inv}); err != nil {
		return 0, 0, 0, err
	}
	// KW1281: first block length follows ~KB2 (no address complement).
	if kb1 == kw1281Key1 && kb2 == kw1281Key2 {
		return kb1, kb2, 0, nil
	}
	comp, err := s.readByte(100 * time.Millisecond)
	if err != nil {
		return 0, 0, 0, err
	}
	return kb1, kb2, comp, nil
}

// slowInitFirmware uses the cable five-baud. The firmware already sent ~KB2
// and read ~address, so the host does not drain RX (KW1281 greeting may follow).
func (s *Session) slowInitFirmware(addr byte, fw FirmwareWake) (byte, byte, byte, error) {
	if err := s.Port.SetBaud(initBaud); err != nil {
		return 0, 0, 0, err
	}
	kb1, kb2, err := fw.FiveBaud(addr)
	if err != nil {
		return 0, 0, 0, err
	}
	if kb1 == kw1281Key1 && kb2 == kw1281Key2 {
		return kb1, kb2, 0, nil
	}
	return kb1, kb2, ^addr, nil
}

// Fast idle gap matches NefMoto Connect_FastInit_FTDI_UsingBreak (VW 2.6 s).
const fastInitIdle = 2600 * time.Millisecond

const fastInitLeadTries = 3 // lead target wakes before the rest of the scan

// FastInitTargets is the physical-address scan order NefMoto uses on ME7.
var FastInitTargets = []byte{0x10, 0x01, 0x11}

// FastInit sends a 25 ms / 25 ms wake and physically addressed StartCommunication
// to target (after the NefMoto 2.6 s idle). Prefer FastConnect to scan 0x10/0x01/0x11.
func (s *Session) FastInit(target byte) error {
	s.sleep(fastInitIdle)
	return s.fastInit(target, true)
}

// FastConnect scans FastInitTargets (NefMoto order). The lead target is tried
// fastInitLeadTries times first; preferred follows, and every failure is kept.
func (s *Session) FastConnect(preferred byte) error {
	order := []byte{0x10}
	seen := map[byte]bool{0x10: true}
	if preferred != 0 && !seen[preferred] {
		order = append(order, preferred)
		seen[preferred] = true
	}
	for _, t := range FastInitTargets {
		if !seen[t] {
			order = append(order, t)
			seen[t] = true
		}
	}
	for n := 1; n < fastInitLeadTries; n++ {
		order = append([]byte{order[0]}, order...)
	}
	var errs []error
	for _, t := range order {
		s.sleep(fastInitIdle)
		if err := s.fastInit(t, true); err != nil {
			errs = append(errs, fmt.Errorf("fast init 0x%02X: %w", t, err))
			continue
		}
		return nil
	}
	return errors.Join(errs...)
}

func (s *Session) fastInit(target byte, again bool) error {
	s.Src = Tester
	s.Tgt = target
	if err := s.Port.SetBaud(initBaud); err != nil {
		return err
	}
	s.drainAddressEcho()
	s.tx[0] = sidStartComm
	fn, err := EncodePhysical(s.rx[:], target, Tester, s.tx[:1])
	if err != nil {
		return err
	}
	copy(s.tx[:fn], s.rx[:fn])
	send := true
	if fw, ok := s.Port.(FirmwareWake); ok {
		reply, err := fw.FastWake(s.tx[:fn])
		if err != nil {
			return err
		}
		send = len(reply) == 0
	} else {
		const pulse = 25 * time.Millisecond
		if err := s.Port.Break(pulse); err != nil {
			return err
		}
		s.spin(pulse)
	}
	if send {
		if err := s.writeGap(s.tx[:fn], p4Connect, true); err != nil {
			return err
		}
	}
	if err := s.verifyEcho(s.tx[:fn], 1); err != nil {
		return err
	}
	rn, err := s.readFrame(1000 * time.Millisecond)
	if err != nil {
		return err
	}
	_, _, pay, err := Decode(s.rx[:rn])
	if err != nil {
		return err
	}
	// 7F 81 11: a session is already open. One 0x82, then a single retry.
	if again && len(pay) >= 3 && pay[0] == sidNeg && pay[1] == sidStartComm && pay[2] == 0x11 {
		if s.stopFor(w5) == nil {
			s.sleep(p3)
			return s.fastInit(target, false)
		}
	}
	if len(pay) < 1 || pay[0] != sidStartComm+0x40 {
		return fmt.Errorf("kwp: start communication response % X", pay)
	}
	return nil
}

func (s *Session) spin(d time.Duration) {
	t0 := s.now()
	for s.now().Sub(t0) < d {
	}
}

// StartSlow finishes a slow init with StartCommunication and the default session.
func (s *Session) StartSlow(addr byte) (comp byte, err error) {
	s.Src = Tester
	s.Tgt = addr &^ 0x80
	_, _, comp, err = s.SlowInit(addr)
	if err != nil {
		return 0, err
	}
	s.sleep(w5)
	if err := s.startComm(); err != nil {
		if n := AsNegResponse(err); n == nil || n.SID != sidStartComm || n.NRC != 0x11 {
			return comp, Live(err)
		}
	}
	s.sleep(p3)
	return comp, Live(s.StartSession())
}

// StopCommunication leaves the diagnostic session (SID 0x82, the pair of
// startComm's 0x81). The port baud is unchanged. The reply window is long:
// a 50 ms P2 expires while the ECU is still reloading 10400, and closing
// then leaves the ASC at 56000.
func (s *Session) StopCommunication() error {
	return s.stopFor(p2Long)
}

func (s *Session) stopFor(window time.Duration) error {
	s.drainAddressEcho()
	s.tx[0] = sidStartComm + 1
	fn, err := Encode(s.rx[:], s.Tgt, s.Src, s.tx[:1])
	if err != nil {
		return err
	}
	copy(s.tx[:fn], s.rx[:fn])
	s.armPhases()
	defer s.disarmPhases()
	if err = s.writeSpaced(s.tx[:fn]); err != nil {
		return err
	}
	s.stamp(phaseWrite)
	echoErr := s.verifyEcho(s.tx[:fn], 0)
	if echoErr == nil {
		s.stamp(phaseEcho)
	} else if errors.Is(echoErr, errEchoMismatch) && writeAck(s.rx[:fn]) && s.discardFrameRest(s.rx[:fn], window) != nil {
		return echoErr
	}
	rn, err := s.readFrame(window)
	var pay []byte
	if err == nil {
		_, _, pay, err = Decode(s.rx[:rn])
	}
	if err == nil && len(pay) >= 1 && pay[0] == sidStartComm+1+0x40 {
		return nil
	}
	if echoErr != nil {
		return echoErr
	}
	if err != nil {
		return err
	}
	if len(pay) >= 3 && pay[0] == sidNeg {
		return &NegResponseError{SID: pay[1], NRC: pay[2]}
	}
	return fmt.Errorf("kwp: stop communication response % X", pay)
}

// discardFrameRest reads the unread tail of a frame whose prefix is already in hand.
func (s *Session) discardFrameRest(prefix []byte, window time.Duration) error {
	need, ok := frameSize(prefix)
	if !ok || need <= len(prefix) {
		return nil
	}
	var buf [280]byte
	rest, deadline := need-len(prefix), s.now().Add(window)
	for got := 0; got < rest; {
		left := deadline.Sub(s.now())
		if left <= 0 {
			return ErrTimeout
		}
		if err := s.Port.SetReadTimeout(left); err != nil {
			return err
		}
		n, err := s.Port.Read(buf[got:rest])
		got += n
		if n == 0 && err != nil && !errors.Is(err, ErrTimeout) {
			return err
		}
	}
	return nil
}

// End is StopCommunication, then the host baud back to 10400 when this
// session raised it. The short wait is for the ECU to finish that drop
// before the caller closes the port.
func (s *Session) End() error {
	s.Pace()
	err := s.StopCommunication()
	if !s.Tight {
		return err
	}
	s.sleep(w5)
	if berr := s.Port.SetBaud(initBaud); berr != nil && err == nil {
		err = berr
	}
	s.Tight = false
	return err
}

// Release sends 0x82 at 10400, and at 56000 only when 10400 did not answer.
// A session left open ignores 5-baud; one left at 56000 never answers it.
// The caller's retry follows immediately. A long quiet gap does not make
// the next 5-baud succeed.
func (s *Session) Release() {
	ack := s.releaseAt(initBaud)
	if !ack {
		ack = s.releaseAt(56000)
	}
	if err := s.Port.SetBaud(initBaud); err != nil {
		s.log("release SetBaud %d: %v", initBaud, err)
	}
	s.Tight = false
	if ack {
		s.log("release: ECU answered")
	} else {
		s.log("release: no answer")
	}
	s.sleep(w5)
}

func (s *Session) releaseAt(baud int) bool {
	if err := s.Port.SetBaud(baud); err != nil {
		s.log("release SetBaud %d: %v", baud, err)
		return false
	}
	s.log("release 0x82 at %d", baud)
	if err := s.stopFor(p2Long); err != nil {
		s.log("release 0x82 at %d: %v", baud, err)
		return false
	}
	s.log("release 0x82 at %d: ok", baud)
	return true
}

func (s *Session) log(format string, args ...any) {
	if s.Log != nil {
		s.Log(format, args...)
	}
}

func (s *Session) startComm() error {
	s.tx[0] = sidStartComm
	pay, err := s.exchange(1)
	if err != nil {
		return err
	}
	if len(pay) < 1 || pay[0] != sidStartComm+0x40 {
		return fmt.Errorf("kwp: start communication response % X", pay)
	}
	return nil
}

// StartSession requests SessionDefault, or Session.Kind when set.
// With SoftContinue, SID 0x10 NRCs retry 0x81 then succeed with Active=0.
func (s *Session) StartSession() error {
	return s.startSessionSoft(s.sessionKind())
}

// Pace waits the minimum gap between a response and the next request.
func (s *Session) Pace() { s.sleep(p3) }

func (s *Session) startSessionSoft(kind byte) error {
	err := s.startSession(kind)
	if err == nil || !s.SoftContinue {
		return err
	}
	if n := AsNegResponse(err); n == nil || n.SID != sidStartSession {
		return err
	}
	if kind != SessionDefault {
		s.Pace()
		err2 := s.startSession(SessionDefault)
		if err2 == nil {
			return nil
		}
		if n := AsNegResponse(err2); n == nil || n.SID != sidStartSession {
			return err2
		}
	}
	s.Active = 0
	return nil
}

func (s *Session) startSession(kind byte) error {
	s.tx[0] = sidStartSession
	s.tx[1] = kind
	pay, err := s.exchange(2)
	if err != nil {
		return err
	}
	if len(pay) < 1 || pay[0] != sidStartSession+0x40 {
		return fmt.Errorf("kwp: start session response")
	}
	s.Active = kind
	return nil
}

// StartSessionBaud requests diagnostic session kind with an ISO 14230 baud byte.
// On a negative response it returns ErrBaudRefused; the port baud is unchanged.
func (s *Session) StartSessionBaud(kind, baudByte byte) error {
	s.tx[0] = sidStartSession
	s.tx[1] = kind
	s.tx[2] = baudByte
	pay, err := s.exchangeRaw(3)
	if err != nil {
		return err
	}
	if len(pay) >= 3 && pay[0] == sidNeg {
		return ErrBaudRefused
	}
	if len(pay) < 1 || pay[0] != sidStartSession+0x40 {
		return fmt.Errorf("kwp: start session baud response")
	}
	return nil
}

// ReadMemory reads n bytes at addr into dst. dst's length must be at least n.
// The success path does not allocate.
func (s *Session) ReadMemory(addr uint32, n int, dst []byte) error {
	if n <= 0 || n > 254 {
		return fmt.Errorf("kwp: read length %d", n)
	}
	if len(dst) < n {
		return fmt.Errorf("kwp: dst short")
	}
	s.tx[0] = sidReadMemory
	putAddr(s.tx[1:], addr)
	s.tx[4] = byte(n)
	pay, err := s.exchange(5)
	if err != nil {
		return err
	}
	if len(pay) < 1+n || pay[0] != sidReadMemPos {
		return fmt.Errorf("kwp: read memory response")
	}
	copy(dst[:n], pay[1:1+n])
	return nil
}

// WriteMemory writes data at addr with 0x3D. Chunks longer writes at MaxWriteMemory.
func (s *Session) WriteMemory(addr uint32, data []byte) error {
	for len(data) > 0 {
		n := len(data)
		if n > MaxWriteMemory {
			n = MaxWriteMemory
		}
		s.tx[0] = sidWriteMemory
		putAddr(s.tx[1:], addr)
		s.tx[4] = byte(n)
		copy(s.tx[5:5+n], data[:n])
		pay, err := s.exchangeWindow(5+n, p2Long)
		if err != nil {
			return err
		}
		if len(pay) < 1 || pay[0] != sidWriteMemPos {
			return fmt.Errorf("kwp: write memory response")
		}
		addr += uint32(n)
		data = data[n:]
		if len(data) > 0 {
			s.Pace()
		}
	}
	return nil
}

func putAddr(dst []byte, addr uint32) {
	dst[0] = byte(addr >> 16)
	dst[1] = byte(addr >> 8)
	dst[2] = byte(addr)
}

// ProbeHandler sends empty 0xBE. 7F BE 13 means the handler ran; 7F BE 11 means SNS.
// The window is p2Long: 50 ms expires while the first reply after the swing is still arriving.
func (s *Session) ProbeHandler() error {
	s.tx[0] = sidHandler
	pay, err := s.exchangeRawWindow(1, p2Long)
	if err != nil {
		return err
	}
	if len(pay) >= 3 && pay[0] == sidNeg && pay[1] == sidHandler {
		switch pay[2] {
		case 0x13:
			return nil
		case 0x11:
			return ErrHandlerMissing
		}
	}
	return fmt.Errorf("kwp: handler probe response % X", pay)
}

// HandlerRead samples via 0xBE with a big-endian near pointer into segment 0x38.
// n is the expected data byte count. The success path does not allocate.
// The receive window is p2Long: a 50 ms P2 expires while a long reply is
// still arriving (wire time plus the FTDI latency timer).
func (s *Session) HandlerRead(near uint16, n int, dst []byte) error {
	if n <= 0 || n > MaxHandlerData {
		return fmt.Errorf("kwp: handler read length %d", n)
	}
	if len(dst) < n {
		return fmt.Errorf("kwp: dst short")
	}
	s.tx[0] = sidHandler
	s.tx[1] = byte(near >> 8)
	s.tx[2] = byte(near)
	pay, err := s.exchangeWindow(3, p2Long)
	if err != nil {
		return err
	}
	if len(pay) < 1+n || pay[0] != sidHandlerPos {
		return fmt.Errorf("kwp: handler read response")
	}
	copy(dst[:n], pay[1:1+n])
	return nil
}

// DefineByMemoryAddress builds a 0x2C defineByMemoryAddress payload into dst.
// The logger samples with ReadMemory. This frame is the other stock service.
func DefineByMemoryAddress(dst []byte, lid byte, addr uint32, n int) int {
	dst[0] = sidDefineLocal
	dst[1] = DefineByAddress
	dst[2] = lid
	dst[3] = byte(addr >> 16)
	dst[4] = byte(addr >> 8)
	dst[5] = byte(addr)
	dst[6] = byte(n)
	return 7
}

// ReadLocal builds a readDataByLocalIdentifier payload.
func ReadLocal(dst []byte, lid byte) int {
	dst[0] = sidReadLocal
	dst[1] = lid
	return 2
}

// ReadECUIdentification is KWP 0x1A. Data is the bytes after the echoed option.
func (s *Session) ReadECUIdentification(option byte) ([]byte, error) {
	s.tx[0] = sidReadIdent
	s.tx[1] = option
	pay, err := s.exchangeWindow(2, p2Long)
	if err != nil {
		return nil, err
	}
	if len(pay) < 2 || pay[0] != sidReadIdentPos {
		return nil, fmt.Errorf("kwp: read ECU identification response % X", pay)
	}
	if pay[1] == option {
		return pay[2:], nil
	}
	return pay[1:], nil
}

// exchange sends payload bytes already in s.tx[:n] and returns the response
// payload as a subslice of s.rx. The subslice is valid until the next exchange.
func (s *Session) exchange(n int) ([]byte, error) {
	return s.exchangeWindow(n, p2)
}

func (s *Session) exchangeWindow(n int, window time.Duration) ([]byte, error) {
	pay, err := s.exchangeRawWindow(n, window)
	if err != nil {
		return nil, err
	}
	if len(pay) >= 3 && pay[0] == sidNeg {
		return nil, &NegResponseError{SID: pay[1], NRC: pay[2]}
	}
	return pay, nil
}

// exchangeRaw is exchange without turning a negative response into an error.
func (s *Session) exchangeRaw(n int) ([]byte, error) {
	return s.exchangeRawWindow(n, p2)
}

// exchangeRawWindow is exchangeRaw with a custom P2 receive window.
func (s *Session) exchangeRawWindow(n int, window time.Duration) ([]byte, error) {
	fn, err := Encode(s.rx[:], s.Tgt, s.Src, s.tx[:n])
	if err != nil {
		return nil, err
	}
	copy(s.tx[:fn], s.rx[:fn])
	s.armPhases()
	defer s.disarmPhases()
	if err := s.writeWithEcho(s.tx[:fn]); err != nil {
		return nil, err
	}
	rn, err := s.readFrame(window)
	if err != nil {
		return nil, err
	}
	_, _, pay, err := Decode(s.rx[:rn])
	return pay, err
}

func (s *Session) writeWithEcho(frame []byte) error {
	return s.writeWithEchoSkip(frame, 0)
}

// writeWithEchoSkip writes frame and verifies the half-duplex echo, discarding
// up to skip leading RX bytes first (FTDI wake edge noise).
func (s *Session) writeWithEchoSkip(frame []byte, skip int) error {
	if err := s.writeSpaced(frame); err != nil {
		return err
	}
	s.stamp(phaseWrite)
	if err := s.verifyEcho(frame, skip); err != nil {
		return err
	}
	s.stamp(phaseEcho)
	return nil
}

// verifyEcho reads the half-duplex echo of frame into s.rx (free here) and
// checks it matches. No-op when NoEcho is set or the cable is FirmwareWake.
// skip discards that many leading RX bytes before the echo (NefMoto
// fast-init precedingBytesToIgnore).
func (s *Session) verifyEcho(sent []byte, skip int) error {
	if s.NoEcho {
		return nil
	}
	if _, ok := s.Port.(FirmwareWake); ok {
		return nil
	}
	n := len(sent)
	deadline := s.now().Add(p2)
	got := 0
	for got < n {
		left := deadline.Sub(s.now())
		if err := s.Port.SetReadTimeout(left); err != nil {
			return err
		}
		rn, err := s.Port.Read(s.rx[got:n])
		got += rn
		if rn == 0 {
			if err != nil && !errors.Is(err, ErrTimeout) {
				return err
			}
			if !s.now().Before(deadline) {
				return fmt.Errorf("%w waiting for echo of %d byte(s), got %d; if the adapter does not echo, disable echo handling (--no-echo)", ErrTimeout, n, got)
			}
			continue
		}
		// Discard up to skip leading noise bytes that are not the frame start.
		for skip > 0 && got > 0 && s.rx[0] != sent[0] {
			copy(s.rx[:got-1], s.rx[1:got])
			got--
			skip--
		}
	}
	if !bytes.Equal(s.rx[:n], sent) {
		hint := ""
		if !writeAck(s.rx[:n]) {
			hint = "; if the adapter does not echo, disable echo handling (--no-echo)"
		}
		return fmt.Errorf("%w, sent % X, read back % X%s", errEchoMismatch, sent, s.rx[:n], hint)
	}
	return nil
}

// writeAck is a late 0x3D positive response (04 7D ...) where the echo should be.
func writeAck(b []byte) bool {
	return len(b) >= 2 && b[0] > 0 && b[0] < 0x40 && b[1] == sidWriteMemPos
}

func (s *Session) writeSpaced(frame []byte) error {
	// One chunk fits the echo FIFO. A longer Tight write stays on P4.
	if s.Tight && len(frame) <= maxTightBurst {
		_, err := s.Port.Write(frame)
		return err
	}
	return s.writeGap(frame, p4, false)
}

// writeGap writes frame one byte at a time with gap between bytes (sleep or spin).
func (s *Session) writeGap(frame []byte, gap time.Duration, spin bool) error {
	if len(frame) == 0 {
		return nil
	}
	if _, err := s.Port.Write(frame[:1]); err != nil {
		return err
	}
	for i := 1; i < len(frame); i++ {
		if spin {
			s.spin(gap)
		} else {
			s.sleep(gap)
		}
		if _, err := s.Port.Write(frame[i : i+1]); err != nil {
			return err
		}
	}
	return nil
}

// inputResetter is optional on Port (real serial); fakes need not implement it.
type inputResetter interface {
	ResetInputBuffer() error
}

// drainAddressEcho discards bytes already in the read buffer (5-baud address echo).
func (s *Session) drainAddressEcho() {
	if r, ok := s.Port.(inputResetter); ok {
		_ = r.ResetInputBuffer()
	}
	var b [64]byte
	const quiet = 5 * time.Millisecond
	for {
		if err := s.Port.SetReadTimeout(quiet); err != nil {
			return
		}
		n, err := s.Port.Read(b[:])
		if n == 0 || err != nil {
			return
		}
	}
}

func (s *Session) readByte(window time.Duration) (byte, error) {
	var b [1]byte
	deadline := s.now().Add(window)
	for {
		if err := s.Port.SetReadTimeout(window); err != nil {
			return 0, err
		}
		n, err := s.Port.Read(b[:])
		if n == 1 {
			return b[0], nil
		}
		if err != nil && !errors.Is(err, ErrTimeout) {
			return 0, err
		}
		if !s.now().Before(deadline) {
			return 0, ErrTimeout
		}
	}
}

func (s *Session) readFrame(window time.Duration) (int, error) {
	deadline := s.now().Add(window)
	got := 0
	for {
		need, ok := frameSize(s.rx[:got])
		if ok && got >= need {
			s.stamp(phaseFrame)
			return need, nil
		}
		if !s.now().Before(deadline) {
			return 0, ErrTimeout
		}
		left := deadline.Sub(s.now())
		if err := s.Port.SetReadTimeout(left); err != nil {
			return 0, err
		}
		n, err := s.Port.Read(s.rx[got:])
		got += n
		if n > 0 {
			s.stamp(phaseFirst)
		}
		if got >= len(s.rx) {
			return 0, fmt.Errorf("kwp: frame too long")
		}
		if n == 0 {
			if err != nil && !errors.Is(err, ErrTimeout) {
				return 0, err
			}
			if !s.now().Before(deadline) {
				return 0, ErrTimeout
			}
		}
	}
}

// frameHeader returns payload offset and length for a KWP format byte.
// ok is false until enough header bytes are present.
func frameHeader(b []byte) (header, ln int, ok bool) {
	if len(b) < 1 {
		return 0, 0, false
	}
	base := 3
	if b[0]&0xC0 == 0 {
		base = 1
	}
	ln = int(b[0] & 0x3F)
	header = base
	if ln == 0 {
		if len(b) < base+1 {
			return 0, 0, false
		}
		ln = int(b[base])
		header = base + 1
	}
	return header, ln, true
}

func frameSize(b []byte) (int, bool) {
	header, ln, ok := frameHeader(b)
	if !ok {
		return 0, false
	}
	return header + ln + 1, true
}

// Encode writes a headerless KWP frame (length, SID, data, checksum) into dst.
// tgt and src are unused (API compatibility); slow-init ME7 exchanges use
// headerless framing. Fast wake StartCommunication uses EncodePhysical.
func Encode(dst []byte, tgt, src byte, payload []byte) (int, error) {
	if len(payload) > 255 {
		return 0, fmt.Errorf("kwp: payload %d", len(payload))
	}
	header := 1
	if len(payload) == 0 || len(payload) > 63 {
		header = 2
	}
	n := header + len(payload)
	if len(dst) < n+1 {
		return 0, fmt.Errorf("kwp: dst short")
	}
	if header == 1 {
		dst[0] = byte(len(payload))
	} else {
		dst[0] = 0x00
		dst[1] = byte(len(payload))
	}
	copy(dst[header:], payload)
	dst[n] = checksum(dst[:n])
	return n + 1, nil
}

// EncodePhysical writes an ISO 14230 physically addressed frame:
// format 0x80|len (or 0x80 + length byte when len is 0 or >63), tgt, src,
// payload, checksum. Example StartCommunication to 0x01: 81 01 F1 81 F4.
func EncodePhysical(dst []byte, tgt, src byte, payload []byte) (int, error) {
	if len(payload) > 255 {
		return 0, fmt.Errorf("kwp: payload %d", len(payload))
	}
	header := 3
	if len(payload) == 0 || len(payload) > 63 {
		header = 4
	}
	n := header + len(payload)
	if len(dst) < n+1 {
		return 0, fmt.Errorf("kwp: dst short")
	}
	if header == 3 {
		dst[0] = 0x80 | byte(len(payload))
		dst[1] = tgt
		dst[2] = src
	} else {
		dst[0] = 0x80
		dst[1] = tgt
		dst[2] = src
		dst[3] = byte(len(payload))
	}
	copy(dst[header:], payload)
	dst[n] = checksum(dst[:n])
	return n + 1, nil
}

// Decode checks a frame and returns target, source, and payload.
// Payload aliases frame.
func Decode(frame []byte) (tgt, src byte, payload []byte, err error) {
	need, ok := frameSize(frame)
	if !ok || len(frame) < need || need < 2 {
		return 0, 0, nil, fmt.Errorf("kwp: short frame")
	}
	frame = frame[:need]
	if checksum(frame[:need-1]) != frame[need-1] {
		return 0, 0, nil, fmt.Errorf("kwp: bad checksum")
	}
	header, ln, _ := frameHeader(frame)
	if frame[0]&0xC0 == 0 {
		return 0, 0, frame[header : header+ln], nil
	}
	return frame[1], frame[2], frame[header : header+ln], nil
}

func checksum(b []byte) byte {
	var s byte
	for _, c := range b {
		s += c
	}
	return s
}

// Word reads a little-endian value from a RAM image.
func Word(b []byte, off, size int) uint16 {
	if off < 0 || off+size > len(b) {
		return 0
	}
	if size == 1 {
		return uint16(b[off])
	}
	return binary.LittleEndian.Uint16(b[off : off+2])
}
