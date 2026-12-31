package kwp

import (
	"bytes"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.nyet.org/me7-logger/internal/kwptest"
)

func TestOpenPortIdentifyAndAck(t *testing.T) {
	var p opProto
	ev := p.feed([]byte("ari main code version : 1.17.4877\r\n"))
	if len(ev) != 1 || ev[0].kind != opIdent || !bytes.Contains([]byte(ev[0].line), []byte("1.17.4877")) {
		t.Fatalf("%+v", ev)
	}
	ev = p.feed([]byte("aro 256\r\n"))
	if len(ev) != 1 || ev[0].kind != opAscii || ev[0].seq != 256 {
		t.Fatalf("%+v", ev)
	}
}

func TestOpenPortErrorAndFiveBaud(t *testing.T) {
	var p opProto
	ev := p.feed([]byte("are 7 257\r\n"))
	if len(ev) != 1 || ev[0].kind != opError || ev[0].errCode != 7 || ev[0].seq != 257 {
		t.Fatalf("%+v", ev)
	}
	ev = p.feed([]byte("arw 8 8\r\n"))
	if len(ev) != 1 || ev[0].kind != opFiveBaud || !bytes.Equal(ev[0].bytes, []byte{8, 8}) {
		t.Fatalf("%+v", ev)
	}
	ev = p.feed([]byte("arw 1 138 256\r\n"))
	if len(ev) != 1 || !bytes.Equal(ev[0].bytes, []byte{1, 138}) || ev[0].seq != 256 {
		t.Fatalf("%+v", ev)
	}
}

func TestOpenPortKLineFrames(t *testing.T) {
	var p opProto
	frame := []byte{'a', 'r', '3', 6, 0x00, 0x55, 0x08, 0x08, 0xF7, 0xEE}
	ev := p.feed(frame)
	if len(ev) != 1 || ev[0].kind != opKLine || !bytes.Equal(ev[0].bytes, []byte{0x55, 0x08, 0x08, 0xF7, 0xEE}) {
		t.Fatalf("%+v", ev)
	}
	p = opProto{}
	ev = p.feed([]byte{'a', 'r', '3', 2, 0x20, 0x00})
	if len(ev) != 0 {
		t.Fatalf("loopback kept: %+v", ev)
	}
	p = opProto{}
	ev = p.feed([]byte{'a', 'r', '3', 5, 0x80, 0x22, 0xA6, 0xCB, 0x63})
	if len(ev) != 0 {
		t.Fatalf("indication kept: %+v", ev)
	}
}

func TestOpenPortMixedAndFastInit(t *testing.T) {
	var p opProto
	var got []opEvent
	got = append(got, p.feed([]byte("aro 256\r\n"))...)
	got = append(got, p.feed([]byte{'a', 'r', '3', 2, 0x00, 0x55})...)
	got = append(got, p.feed([]byte("arf3 0 257\r\n"))...)
	if len(got) != 3 || got[0].kind != opAscii || got[1].kind != opKLine || got[2].line != "arf3 0 257" {
		t.Fatalf("%+v", got)
	}
	p = opProto{}
	got = p.feed([]byte("ary3 4 258\r\n"))
	got = append(got, p.feed([]byte{0x83, 0xF1, 0x10, 0xC1})...)
	if len(got) != 2 || got[0].kind != opFastInit || got[0].fastN != 4 || got[1].kind != opFastData || !bytes.Equal(got[1].bytes, []byte{0x83, 0xF1, 0x10, 0xC1}) {
		t.Fatalf("%+v", got)
	}
}

func TestOpenPortCommands(t *testing.T) {
	var p opProto
	open := string(p.openKLine(opISO9141, 10400))
	five := string(p.fiveBaud(opISO9141, 0x01))
	fast := string(p.fastInit(opISO9141, nil))
	mod := string(p.setConfig(opISO9141, opFiveBaudMod, 0))
	iso := string(p.openKLine(opISO14230, 10400))
	bits := string(p.setConfig(opISO9141, opDataBits, 0))
	if open[:16] != "ato3 4608 10400 " || iso[:5] != "ato4 " || five[:7] != "atw3 1 " || fast[:9] != "aty3 0 0 " {
		t.Fatalf("%q %q %q %q", open, iso, five, fast)
	}
	if bits[:9] != "ats3 32 0" || mod[:9] != "ats3 33 0" {
		t.Fatalf("%q %q", bits, mod)
	}
	all := open + five + fast + mod + iso + bits
	if bytes.Contains([]byte(all), []byte("atx")) {
		t.Fatal(all)
	}
}

func TestSlowInitFirmware(t *testing.T) {
	p := &fwPort{kb1: kwpKey1, kb2: kwpKey2}
	s := &Session{Port: p, Sleep: func(time.Duration) {}}
	kb1, kb2, comp, err := s.SlowInit(0x11)
	if err != nil || kb1 != kwpKey1 || kb2 != kwpKey2 || comp != ^byte(0x11) || p.five != 0x11 {
		t.Fatalf("%02X %02X %02X five=%02X %v", kb1, kb2, comp, p.five, err)
	}
	p.kb1, p.kb2 = kw1281Key1, kw1281Key2
	kb1, kb2, comp, err = s.SlowInit(0x01)
	if err != nil || kb1 != kw1281Key1 || kb2 != kw1281Key2 || comp != 0 {
		t.Fatalf("kw1281 %02X %02X %02X %v", kb1, kb2, comp, err)
	}
}

