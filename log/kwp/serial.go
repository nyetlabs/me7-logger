package kwp

import (
	"fmt"
	"time"

	"go.bug.st/serial"
)

const openBaud = 9600 // standard rate; non-standard open+re-SetMode fails on macOS

// Open opens a K-line serial port. DTR is asserted and RTS is cleared, which
// is the usual idle state for a dumb KKL cable. Open leaves receive
// latency alone. The bench sets it on darwin with SetLatency (1..255 ms).
//
// The port opens at openBaud then switches once to initBaud. A second
// SetMode to the same non-standard rate fails with EINVAL on macOS
// (bugst/go-serial#207); osPort.SetBaud skips no-ops for that reason.
// A change between non-standard rates (e.g. 10400 to 56000) also fails with
// EINVAL; SetBaud then bounces through openBaud.
func Open(name string) (Port, error) {
	p, err := serial.Open(name, &serial.Mode{BaudRate: openBaud})
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", name, err)
	}
	op := &osPort{p: p, fd: serialHandle(p), baud: openBaud}
	if err := op.SetBaud(initBaud); err != nil {
		_ = p.Close()
		return nil, err
	}
	if err := op.SetDTR(true); err != nil {
		_ = p.Close()
		return nil, err
	}
	if err := op.SetRTS(false); err != nil {
		_ = p.Close()
		return nil, err
	}
	return op, nil
}

type osPort struct {
	p    serial.Port
	fd   int // go-serial handle for TIOCSBRK hold when available
	baud int
}

func (o *osPort) SetBaud(baud int) error {
	return applyBaud(&o.baud, baud, func(b int) error {
		return o.p.SetMode(&serial.Mode{BaudRate: b})
	})
}

// applyBaud sets *cur to want via set. On set failure when want is not
// openBaud, it retries through openBaud (macOS FTDI non-standard rates).
func applyBaud(cur *int, want int, set func(int) error) error {
	if want == *cur {
		return nil
	}
	if err := set(want); err == nil {
		*cur = want
		return nil
	} else if want == openBaud {
		return err
	}
	if err := set(openBaud); err != nil {
		return err
	}
	*cur = openBaud
	if err := set(want); err != nil {
		return err
	}
	*cur = want
	return nil
}

func (o *osPort) Break(d time.Duration) error {
	if o.fd >= 0 {
		if err := o.SetBreak(true); err != nil {
			return err
		}
		t0 := time.Now()
		for time.Since(t0) < d {
		}
		return o.SetBreak(false)
	}
	return o.p.Break(d)
}

func (o *osPort) SetDTR(v bool) error { return o.p.SetDTR(v) }
func (o *osPort) SetRTS(v bool) error { return o.p.SetRTS(v) }

func (o *osPort) SetReadTimeout(d time.Duration) error {
	return o.p.SetReadTimeout(d)
}

func (o *osPort) ResetInputBuffer() error { return o.p.ResetInputBuffer() }

func (o *osPort) Write(b []byte) (int, error) { return o.p.Write(b) }

func (o *osPort) Close() error { return o.p.Close() }

func (o *osPort) Read(b []byte) (int, error) {
	n, err := o.p.Read(b)
	if n == 0 && err == nil {
		return 0, ErrTimeout
	}
	if err != nil {
		return n, fmt.Errorf("kwp: %w", err)
	}
	return n, err
}
