package kwp

import (
	"bytes"
	"errors"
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
		nil,
	}
	got := listUSBDevicesFrom(ports)
	if len(got) != 3 || got[0].Name != "/dev/cu.usbserial-A" || got[0].Type != "FTDI" || got[0].Description != "FTDI" ||
		got[1].Name != "/dev/cu.usbserial-B" || got[2].Type != "CH340" {
		t.Fatalf("%+v", got)
	}
	var buf bytes.Buffer
	WriteUSBDevices(&buf, got[:1])
	if buf.String() != "0  FTDI  FTDI  A\n" {
		t.Errorf("write %q", buf.String())
	}

	one := got[:1]
	two := got[:2]
	idx, bad := 1, 9
	if name, _, err := selectUSBDevice(nil, nil); !errors.Is(err, ErrNoUSB) || name != "" {
		t.Errorf("empty: %q %v", name, err)
	}
	if name, _, err := selectUSBDevice(one, nil); err != nil || name != got[0].Name {
		t.Errorf("one: %q %v", name, err)
	}
	if name, _, err := selectUSBDevice(two, nil); !errors.Is(err, ErrManyUSB) || name != "" {
		t.Errorf("many: %q %v", name, err)
	}
	if name, _, err := selectUSBDevice(two, &idx); err != nil || name != got[1].Name {
		t.Errorf("idx: %q %v", name, err)
	}
	if _, devs, err := selectUSBDevice(two, &bad); err == nil || !strings.Contains(err.Error(), "usb index 9") || len(devs) != 2 {
		t.Errorf("bad: %v n=%d", err, len(devs))
	}

	t.Cleanup(SetUSBListPorts(func() ([]*enumerator.PortDetails, error) {
		return []*enumerator.PortDetails{{Name: "/dev/cu.usbserial-Z", IsUSB: true, VID: "0403", Product: "Z", SerialNumber: "Z"}}, nil
	}))
	if FindUSBSerial() != "/dev/cu.usbserial-Z" {
		t.Fatal("FindUSBSerial")
	}
}
