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

// ErrNoUSB is returned when no FTDI, CH340, or OpenPort serial device is listed.
var ErrNoUSB = errors.New("no USB serial device")

// errOpenPortStorage is an OpenPort that enumerated as a disk (PID cc4c).
var errOpenPortStorage = errors.New("OpenPort enumerated as storage; remove the microSD card")

// USBDevice is one FTDI, CH340, or OpenPort serial node after filtering and sorting.
type USBDevice struct {
	Type, Name, Description, Serial string
	Storage                         bool
}

// defaultListPorts lists ports without active USB probing. A callback passed
// to GetDetailedPortsList opens every matching device (macOS USBDeviceOpen,
// Windows hub descriptor IOCTLs). usbType is the FTDI/CH340/OpenPort allowlist.
func defaultListPorts() ([]*enumerator.PortDetails, error) {
	return enumerator.GetDetailedPortsList()
}

var listPorts = defaultListPorts
var listOpenPort = listOpenPortNodes

// SetUSBListPorts replaces the port enumerator. Returns a restore func.
func SetUSBListPorts(fn func() ([]*enumerator.PortDetails, error)) (restore func()) {
	oldPorts, oldOpen := listPorts, listOpenPort
	listPorts = defaultListPorts
	listOpenPort = listOpenPortNodes
	if fn != nil {
		listPorts = fn
		listOpenPort = func() []USBDevice { return nil }
	}
	return func() { listPorts, listOpenPort = oldPorts, oldOpen }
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

func usbType(vid, pid string) string {
	vid, pid = strings.ToUpper(vid), strings.ToUpper(pid)
	if vid == "0403" && (pid == "CC4D" || pid == "CC4C") {
		return "OpenPort"
	}
	switch vid {
	case "0403":
		return "FTDI"
	case "1A86":
		return "CH340"
	default:
		return ""
	}
}

// ListUSBDevices returns FTDI, CH340, and OpenPort ports in stable Name order.
func ListUSBDevices() ([]USBDevice, error) {
	ports, err := listPorts()
	if err != nil {
		return nil, err
	}
	return mergeOpenPort(listUSBDevicesFrom(ports), listOpenPort()), nil
}

func listUSBDevicesFrom(ports []*enumerator.PortDetails) []USBDevice {
	var out []USBDevice
	for _, p := range ports {
		if p == nil || !IsUsableUSBPort(p.Name) {
			continue
		}
		typ := usbType(p.VID, p.PID)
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
		storage := typ == "OpenPort" && strings.EqualFold(p.PID, "CC4C")
		if storage && desc == p.Name {
			desc = "OpenPort 2.0 (remove the microSD card)"
		}
		out = append(out, USBDevice{Type: typ, Name: p.Name, Description: desc, Serial: p.SerialNumber, Storage: storage})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func openPortSerialName(name string) bool {
	return strings.HasPrefix(strings.ToUpper(name), "COM") || strings.HasPrefix(name, "/dev/")
}

func openPortRank(d USBDevice) int {
	if d.Storage {
		return 3
	}
	if openPortSerialName(d.Name) {
		return 0
	}
	if strings.Contains(strings.ToLower(d.Name), "6d1781b7") {
		return 1
	}
	return 2
}

func collapseOpenPort(devs []USBDevice) []USBDevice {
	best := map[string]int{}
	var out []USBDevice
	for _, d := range devs {
		if d.Type != "OpenPort" || d.Serial == "" {
			out = append(out, d)
			continue
		}
		key := strings.ToUpper(d.Serial)
		if i, ok := best[key]; ok {
			if openPortRank(d) < openPortRank(out[i]) {
				out[i] = d
			}
			continue
		}
		best[key] = len(out)
		out = append(out, d)
	}
	return out
}

func mergeOpenPort(devs, extra []USBDevice) []USBDevice {
	have := map[string]bool{}
	for _, d := range devs {
		if d.Type == "OpenPort" && d.Serial != "" {
			have[strings.ToUpper(d.Serial)] = true
		}
	}
	for _, e := range extra {
		if e.Serial != "" && have[strings.ToUpper(e.Serial)] {
			continue
		}
		if e.Serial != "" {
			have[strings.ToUpper(e.Serial)] = true
		}
		devs = append(devs, e)
	}
	sort.Slice(devs, func(i, j int) bool { return devs[i].Name < devs[j].Name })
	return collapseOpenPort(devs)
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
	case err != nil:
		fmt.Fprintln(w, err.Error())
	}
	WriteUSBDevices(w, devs)
}

// SelectUSBDevice picks a port path. index nil means the first device in
// Name order. On ErrNoUSB or a bad index, devices is the current list.
func SelectUSBDevice(index *int) (name string, devices []USBDevice, err error) {
	devices, err = ListUSBDevices()
	if err != nil {
		return "", nil, err
	}
	return selectUSBDevice(devices, index)
}

func usableUSB(devices []USBDevice) []USBDevice {
	var out []USBDevice
	for _, d := range devices {
		if !d.Storage {
			out = append(out, d)
		}
	}
	return out
}

func selectUSBDevice(devices []USBDevice, index *int) (string, []USBDevice, error) {
	if len(devices) == 0 {
		return "", devices, ErrNoUSB
	}
	if index != nil {
		if *index < 0 || *index >= len(devices) {
			return "", devices, fmt.Errorf("usb index %d is not in the list", *index)
		}
		if devices[*index].Storage {
			return "", devices, errOpenPortStorage
		}
		return devices[*index].Name, devices, nil
	}
	pick := usableUSB(devices)
	if len(pick) == 0 {
		return "", devices, errOpenPortStorage
	}
	return pick[0].Name, devices, nil
}

// FindUSBSerial returns the first listed FTDI, CH340, or OpenPort path, or "".
func FindUSBSerial() string {
	devs, err := ListUSBDevices()
	if err != nil {
		return ""
	}
	devs = usableUSB(devs)
	if len(devs) == 0 {
		return ""
	}
	return devs[0].Name
}