func TestFastInitFirmware(t *testing.T) {
	p := &fwPort{reply: []byte{0x01, 0xC1, 0xC2}}
	s := &Session{Port: p, Sleep: func(time.Duration) {}}
	if err := s.fastInit(0x10, false); err != nil {
		t.Fatal(err)
	}
	if len(p.req) == 0 {
		t.Fatal("fast wake request")
	}
}

type fwPort struct {
	kwptest.Quiet
	kb1, kb2 byte
	five     byte
	req      []byte
	reply    []byte
	off      int
}

func (p *fwPort) FiveBaud(addr byte) (byte, byte, error) {
	p.five = addr
	return p.kb1, p.kb2, nil
}

func (p *fwPort) FastWake(req []byte) ([]byte, error) {
	p.req = append([]byte(nil), req...)
	p.off = 0
	return p.reply, nil
}

func (p *fwPort) Read(b []byte) (int, error) {
	if p.off >= len(p.reply) {
		return 0, ErrTimeout
	}
	n := copy(b, p.reply[p.off:])
	p.off += n
	return n, nil
}

func (p *fwPort) Write(b []byte) (int, error) { return len(b), nil }

// pipeCable is a fake OpenPort CDC stream for handshake tests.
type pipeCable struct {
	mu     sync.Mutex
	in     []byte
	out    []byte
	closed bool
	wait   time.Duration
}

func (c *pipeCable) Write(b []byte) (int, error) {
	c.mu.Lock()
	c.in = append(c.in, b...)
	c.replyLocked()
	c.mu.Unlock()
	return len(b), nil
}

func (c *pipeCable) Read(b []byte) (int, error) {
	deadline := time.Now().Add(c.wait)
	if c.wait <= 0 {
		deadline = time.Now().Add(20 * time.Millisecond)
	}
	for {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return 0, io.EOF
		}
		if n := copy(b, c.out); n > 0 {
			c.out = c.out[n:]
			c.mu.Unlock()
			return n, nil
		}
		c.mu.Unlock()
		if time.Now().After(deadline) {
			return 0, nil
		}
		time.Sleep(time.Millisecond)
	}
}

func (c *pipeCable) SetReadTimeout(d time.Duration) error { c.wait = d; return nil }
func (c *pipeCable) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *pipeCable) replyLocked() {
	for {
		if bytes.HasPrefix(c.in, []byte("\r\n\r\n")) {
			c.in = c.in[4:]
			continue
		}
		if bytes.HasPrefix(c.in, []byte("ati\r\n")) {
			c.in = c.in[5:]
			c.out = append(c.out, []byte("ari main code version : 1.17.4877\r\n")...)
			continue
		}
		nl := bytes.Index(c.in, []byte("\r\n"))
		if nl < 0 {
			return
		}
		line := string(c.in[:nl])
		rest := c.in[nl+2:]
		seq := lastSeq(line)
		switch {
		case strings.HasPrefix(line, "ata "):
			c.in = rest
			c.out = append(c.out, []byte("aro "+seq+"\r\n")...)
		case strings.HasPrefix(line, "ato"):
			c.in = rest
			c.out = append(c.out, []byte("aro "+seq+"\r\n")...)
		case strings.HasPrefix(line, "ats"), strings.HasPrefix(line, "atc"):
			c.in = rest
			c.out = append(c.out, []byte("aro "+seq+"\r\n")...)
		case strings.HasPrefix(line, "atf"):
			if len(rest) < 2 {
				return
			}
			c.in = rest[2:]
			c.out = append(c.out, []byte("arf3 0 "+seq+"\r\n")...)
		case strings.HasPrefix(line, "atw"):
			c.in = rest
			c.out = append(c.out, []byte("arw 239 143 "+seq+"\r\n")...)
		case strings.HasPrefix(line, "att"):
			n := attLen(line)
			if len(rest) < n {
				return
			}
			c.in = rest[n:]
			c.out = append(c.out, []byte("art "+seq+"\r\n")...)
			payload := rest[:n]
			frame := append([]byte{'a', 'r', '3', byte(1 + len(payload)), 0x00}, payload...)
			c.out = append(c.out, frame...)
		default:
			c.in = rest
		}
	}
}

func lastSeq(line string) string {
	f := strings.Fields(line)
	if len(f) == 0 {
		return "256"
	}
	return f[len(f)-1]
}

func attLen(line string) int {
	f := strings.Fields(line)
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

func TestOpenPortHandshakeAndFiveBaud(t *testing.T) {
	cable := &pipeCable{}
	p := newOpenPort(cable, "test")
	defer p.Close()
	if err := p.handshake(); err != nil {
		t.Fatal(err)
	}
	kb1, kb2, err := p.FiveBaud(0x11)
	if err != nil || kb1 != 239 || kb2 != 143 {
		t.Fatalf("%d %d %v", kb1, kb2, err)
	}
	if _, err := p.Write([]byte{0x01, 0x81, 0x82}); err != nil {
		t.Fatal(err)
	}
	_ = p.SetReadTimeout(200 * time.Millisecond)
	buf := make([]byte, 8)
	n, err := p.Read(buf)
	if err != nil || n != 3 || !bytes.Equal(buf[:n], []byte{0x01, 0x81, 0x82}) {
		t.Fatalf("echo-as-kline % X %v", buf[:n], err)
	}
}

func TestOpenPortCloseWaitsForReader(t *testing.T) {
	cable := &pipeCable{}
	p := newOpenPort(cable, "test")
	if err := p.handshake(); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	cable.mu.Lock()
	closed := cable.closed
	cable.mu.Unlock()
	if !closed {
		t.Fatal("Close returned before the cable was released")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
}
