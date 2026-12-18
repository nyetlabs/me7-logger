package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"go.bug.st/serial/enumerator"

	"go.nyet.org/me7-logger/log/kwp"
)

func TestLiveRejectsStdout(t *testing.T) {
	err := run([]string{"-R", "-o", "-", "x.cfg"})
	if err == nil || !strings.Contains(err.Error(), "-R and -o -") {
		t.Fatal(err)
	}
}

func TestResolvePort(t *testing.T) {
	t.Cleanup(kwp.SetUSBListPorts(func() ([]*enumerator.PortDetails, error) {
		return []*enumerator.PortDetails{
			{Name: "/dev/cu.usbserial-A", IsUSB: true, VID: "0403", Product: "A", SerialNumber: "A"},
			{Name: "/dev/cu.usbserial-B", IsUSB: true, VID: "0403", Product: "B", SerialNumber: "B"},
		}, nil
	}))
	var stderr bytes.Buffer
	if _, err := resolvePort("", nil, &stderr); !errors.Is(err, errAlreadyReported) {
		t.Fatalf("many: %v", err)
	}
	if !strings.Contains(stderr.String(), "More than one") || !strings.Contains(stderr.String(), "0  FTDI") {
		t.Fatalf("stderr=%q", stderr.String())
	}

	idx := 1
	name, err := resolvePort("", &idx, io.Discard)
	if err != nil || name != "/dev/cu.usbserial-B" {
		t.Fatalf("usb 1: %q %v", name, err)
	}
	name, err = resolvePort("/dev/explicit", &idx, io.Discard)
	if err != nil || name != "/dev/explicit" {
		t.Fatalf("-p override: %q %v", name, err)
	}
}

func TestParseSession(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    byte
		wantErr bool
	}{
		{"", 0, false},
		{"0x86", 0x86, false},
		{"134", 134, false},
		{"0x100", 0, true},
		{"nope", 0, true},
	} {
		got, err := parseSession(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("parseSession(%q) = %#x, %v; want %#x, err=%v", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}
