//go:build darwin

package kwp

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// IOSSDATALAT_64 from IOKit/serial/ioss.h. The header says microseconds and
// zero means a 256/3 character delay. On this FTDI kext the low 8 bits are
// written to the chip's millisecond latency register (1..255). A value of
// 2000 therefore becomes 208 ms and hides a short echo past P2.
const iossDataLat64 = 0x80085400

// SetLatency sets the FTDI latency timer. d is rounded up to milliseconds
// and must land in 1..255, which is the chip register.
func (o *osPort) SetLatency(d time.Duration) error {
	if o.fd < 0 {
		return fmt.Errorf("kwp: no serial fd for latency")
	}
	ms := (d + time.Millisecond - 1) / time.Millisecond
	if ms < 1 || ms > 255 {
		return fmt.Errorf("kwp: latency %s wants 1..255 ms", d)
	}
	// IOSSDATALAT_64 copies 8 bytes. Termios.Iflag is that first uint64, and
	// IoctlSetTermios is the libSystem ioctl that passes a pointer.
	term := unix.Termios{Iflag: uint64(ms)}
	if err := unix.IoctlSetTermios(o.fd, uint(iossDataLat64), &term); err != nil {
		return fmt.Errorf("kwp: set latency: %w", err)
	}
	return nil
}
