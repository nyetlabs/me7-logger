//go:build unix

package kwp

import (
	"fmt"
	"reflect"
	"unsafe"

	"go.bug.st/serial"
	"golang.org/x/sys/unix"
)

// serialHandle returns go-serial's unix fd for ioctl break hold.
func serialHandle(p serial.Port) int {
	v := reflect.ValueOf(p).Elem().FieldByName("handle")
	if !v.IsValid() || !v.CanAddr() {
		return -1
	}
	return *(*int)(unsafe.Pointer(v.UnsafeAddr()))
}

// SetBreak holds or clears UART break via TIOCSBRK/TIOCCBRK (not tcsendbreak pulse).
func (o *osPort) SetBreak(on bool) error {
	if o.fd < 0 {
		return fmt.Errorf("kwp: no serial fd for SetBreak")
	}
	req := uint(unix.TIOCCBRK)
	if on {
		req = uint(unix.TIOCSBRK)
	}
	return unix.IoctlSetInt(o.fd, req, 0)
}
