package kwp

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

const (
	opCDCBaud      = 115200
	opFiveBaudWait = 5 * time.Second
	opCmdWait      = time.Second
)

// FirmwareWake is a cable whose firmware owns 5-baud and the fast-init pulse.
type FirmwareWake interface {
	FiveBaud(addr byte) (kb1, kb2 byte, err error)
	FastWake(req []byte) (reply []byte, err error)
}

type opIO interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	SetReadTimeout(time.Duration) error
	Close() error
}

func isOpenPortPath(name string) (storage bool, ok bool) {
	devs, err := ListUSBDevices()
	if err != nil {
		return false, false
	}
	for _, d := range devs {
		if d.Name == name && d.Type == "OpenPort" {
			return d.Storage, true
		}
	}
	return false, false
}

func openOpenPort(name string) (Port, error) {
	io, err := openOpenPortIO(name)
	if err != nil {
		return nil, err
	}
	op := newOpenPort(io, name)
	if err := op.handshake(); err != nil {
		_ = op.Close()
		return nil, err
	}
	return op, nil
}

func openOpenPortSerial(name string) (opIO, error) {
	p, err := serial.Open(name, &serial.Mode{BaudRate: opCDCBaud})
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", name, err)
	}
	_ = p.SetDTR(true)
	_ = p.SetRTS(true)
	return p, nil
}

type openPort struct {
	io      opIO
	name    string
	proto   opProto
	ch      int
	timeout time.Duration
	mu      sync.Mutex
	cond    *sync.Cond
	kline   []byte
	replies []opEvent
	run     bool
	closed  bool
	readErr error
	firm    string
	done    chan struct{}
}

func newOpenPort(io opIO, name string) *openPort {
	p := &openPort{io: io, name: name, ch: opISO9141, timeout: time.Second, run: true, done: make(chan struct{})}
	p.cond = sync.NewCond(&p.mu)
	go p.readLoop()
	return p
}

func (p *openPort) handshake() error {
	_ = p.io.SetReadTimeout(50 * time.Millisecond)
	if _, err := p.io.Write(opSync()); err != nil {
		return err
	}
	p.drain(200 * time.Millisecond)
	ident, err := p.sendWait(opIdentify(), opCmdWait)
	if err != nil || ident.kind != opIdent {
		p.drain(200 * time.Millisecond)
		ident, err = p.sendWait(opIdentify(), opCmdWait)
		if err != nil || ident.kind != opIdent {
			return fmt.Errorf("OpenPort did not answer ati")
		}
	}
	p.firm = ident.line
	if err := p.sendOK(p.proto.attach(), opCmdWait); err != nil {
		return fmt.Errorf("OpenPort ata: %w", err)
	}
	return p.openChannel(opISO9141)
}

func (p *openPort) openChannel(ch int) error {
	if err := p.sendOK(p.proto.openKLine(ch, initBaud), opCmdWait); err != nil {
		return fmt.Errorf("OpenPort ato%d: %w", ch, err)
	}
	p.ch = ch
	for _, c := range [][2]int{{opDataBits, 0}, {opParity, 0}, {opP1Max, 1}, {opP3Min, 0}, {opP4Min, 0}} {
		_ = p.sendOK(p.proto.setConfig(ch, c[0], c[1]), 500*time.Millisecond)
	}
	if err := p.sendOK(p.proto.passAll(ch), opCmdWait); err != nil {
		return fmt.Errorf("OpenPort pass filter: %w", err)
	}
	return nil
}

func (p *openPort) selectISO14230() error {
	if p.ch == opISO14230 {
		return nil
	}
	_ = p.sendOK(p.proto.closeChannel(p.ch), 500*time.Millisecond)
	return p.openChannel(opISO14230)
}

func (p *openPort) FiveBaud(addr byte) (byte, byte, error) {
	_ = p.sendOK(p.proto.setConfig(p.ch, opFiveBaudMod, 0), 500*time.Millisecond)
	_ = p.ResetInputBuffer()
	ev, err := p.sendWait(p.proto.fiveBaud(p.ch, addr), opFiveBaudWait)
	if err != nil {
		return 0, 0, err
	}
	if ev.kind == opError {
		return 0, 0, fmt.Errorf("OpenPort atw: %s", ev.line)
	}
	if ev.kind != opFiveBaud || len(ev.bytes) < 2 {
		return 0, 0, fmt.Errorf("OpenPort atw reply %q", ev.line)
	}
	return ev.bytes[0], ev.bytes[1], nil
}

func (p *openPort) FastWake(req []byte) ([]byte, error) {
	if err := p.selectISO14230(); err != nil {
		return nil, err
	}
	ev, err := p.sendWait(p.proto.fastInit(p.ch, req), 2*time.Second)
	if err == nil && ev.kind == opFastInit {
		reply := p.takeFast(ev.fastN, 500*time.Millisecond)
		if len(reply) == 0 {
			p.mu.Lock()
			reply = append([]byte(nil), p.kline...)
			p.kline = p.kline[:0]
			p.mu.Unlock()
		}
		if len(reply) == 0 {
			return nil, fmt.Errorf("OpenPort fast init reply empty")
		}
		p.inject(reply)
		return reply, nil
	}
	pulse, err := p.sendWait(p.proto.fastInit(p.ch, nil), opCmdWait)
	if err != nil {
		return nil, err
	}
	if pulse.kind == opError && pulse.errCode == 7 || pulse.kind == opFastInit || pulse.kind == opAscii {
		return nil, nil
	}
	return nil, fmt.Errorf("OpenPort aty: %s", pulse.line)
}

