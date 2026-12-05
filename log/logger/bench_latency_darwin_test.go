//go:build darwin

package logger

import (
	"fmt"
	"time"

	"go.nyet.org/me7-logger/log/kwp"
)

func applyBenchLatency(p kwp.Port, d time.Duration) error {
	s, ok := p.(interface{ SetLatency(time.Duration) error })
	if !ok {
		return fmt.Errorf("port has no SetLatency")
	}
	return s.SetLatency(d)
}
