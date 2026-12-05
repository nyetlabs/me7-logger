package kwp

import (
	"path/filepath"
	"runtime"
)

// FindUSBSerial returns the first FTDI/CH340-style K-line device path, or "".
func FindUSBSerial() string {
	var pats []string
	if runtime.GOOS == "darwin" {
		pats = []string{
			"/dev/cu.usbserial*",
			"/dev/cu.wchusbserial*",
			"/dev/cu.usbmodem*",
		}
	} else {
		pats = []string{"/dev/ttyUSB*", "/dev/ttyACM*"}
	}
	for _, pat := range pats {
		m, _ := filepath.Glob(pat)
		if len(m) > 0 {
			return m[0]
		}
	}
	return ""
}
