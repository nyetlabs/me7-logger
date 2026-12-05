package ident

import (
	"strings"
	"testing"
)

func TestFind(t *testing.T) {
	img := make([]byte, 0x17020)
	copy(img[0:12], []byte("8D0907551M  "))
	copy(img[12:32], []byte("2.7l V6/5VT         "))
	copy(img[32:36], []byte("0002"))
	copy(img[0x17000:], []byte("0261207143 1037360857"))
	id := Find(img)
	if strings.TrimSpace(id.PartNumber) != "8D0907551M" || id.SWVersion != "0002" {
		t.Fatalf("%+v", id)
	}
	if id.HWNumber != "0261207143" || id.SWNumber != "1037360857" {
		t.Fatalf("%+v", id)
	}
	if !strings.Contains(id.EngineID, "2.7l V6/5VT") {
		t.Fatalf("engine %q", id.EngineID)
	}
}

func TestFindDescriptorSkipsMask(t *testing.T) {
	// File 0x100 is CPU 0x800100: page 0x200, near 0x0100. Version sits at +0x20.
	img := make([]byte, 0x200)
	copy(img[0:36], []byte("0000000000000000//.--,+-,+,+    0000"))
	copy(img[0x100:0x100+36], []byte("07K906032AA NB R5 AT            8837"))
	// 06 0C ptr=0x0100 page=0x0200, 06 04 ptr=0x0120 page=0x0200
	copy(img[0x40:], []byte{0x06, 0x0c, 0x00, 0x01, 0x00, 0x02, 0x06, 0x04, 0x20, 0x01, 0x00, 0x02})
	id := Find(img)
	if strings.TrimSpace(id.PartNumber) != "07K906032AA" || id.SWVersion != "8837" || strings.TrimSpace(id.EngineID) != "NB R5 AT" {
		t.Fatalf("%+v", id)
	}
}

func TestFindEarlyNumbers(t *testing.T) {
	img := make([]byte, 0x1A000)
	copy(img[0x143D1:], []byte("02612061091037352738"))
	id := Find(img)
	if id.HWNumber != "0261206109" || id.SWNumber != "1037352738" {
		t.Fatalf("%+v", id)
	}
}
