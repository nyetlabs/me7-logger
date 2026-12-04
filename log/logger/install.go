package logger

import (
	"encoding/binary"
	"fmt"
	"os"

	"go.nyet.org/me7-logger/log/kwp"
)

const (
	handlerSeg     = 0x38
	handlerCodeOff = 0x7B00
	handlerTable   = 0x7A00
	handlerParams  = 0x7AC0
	handlerArrays  = 0x7C00
	handlerCodeLen = 236
	distEntries    = 40

	bootromProbe = 0xE1B0
)

type bootrom struct {
	name     string
	distPtr  uint32
	reqLen   uint32
	reqBuf   uint32
	resptype uint32
}

// installedHandler holds state needed to restore the distributor on exit.
type installedHandler struct {
	distPtr uint32
	saved   [4]byte
}

func loadHandlerFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) != handlerCodeLen {
		return nil, fmt.Errorf("handler %s: want %d bytes, got %d", path, handlerCodeLen, len(b))
	}
	if b[0] != 0xD7 || b[1] != 0x00 || b[2] != 0x38 || b[3] != 0x00 {
		return nil, fmt.Errorf("handler %s: want D7 00 38 00 prefix", path)
	}
	return b, nil
}

func detectBootrom(s *kwp.Session) (bootrom, error) {
	var raw [4]byte
	if err := s.ReadMemory(bootromProbe, 4, raw[:]); err != nil {
		return bootrom{}, err
	}
	w0 := binary.LittleEndian.Uint16(raw[0:])
	w1 := binary.LittleEndian.Uint16(raw[2:])
	switch {
	case w1 == 0x2B86:
		return bootrom{
			name: "05", distPtr: 0xE228, reqLen: 0xE1CA, reqBuf: 0xE1CE, resptype: 0xE074,
		}, nil
	case w0 == 0x0260 || w0 == 0x3D62:
		return bootrom{
			name: "06", distPtr: 0xE226, reqLen: 0xE1C8, reqBuf: 0xE1CC, resptype: 0xE074,
		}, nil
	default:
		return bootrom{}, fmt.Errorf("unknown bootrom at 0x%X (%02X %02X %02X %02X); use --safe for stock 0x23",
			bootromProbe, raw[0], raw[1], raw[2], raw[3])
	}
}

func putNear(dst []byte, off int, addr uint32) {
	binary.LittleEndian.PutUint16(dst[off:], uint16(addr))
}

func buildParamBlock(br bootrom, orgDist [4]byte) [12]byte {
	var p [12]byte
	putNear(p[:], 0, br.resptype)
	copy(p[2:6], orgDist[:])
	putNear(p[:], 6, br.reqBuf)
	putNear(p[:], 8, br.reqLen)
	binary.LittleEndian.PutUint16(p[10:], 0xFFFF)
	return p
}

func buildDistTable() []byte {
	tab := make([]byte, distEntries*4)
	for i := 0; i < distEntries; i++ {
		putNear(tab, i*4, handlerCodeOff)
		putNear(tab, i*4+2, handlerSeg)
	}
	return tab
}

func pacedWrite(s *kwp.Session, addr uint32, data []byte) error {
	s.Pace()
	return s.WriteMemory(addr, data)
}

func installHandler(s *kwp.Session, code []byte) (*installedHandler, error) {
	br, err := detectBootrom(s)
	if err != nil {
		return nil, err
	}
	var org [4]byte
	if err := s.ReadMemory(br.distPtr, 4, org[:]); err != nil {
		return nil, fmt.Errorf("read distributor: %w", err)
	}
	params := buildParamBlock(br, org)
	if err := pacedWrite(s, segAddr(handlerTable), buildDistTable()); err != nil {
		return nil, fmt.Errorf("write table: %w", err)
	}
	if err := pacedWrite(s, segAddr(handlerParams), params[:]); err != nil {
		return nil, fmt.Errorf("write params: %w", err)
	}
	if err := pacedWrite(s, segAddr(handlerCodeOff), code); err != nil {
		return nil, fmt.Errorf("write code: %w", err)
	}
	swing := []byte{0x00, 0x7A, byte(handlerSeg), 0x00}
	if err := pacedWrite(s, br.distPtr, swing); err != nil {
		return nil, fmt.Errorf("swing distributor: %w", err)
	}
	s.Pace()
	if err := s.ProbeHandler(); err != nil {
		_ = s.WriteMemory(br.distPtr, org[:])
		return nil, fmt.Errorf("probe handler: %w", err)
	}
	return &installedHandler{distPtr: br.distPtr, saved: org}, nil
}

func (h *installedHandler) restore(s *kwp.Session) error {
	if h == nil {
		return nil
	}
	s.Pace()
	return s.WriteMemory(h.distPtr, h.saved[:])
}

func segAddr(off uint16) uint32 {
	return uint32(handlerSeg)<<16 | uint32(off)
}
