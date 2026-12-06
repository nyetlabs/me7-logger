package kwp

import (
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"go.bug.st/serial/enumerator"
)

// ErrNoUSB is returned when no FTDI/CH340 serial device is listed.
var ErrNoUSB = errors.New("no USB serial device")

// ErrManyUSB is returned when more than one device is listed and no index was given.
var ErrManyUSB = errors.New("more than one USB serial device; pass --usb N")

// USBDevice is one FTDI or CH340 serial node after filtering and sorting.
type USBDevice struct {
	Type, Name, Description, Serial string
}

// defaultListPorts lists ports without active USB probing. A callback passed
// to GetDetailedPortsList opens every matching device (macOS USBDeviceOpen,
// Windows hub descriptor IOCTLs). usbType is the FTDI/CH340 allowlist.
func defaultListPorts() ([]*enumerator.PortDetails, error) {
	return enumerator.GetDetailedPortsList()
}

var listPorts = defaultListPorts

// SetUSBListPorts replaces the port enumerator. Returns a restore func.
func SetUSBListPorts(fn func() ([]*enumerator.PortDetails, error)) (restore func()) {
	old := listPorts
	listPorts = defaultListPorts
	if fn != nil {
		listPorts = fn
	}
	return func() { listPorts = old }
}

// IsUsableUSBPort reports whether name is a callout / ttyUSB / ttyACM / COM node
// (ecuflash UsbSerialDeviceMapping.IsUsablePort).
func IsUsableUSBPort(name string) bool {
	if name == "" {
		return false
	}
	base := path.Base(name)
	if strings.HasPrefix(base, "tty.") {
		return false
	}
	if !strings.HasPrefix(name, "/dev/") {
		return true
	}
	return strings.HasPrefix(base, "cu.") ||
		strings.HasPrefix(base, "ttyUSB") ||
		strings.HasPrefix(base, "ttyACM")
}

func usbType(vid string) string {
	switch strings.ToUpper(vid) {
	case "0403":
		return "FTDI"
	case "1A86":
		return "CH340"
	default:
		return ""
	}
}

// ListUSBDevices returns FTDI/CH340 ports in stable Name order.
func ListUSBDevices() ([]USBDevice, error) {
	ports, err := listPorts()
	if err != nil {
		return nil, err
	}
	return listUSBDevicesFrom(ports), nil
}

func listUSBDevicesFrom(ports []*enumerator.PortDetails) []USBDevice {
	var out []USBDevice
	for _, p := range ports {
		if p == nil || !IsUsableUSBPort(p.Name) {
			continue
		}
		typ := usbType(p.VID)
		if typ == "" {
			continue
		}
		desc := p.Name
		if p.Manufacturer != "" {
			desc = p.Manufacturer
		}
		if p.Product != "" {
			desc = p.Product
		}
		out = append(out, USBDevice{Type: typ, Name: p.Name, Description: desc, Serial: p.SerialNumber})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// WriteUSBDevices writes ecuflash-style inventory lines.
func WriteUSBDevices(w io.Writer, devs []USBDevice) {
	for i, d := range devs {
		fmt.Fprintf(w, "%d  %s  %s  %s\n", i, d.Type, d.Description, d.Serial)
	}
}

// ReportUSBSelect prints the ecuflash-style error line and optional device list.
func ReportUSBSelect(w io.Writer, err error, devs []USBDevice) {
	switch {
	case errors.Is(err, ErrNoUSB):
		fmt.Fprintln(w, "No USB serial device.")
	case errors.Is(err, ErrManyUSB):
		fmt.Fprintln(w, "More than one USB serial device. Pass --usb N.")
	case err != nil:
		fmt.Fprintln(w, err.Error())
	}
	WriteUSBDevices(w, devs)
}

// SelectUSBDevice picks a port path. index nil means use the sole device.
// On ErrNoUSB / ErrManyUSB / bad index, devices is the current list for printing.
func SelectUSBDevice(index *int) (name string, devices []USBDevice, err error) {
	devices, err = ListUSBDevices()
	if err != nil {
		return "", nil, err
	}
	return selectUSBDevice(devices, index)
}

func selectUSBDevice(devices []USBDevice, index *int) (string, []USBDevice, error) {
	if len(devices) == 0 {
		return "", devices, ErrNoUSB
	}
	if index != nil {
		if *index < 0 || *index >= len(devices) {
			return "", devices, fmt.Errorf("usb index %d is not in the list", *index)
		}
		return devices[*index].Name, devices, nil
	}
	if len(devices) == 1 {
		return devices[0].Name, devices, nil
	}
	return "", devices, ErrManyUSB
}

// FindUSBSerial returns the first listed FTDI/CH340 path, or "".
func FindUSBSerial() string {
	devs, err := ListUSBDevices()
	if err != nil || len(devs) == 0 {
		return ""
	}
	return devs[0].Name
}
