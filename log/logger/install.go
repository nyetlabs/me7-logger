package logger

import (
	_ "embed"
	"encoding/binary"
	"fmt"

	"go.nyet.org/me7-logger/log/kwp"
)

//go:embed handler.bin
var embeddedHandler []byte

const (
	// handlerSeg is the CALLS/EXTS segment for code in 0x38xxxx (also KWP high byte).
	// E228's table pointer is EXTP (page<<14)|(off&0x3fff); per-slot entries are CALLS.
	handlerSeg      = 0x38
	handlerCodeOff  = 0x7B00
	handlerTable    = 0x7A00
	handlerParams   = 0x7AC0
	handlerArrays   = 0x7C00
	handlerArrayEnd = 0x8000 // first offset past RAM 0x387FFF
	handlerCodeLen  = 236
	distEntries     = 40

	bootromProbe = 0xE1B0
)

func init() {
	if len(embeddedHandler) != handlerCodeLen ||
		embeddedHandler[0] != 0xD7 || embeddedHandler[1] != 0x00 ||
		embeddedHandler[2] != 0x38 || embeddedHandler[3] != 0x00 {
		panic("embedded handler.bin corrupt")
	}
}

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
		putNear(tab, i*4+2, handlerSeg) // CALLS segment 0x38 → 0x38xxxx
	}
	return tab
}

// tableFar is the EXTP far pointer for a linear address (NefMoto/ME7Logger).
func tableFar(lin uint32) [4]byte {
	var b [4]byte
	putNear(b[:], 0, lin&0x3fff)
	putNear(b[:], 2, (lin>>14)&0x3ff)
	return b
}

func pacedWrite(s *kwp.Session, addr uint32, data []byte) error {
	s.Pace()
	return s.WriteMemory(addr, data)
}

func installHandler(s *kwp.Session, opt Options) (*installedHandler, error) {
	br, err := detectBootrom(s)
	if err != nil {
		return nil, err
	}
	opt.vlog(1, "bootrom %s", br.name)
	opt.vlog(2, "bootrom dist=0x%X reqBuf=0x%X reqLen=0x%X resptype=0x%X",
		br.distPtr, br.reqBuf, br.reqLen, br.resptype)
	var org [4]byte
	if err := s.ReadMemory(br.distPtr, 4, org[:]); err != nil {
		return nil, fmt.Errorf("read distributor: %w", err)
	}
	opt.vlog(2, "distributor org % X", org[:])
	params := buildParamBlock(br, org)
	opt.vlog(3, "params % X", params[:])
	tab := buildDistTable()
	writes := []struct {
		what string
		addr uint32
		data []byte
	}{
		{"table", segAddr(handlerTable), tab},
		{"params", segAddr(handlerParams), params[:]},
		{"code", segAddr(handlerCodeOff), embeddedHandler},
	}
	for _, w := range writes {
		opt.vlog(1, "write %s %d bytes @0x%X", w.what, len(w.data), w.addr)
		if err := pacedWrite(s, w.addr, w.data); err != nil {
			return nil, fmt.Errorf("write %s: %w", w.what, err)
		}
	}
	swing := tableFar(segAddr(handlerTable))
	opt.vlog(1, "swing distributor @0x%X -> % X", br.distPtr, swing[:])
	if err := pacedWrite(s, br.distPtr, swing[:]); err != nil {
		return nil, fmt.Errorf("swing distributor: %w", err)
	}
	s.Pace()
	opt.vlog(1, "probe handler (empty 0xBE)")
	if err := s.ProbeHandler(); err != nil {
		opt.vlog(1, "probe failed; restore distributor: %v", err)
		_ = s.WriteMemory(br.distPtr, org[:])
		return nil, fmt.Errorf("probe handler: %w", err)
	}
	opt.vlog(1, "handler installed (%d bytes)", len(embeddedHandler))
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
