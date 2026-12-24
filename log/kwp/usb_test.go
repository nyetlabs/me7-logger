package kwp

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.bug.st/serial/enumerator"
)

func TestIsUsableUSBPort(t *testing.T) {
	for _, tc := range []struct {
		name string
		ok   bool
	}{
		{"", false},
		{"/dev/cu.usbserial-A6000001", true},
		{"/dev/cu.wchusbserial1410", true},
		{"/dev/tty.usbserial-A6000001", false},
		{"/dev/ttyUSB0", true},
		{"/dev/ttyACM0", true},
		{"/dev/ttyS0", false},
		{"COM3", true},
	} {
		if got := IsUsableUSBPort(tc.name); got != tc.ok {
			t.Errorf("IsUsableUSBPort(%q) = %v; want %v", tc.name, got, tc.ok)
		}
	}
}

func TestListAndSelectUSB(t *testing.T) {
	ports := []*enumerator.PortDetails{
		{Name: "/dev/tty.usbserial-skip", IsUSB: true, VID: "0403", Product: "dial-in", SerialNumber: "X"},
		{Name: "/dev/cu.usbserial-B", IsUSB: true, VID: "0403", Product: "FT232", SerialNumber: "B"},
		{Name: "/dev/cu.wchusbserial0", IsUSB: true, VID: "1a86", Product: "CH340", SerialNumber: "C"},
		{Name: "/dev/cu.usbmodem1", IsUSB: true, VID: "2341", Product: "Arduino", SerialNumber: "A"},
		{Name: "/dev/cu.usbserial-A", IsUSB: true, VID: "0403", Manufacturer: "FTDI", SerialNumber: "A"},
		{Name: "/dev/cu.usbmodemOP", IsUSB: true, VID: "0403", PID: "CC4D", Product: "OpenPort 2.0", SerialNumber: "OP"},
		{Name: "/dev/cu.usbmodemSD", IsUSB: true, VID: "0403", PID: "CC4C", Product: "OpenPort 2.0", SerialNumber: "SD"},
		nil,
	}
	got := listUSBDevicesFrom(ports)
	if len(got) != 5 || got[0].Name != "/dev/cu.usbmodemOP" || got[0].Type != "OpenPort" ||
		got[1].Name != "/dev/cu.usbmodemSD" || !got[1].Storage ||
		got[2].Name != "/dev/cu.usbserial-A" || got[2].Type != "FTDI" || got[2].Description != "FTDI" ||
		got[3].Name != "/dev/cu.usbserial-B" || got[4].Type != "CH340" {
		t.Fatalf("%+v", got)
	}
	var buf bytes.Buffer
	WriteUSBDevices(&buf, got[2:3])
	if buf.String() != "0  FTDI  FTDI  A\n" {
		t.Errorf("write %q", buf.String())
	}

	one := []USBDevice{got[2]}
	two := []USBDevice{got[2], got[3]}
	idx, bad := 1, 9
	if name, _, err := selectUSBDevice(nil, nil); !errors.Is(err, ErrNoUSB) || name != "" {
		t.Errorf("empty: %q %v", name, err)
	}
	if name, _, err := selectUSBDevice(one, nil); err != nil || name != one[0].Name {
		t.Errorf("one: %q %v", name, err)
	}
	if name, _, err := selectUSBDevice(two, nil); err != nil || name != two[0].Name {
		t.Errorf("first: %q %v", name, err)
	}
	if name, _, err := selectUSBDevice(two, &idx); err != nil || name != two[1].Name {
		t.Errorf("idx: %q %v", name, err)
	}
	if _, devs, err := selectUSBDevice(two, &bad); err == nil || !strings.Contains(err.Error(), "usb index 9") || len(devs) != 2 {
		t.Errorf("bad: %v n=%d", err, len(devs))
	}
	if name, _, err := selectUSBDevice(got, nil); err != nil || name != got[0].Name {
		t.Errorf("openport first: %q %v", name, err)
	}
	if _, _, err := selectUSBDevice(got[1:2], nil); err == nil || !strings.Contains(err.Error(), "microSD") {
		t.Errorf("storage: %v", err)
	}

	t.Cleanup(SetUSBListPorts(func() ([]*enumerator.PortDetails, error) {
		return []*enumerator.PortDetails{{Name: "/dev/cu.usbserial-Z", IsUSB: true, VID: "0403", Product: "Z", SerialNumber: "Z"}}, nil
	}))
	if FindUSBSerial() != "/dev/cu.usbserial-Z" {
		t.Fatal("FindUSBSerial")
	}
}

func TestMergeOpenPortWindowsNodes(t *testing.T) {
	com := []USBDevice{{Type: "FTDI", Name: "COM6", Serial: "A"}}
	tactrix := USBDevice{Type: "OpenPort", Name: `\\?\USB#VID_0403&PID_CC4D#TAHJALXT#{6d1781b7-c987-4f6c-8d4f-1efc098bea67}`, Description: "OpenPort 2.0", Serial: "TAHJALXT"}
	usb := USBDevice{Type: "OpenPort", Name: `\\?\USB#VID_0403&PID_CC4D#TAHJALXT#{a5dcbf10-6530-11d2-901f-00c04fb951ed}`, Description: "OpenPort 2.0", Serial: "TAHJALXT"}
	got := mergeOpenPort(com, collapseOpenPort([]USBDevice{usb, tactrix}))
	if len(got) != 2 || got[0].Name != "COM6" || got[1].Name != tactrix.Name {
		t.Fatalf("%+v", got)
	}
	comOP := USBDevice{Type: "OpenPort", Name: "COM8", Serial: "TAHJALXT"}
	got = mergeOpenPort([]USBDevice{comOP}, []USBDevice{tactrix})
	if len(got) != 1 || got[0].Name != "COM8" {
		t.Fatalf("prefer COM: %+v", got)
	}
}

func TestOSPortDebugUSB(t *testing.T) {
	restore := SetUSBListPorts(func() ([]*enumerator.PortDetails, error) {
		return []*enumerator.PortDetails{
			{Name: "COM4", VID: "1A86", Product: "CH340"},
			{Name: "COM5", VID: "0403", Product: "FT232"},
		}, nil
	})
	defer restore()
	ch := &osPort{name: "COM4"}
	ft := &osPort{name: "COM5"}
	miss := &osPort{name: "COM9"}
	var lines []string
	log := func(level int, format string, args ...any) {
		lines = append(lines, fmt.Sprintf("%d "+format, append([]any{level}, args...)...))
	}
	ch.DebugUSB(log)
	ft.DebugUSB(log)
	miss.DebugUSB(log)
	want := []string{
		"0 usb COM4: CH340",
		"2 usb list: CH340 COM4; FTDI COM5",
		"0 usb COM5: FTDI",
		"2 usb list: CH340 COM4; FTDI COM5",
		"0 usb COM9: not an FTDI, CH340, or OpenPort",
		"2 usb list: CH340 COM4; FTDI COM5",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%q", lines)
	}
	restore()
	restore = SetUSBListPorts(func() ([]*enumerator.PortDetails, error) {
		return nil, errors.New("enum")
	})
	defer restore()
	bad := &osPort{name: "COM4"}
	lines = nil
	bad.DebugUSB(log)
	if len(lines) != 1 || lines[0] != "0 usb COM4: enum" {
		t.Fatalf("%q", lines)
	}
}
