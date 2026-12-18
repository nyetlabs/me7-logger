package kwp

import "testing"

func TestScalingOptions(t *testing.T) {
	got := ScalingOptions([]byte{0x02, 0x92, 0x02, 0x94, 0x03, 0x9B, 0x61, 0xFF, 0x02, 0x9C})
	want := []byte{0x92, 0x94, 0x9B}
	if string(got) != string(want) {
		t.Fatalf("% X", got)
	}
	// A record that would run past the payload is not an option.
	if got := ScalingOptions([]byte{0x02, 0x92, 0x04, 0x94}); string(got) != string([]byte{0x92}) {
		t.Fatalf("short % X", got)
	}
	if ScalingOptions([]byte{0xFF}) != nil || ScalingOptions(nil) != nil {
		t.Fatal("empty")
	}
}

func TestIdentText(t *testing.T) {
	for _, tc := range []struct {
		opt  byte
		raw  []byte
		want string
	}{
		{0x94, []byte{0x10, 0x37, 0x35, 0x81, 0x34}, "1037358134 (BCD)"},
		{0x92, []byte{0x12, 0x68, 0x30, 0x12, 0x15}, "1268301215 (BCD)"},
		{0x92, []byte{0x12, 0x6A, 0x30}, "12 6A 30"},
		{0x93, []byte("0261204258\x00"), "0261204258"},
		{0x9D, []byte(" D02"), "D02"},
		{0x9B, []byte("8D0907558M   D01k\x18"), "8D0907558M   D01"},
		{0x9C, []byte{0x00, 0x15, 0xBA, 0x00}, "00 15 BA 00"},
	} {
		if got := IdentText(tc.opt, tc.raw); got != tc.want {
			t.Fatalf("0x%02X %q want %q", tc.opt, got, tc.want)
		}
	}
	if IdentLine(0x9C, "00 15 BA 00") != "0x9C Flash Status: 00 15 BA 00" {
		t.Fatal(IdentLine(0x9C, "00 15 BA 00"))
	}
}
