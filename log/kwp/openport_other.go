//go:build !windows

package kwp

func listOpenPortNodes() []USBDevice { return nil }

func openOpenPortIO(name string) (opIO, error) {
	return openOpenPortSerial(name)
}