func (p *openPort) takeFast(n int, wait time.Duration) []byte {
	deadline := time.Now().Add(wait)
	var out []byte
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(out) < n {
		kept := p.replies[:0]
		for _, ev := range p.replies {
			if ev.kind == opFastData {
				out = append(out, ev.bytes...)
				continue
			}
			kept = append(kept, ev)
		}
		p.replies = kept
		if len(out) >= n || !p.waitLocked(deadline) {
			break
		}
	}
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

func (p *openPort) inject(b []byte) {
	if len(b) == 0 {
		return
	}
	p.mu.Lock()
	p.kline = append(p.kline, b...)
	p.mu.Unlock()
	p.cond.Broadcast()
}

func (p *openPort) SetBaud(baud int) error {
	return p.sendOK(p.proto.setConfig(p.ch, opDataRate, baud), 500*time.Millisecond)
}

func (p *openPort) Break(time.Duration) error { return nil }
func (p *openPort) SetDTR(bool) error         { return nil }
func (p *openPort) SetRTS(bool) error         { return nil }

func (p *openPort) SetReadTimeout(d time.Duration) error {
	p.mu.Lock()
	p.timeout = d
	p.mu.Unlock()
	return nil
}

func (p *openPort) ResetInputBuffer() error {
	p.mu.Lock()
	p.kline = p.kline[:0]
	p.mu.Unlock()
	return nil
}

func (p *openPort) Write(b []byte) (int, error) {
	wait := p.timeout
	if wait < time.Second {
		wait = time.Second
	}
	if err := p.sendOK(p.proto.transmit(p.ch, b), wait+200*time.Millisecond); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p *openPort) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	deadline := time.Now().Add(p.timeout)
	for {
		if n := copy(b, p.kline); n > 0 {
			p.kline = p.kline[n:]
			return n, nil
		}
		if p.readErr != nil {
			return 0, p.readErr
		}
		if !p.run {
			return 0, fmt.Errorf("kwp: OpenPort closed")
		}
		if !p.waitLocked(deadline) {
			return 0, ErrTimeout
		}
	}
}

func (p *openPort) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	ch := p.ch
	p.mu.Unlock()
	_ = p.sendOK(p.proto.closeChannel(ch), 500*time.Millisecond)
	p.mu.Lock()
	p.run = false
	p.mu.Unlock()
	p.cond.Broadcast()
	<-p.done // reader must leave Read before the cable handle is closed
	return p.io.Close()
}

func (p *openPort) DebugUSB(log func(int, string, ...any)) {
	if log == nil {
		return
	}
	log(0, "usb %s: OpenPort", p.name)
	if p.firm != "" {
		log(1, "OpenPort %s", p.firm)
	}
}

func (p *openPort) sendOK(cmd []byte, wait time.Duration) error {
	ev, err := p.sendWait(cmd, wait)
	if err != nil {
		return err
	}
	if ev.kind == opError {
		return fmt.Errorf("%s", ev.line)
	}
	return nil
}

func (p *openPort) sendWait(cmd []byte, wait time.Duration) (opEvent, error) {
	p.mu.Lock()
	p.replies = p.replies[:0]
	p.mu.Unlock()
	if _, err := p.io.Write(cmd); err != nil {
		return opEvent{}, err
	}
	deadline := time.Now().Add(wait)
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		for i, ev := range p.replies {
			if ev.kind == opKLine || ev.kind == opFastData {
				continue
			}
			p.replies = append(p.replies[:i], p.replies[i+1:]...)
			return ev, nil
		}
		if p.readErr != nil {
			return opEvent{}, p.readErr
		}
		if !p.waitLocked(deadline) {
			return opEvent{}, ErrTimeout
		}
	}
}

func (p *openPort) drain(wait time.Duration) {
	deadline := time.Now().Add(wait)
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.waitLocked(deadline) {
		p.replies = p.replies[:0]
		p.kline = p.kline[:0]
	}
}

func (p *openPort) waitLocked(deadline time.Time) bool {
	left := time.Until(deadline)
	if left <= 0 || !p.run {
		return false
	}
	timer := time.AfterFunc(left, func() { p.cond.Broadcast() })
	p.cond.Wait()
	timer.Stop()
	return true
}

func (p *openPort) readLoop() {
	defer close(p.done)
	buf := make([]byte, 256)
	for {
		p.mu.Lock()
		run := p.run
		p.mu.Unlock()
		if !run {
			p.cond.Broadcast()
			return
		}
		n, err := p.io.Read(buf)
		if n > 0 {
			ev := p.proto.feed(buf[:n])
			p.mu.Lock()
			for _, e := range ev {
				if e.kind == opKLine {
					p.kline = append(p.kline, e.bytes...)
					continue
				}
				p.replies = append(p.replies, e)
			}
			p.mu.Unlock()
			p.cond.Broadcast()
			continue
		}
		if err != nil && !strings.Contains(err.Error(), "timeout") {
			p.mu.Lock()
			if p.run {
				p.readErr = err
			}
			p.mu.Unlock()
			p.cond.Broadcast()
			return
		}
	}
}
