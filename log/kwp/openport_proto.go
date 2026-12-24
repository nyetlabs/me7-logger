package kwp

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

const (
	opISO9141     = 3
	opISO14230    = 4
	opKLineFlags  = 0x0200 | 0x1000 // ISO9141_NO_CHECKSUM | ISO9141_K_LINE_ONLY
	opDataRate    = 1
	opFiveBaudMod = 33
	opP1Max       = 7
	opP3Min       = 10
	opP4Min       = 12
	opParity      = 22
	opDataBits    = 32
	opTxBudgetUs  = 1000000
)

type opKind int

const (
	opAscii opKind = iota
	opIdent
	opError
	opFiveBaud
	opFastInit
	opFastData
	opKLine
)

type opEvent struct {
	kind    opKind
	line    string
	seq     int
	errCode int
	bytes   []byte
	fastN   int
}

type opProto struct {
	rx       []byte
	seq      int
	fastLeft int
}

func (p *opProto) nextSeq() int {
	if p.seq < 256 {
		p.seq = 255
	}
	p.seq++
	if p.seq > 0xFFFF {
		p.seq = 256
	}
	return p.seq
}

func opASCII(cmd string) []byte { return []byte(cmd + "\r\n") }

func opSync() []byte     { return []byte("\r\n\r\n") }
func opIdentify() []byte { return []byte("ati\r\n") }

func (p *opProto) cmd(format string, args ...any) []byte {
	return opASCII(fmt.Sprintf(format, args...) + " " + strconv.Itoa(p.nextSeq()))
}

func (p *opProto) attach() []byte { return p.cmd("ata") }

func (p *opProto) openKLine(ch, baud int) []byte {
	return p.cmd("ato%d %d %d 0", ch, opKLineFlags, baud)
}

func (p *opProto) closeChannel(ch int) []byte { return p.cmd("atc%d", ch) }

func (p *opProto) passAll(ch int) []byte {
	return append(p.cmd("atf%d 1 0 1", ch), 0, 0)
}

func (p *opProto) setConfig(ch, param, value int) []byte {
	return p.cmd("ats%d %d %d", ch, param, value)
}

func (p *opProto) fiveBaud(ch int, addr byte) []byte {
	return p.cmd("atw%d %d", ch, addr)
}

func (p *opProto) fastInit(ch int, req []byte) []byte {
	return append(p.cmd("aty%d %d 0", ch, len(req)), req...)
}

func (p *opProto) transmit(ch int, payload []byte) []byte {
	return append(p.cmd("att%d %d 0 %d", ch, len(payload), opTxBudgetUs), payload...)
}

func (p *opProto) feed(data []byte) []opEvent {
	p.rx = append(p.rx, data...)
	var ev []opEvent
	for len(p.rx) > 0 {
		if p.fastLeft > 0 {
			n := p.fastLeft
			if n > len(p.rx) {
				n = len(p.rx)
			}
			ev = append(ev, opEvent{kind: opFastData, bytes: append([]byte(nil), p.rx[:n]...)})
			p.rx = p.rx[n:]
			p.fastLeft -= n
			continue
		}
		if len(p.rx) >= 3 && p.rx[0] == 'a' && p.rx[1] == 'r' && p.rx[2] >= '0' && p.rx[2] <= '9' {
			if len(p.rx) < 4 {
				return ev
			}
			n := int(p.rx[3])
			total := 4 + n
			if len(p.rx) < total {
				return ev
			}
			body := append([]byte(nil), p.rx[4:total]...)
			p.rx = p.rx[total:]
			if k := opKLinePayload(body); len(k) > 0 {
				ev = append(ev, opEvent{kind: opKLine, bytes: k})
			}
			continue
		}
		nl := bytes.IndexByte(p.rx, '\n')
		if nl < 0 {
			if opPartialBinary(p.rx) {
				return ev
			}
			if len(p.rx) > 512 {
				p.rx = p.rx[:0]
			}
			return ev
		}
		line := strings.TrimSpace(string(p.rx[:nl]))
		p.rx = p.rx[nl+1:]
		if line == "" {
			continue
		}
		e := opParseASCII(line)
		ev = append(ev, e)
		if e.kind == opFastInit && e.fastN > 0 {
			p.fastLeft = e.fastN
		}
	}
	return ev
}

func opPartialBinary(rx []byte) bool {
	if len(rx) == 0 || rx[0] != 'a' {
		return false
	}
	if len(rx) == 1 {
		return true
	}
	if rx[1] != 'r' {
		return false
	}
	return len(rx) == 2 || (rx[2] >= '0' && rx[2] <= '9')
}

func opParseASCII(line string) opEvent {
	if len(line) < 3 || line[0] != 'a' || line[1] != 'r' {
		return opEvent{kind: opAscii, line: line}
	}
	tok := strings.Fields(line)
	verb := tok[0]
	seq, hasSeq := 0, false
	if len(tok) >= 2 {
		if n, err := strconv.Atoi(tok[len(tok)-1]); err == nil {
			seq, hasSeq = n, true
		}
	}
	switch {
	case strings.HasPrefix(verb, "are"):
		code := 0
		if len(tok) >= 2 {
			code, _ = strconv.Atoi(tok[1])
		}
		if !hasSeq {
			seq = 0
		}
		return opEvent{kind: opError, line: line, errCode: code, seq: seq}
	case strings.HasPrefix(verb, "ari"):
		return opEvent{kind: opIdent, line: line}
	case strings.HasPrefix(verb, "arw"):
		numbered := hasSeq && seq >= 256
		return opEvent{kind: opFiveBaud, line: line, bytes: opKeyBytes(tok, numbered), seq: seq}
	case strings.HasPrefix(verb, "ary"):
		n := 0
		if len(tok) >= 2 {
			n, _ = strconv.Atoi(tok[1])
		}
		numbered := hasSeq && len(tok) >= 3 && seq >= 256
		if !numbered {
			seq = 0
		}
		return opEvent{kind: opFastInit, line: line, fastN: n, seq: seq}
	default:
		if !hasSeq {
			seq = 0
		}
		return opEvent{kind: opAscii, line: line, seq: seq}
	}
}

func opKeyBytes(tok []string, hasSeq bool) []byte {
	last := len(tok) - 1
	if hasSeq && last >= 1 {
		last--
	}
	var keys []byte
	for i := 1; i <= last; i++ {
		if b, ok := opParseKey(tok[i]); ok {
			keys = append(keys, b)
		}
	}
	return keys
}

func opParseKey(tok string) (byte, bool) {
	if tok == "" {
		return 0, false
	}
	if strings.HasPrefix(strings.ToLower(tok), "0x") {
		n, err := strconv.ParseUint(tok[2:], 16, 8)
		return byte(n), err == nil
	}
	if n, err := strconv.Atoi(tok); err == nil && n >= 0 && n <= 255 {
		return byte(n), true
	}
	n, err := strconv.ParseUint(tok, 16, 8)
	return byte(n), err == nil
}

func opKLinePayload(body []byte) []byte {
	if len(body) == 0 {
		return nil
	}
	st := body[0]
	if (st&0x80 != 0 || st&0x40 != 0 || st&0x10 != 0) && len(body) == 5 {
		return nil
	}
	if st&0x20 != 0 {
		return nil
	}
	if len(body) < 2 {
		return nil
	}
	return append([]byte(nil), body[1:]...)
}
