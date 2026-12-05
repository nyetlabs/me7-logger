//go:build !darwin

package logger

import (
	"fmt"
	"time"

	"go.nyet.org/me7-logger/log/kwp"
)

func applyBenchLatency(kwp.Port, time.Duration) error {
	return fmt.Errorf("latency timer on this OS is the driver setting, not an ioctl")
}
