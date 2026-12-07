package logger

import (
	"fmt"

	"go.nyet.org/me7-logger/log/csvlog"
	"go.nyet.org/me7-logger/log/kwp"
)

// fastReq is one 0xBE address-array request written into segment 0x38.
type fastReq struct {
	near  uint16
	data  int // expected response data bytes
	array []byte
	vars  []placed // offsets into the concatenated reply
}

// planFast builds 0xBE lists from the same abut/overlap blocks as plan.
// Each request holds at most MaxHandlerData response bytes.
func planFast(blocks []block) ([]fastReq, int, error) {
	var reqs []fastReq
	var total int
	near := uint16(handlerArrays)
	for i := 0; i < len(blocks); {
		var arr []byte
		var vars []placed
		data := 0
		for i < len(blocks) {
			bl := blocks[i]
			if bl.size <= 0 || bl.size > 255 {
				return nil, 0, fmt.Errorf("fast entry size %d at 0x%X", bl.size, bl.addr)
			}
			if data+bl.size > kwp.MaxHandlerData {
				break
			}
			arr = append(arr, byte(bl.size), byte(bl.addr>>16), byte(bl.addr>>8), byte(bl.addr))
			for _, v := range bl.vars {
				v.off = data + v.off
				vars = append(vars, v)
			}
			data += bl.size
			i++
		}
		if data == 0 {
			return nil, 0, fmt.Errorf("fast entry at 0x%X exceeds %d-byte response cap", blocks[i].addr, kwp.MaxHandlerData)
		}
		arr = append(arr, 0)
		reqs = append(reqs, fastReq{near: near, data: data, array: arr, vars: vars})
		total += data
		near += uint16(len(arr))
	}
	used := 0
	for _, r := range reqs {
		used += len(r.array)
	}
	room := handlerArrayEnd - handlerArrays
	if used > room {
		pct := room * 100 / used
		fit := "under 1%"
		if pct > 0 {
			fit = fmt.Sprintf("about %d%%", pct)
		}
		return nil, 0, fmt.Errorf("handler address list is %d bytes; %d fit below 0x387FFF (%s of this list, 4 bytes per scattered channel)", used, room, fit)
	}
	return reqs, total, nil
}

func writeFastArrays(s *kwp.Session, reqs []fastReq, opt Options) error {
	opt.vlog(1, "write fast arrays")
	for i, r := range reqs {
		if i > 0 {
			s.Pace()
		}
		if err := s.WriteMemory(segAddr(r.near), r.array); err != nil {
			return err
		}
	}
	return nil
}

// sampleFast reads every fast request into scratch and fills dst. No alloc on success.
func sampleFast(s *kwp.Session, reqs []fastReq, dst []float64, scratch []byte) error {
	for i, r := range reqs {
		if i > 0 {
			s.Pace()
		}
		if len(scratch) < r.data {
			return fmt.Errorf("scratch")
		}
		if err := s.HandlerRead(r.near, r.data, scratch); err != nil {
			return err
		}
		fillVars(dst, scratch, r.vars)
	}
	return nil
}

func fillVars(dst []float64, scratch []byte, vars []placed) {
	for _, v := range vars {
		raw := kwp.Word(scratch, v.off, v.size)
		dst[v.out] = csvlog.Convert(raw, v.size, v.mask, v.signed, v.inverse, v.a, v.b)
	}
}
