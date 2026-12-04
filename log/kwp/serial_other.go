//go:build !unix

package kwp

import (
	"fmt"

	"go.bug.st/serial"
)

func serialHandle(serial.Port) int { return -1 }

func (o *osPort) SetBreak(bool) error {
	return fmt.Errorf("kwp: SetBreak not supported on this platform")
}
