// Package ident reads the part, engine, and version. One tag-6 descriptor
// pair (length 12, then length 4 at pointer+0x20) wins when the image has
// exactly one. Otherwise Find walks for a 12-byte part, a 20-byte engine id
// (the .ecu keeps 16), and a 4-digit version. Hardware and software numbers
// are the 10-digit pair between file offsets 0x14000 and 0x1A000.
package ident

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"strings"
	"unicode"
)

// ID is the [Identification] block of an .ecu file.
type ID struct {
	HWNumber   string
	SWNumber   string
	PartNumber string
	SWVersion  string
	EngineID   string
}

var (
	partRE = regexp.MustCompile(`^[0-9A-Z]{3}[0-9]{6}[0-9A-Z]{0,3} *$`)
	pairRE = regexp.MustCompile(`(0\d{9}).{0,4}(1\d{9})`)
)

// RecordLen is the VAG part/engine/version ASCII block Find looks for.
const RecordLen = 36

// ParseRecord parses a 36-byte VAG ident record. ok is false when it does not match.
func ParseRecord(rec []byte) (ID, bool) {
	var id ID
	if len(rec) < RecordLen {
		return id, false
	}
	chunk := rec[:12]
	if chunk[0] == ' ' || !asciiPart(chunk) {
		return id, false
	}
	s := string(chunk)
	if !partRE.MatchString(s) {
		return id, false
	}
	eng := rec[12:32]
	if !printable(eng) {
		return id, false
	}
	e := string(eng)
	if !strings.Contains(e, "/") && !strings.Contains(e, "VT") {
		return id, false
	}
	ver := rec[32:36]
	if !digits(ver) {
		return id, false
	}
	return banner(rec), true
}

func banner(rec []byte) ID {
	return ID{
		PartNumber: string(rec[:12]),
		EngineID:   string(rec[12:28]),
		SWVersion:  string(rec[32:36]),
	}
}

// Offset is the file offset of the first VAG ident record, or -1.
func Offset(data []byte) int {
	for i := 0; i+RecordLen <= len(data); i++ {
		if _, ok := ParseRecord(data[i : i+RecordLen]); ok {
			return i
		}
	}
	return -1
}

// Find scans a flash image. Missing fields stay empty.
func Find(data []byte) ID {
	var id ID
	if d, ok := fromDescriptor(data); ok {
		id = d
	} else if off := Offset(data); off >= 0 {
		id, _ = ParseRecord(data[off : off+RecordLen])
	}
	lo, hi := 0x14000, 0x1A000
	if hi > len(data) {
		lo, hi = 0, len(data)
	}
	if lo < len(data) {
		if m := pairRE.FindSubmatch(data[lo:hi]); m != nil {
			id.HWNumber = string(m[1])
			id.SWNumber = string(m[2])
		}
	}
	return id
}

// fromDescriptor is the one tag-6 pair. A second pair is not a table.
func fromDescriptor(data []byte) (ID, bool) {
	var id ID
	n := 0
	for i := 0; i+12 <= len(data); i++ {
		if data[i] != 0x06 || data[i+1] != 0x0c || data[i+6] != 0x06 || data[i+7] != 0x04 {
			continue
		}
		ptr := binary.LittleEndian.Uint16(data[i+2:])
		page := binary.LittleEndian.Uint16(data[i+4:])
		if binary.LittleEndian.Uint16(data[i+8:]) != ptr+0x20 || binary.LittleEndian.Uint16(data[i+10:]) != page {
			continue
		}
		addr := uint32(page)<<14 | uint32(ptr)
		if addr < romBase || int(addr-romBase)+RecordLen > len(data) {
			continue
		}
		id = banner(data[addr-romBase:])
		if n++; n > 1 {
			return ID{}, false
		}
	}
	return id, n == 1
}

func asciiPart(b []byte) bool {
	for _, c := range b {
		if c != ' ' && !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

func printable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}

func digits(b []byte) bool {
	for _, c := range b {
		if !unicode.IsDigit(rune(c)) {
			return false
		}
	}
	return true
}

// romBase is the flash address me7sum subtracts to reach a file offset.
const romBase = 0x800000

// TableSW is the calibration id from a tag-0x60 ident table, the
// longest 0041 string me7sum keeps. A table that has no 0041 string
// yields its 1037 software number. An image with neither record uses
// the NUL-separated part and software number. Empty when none of
// those are present.
func TableSW(data []byte) string {
	if sw := tableFromScan(data); sw != "" {
		return sw
	}
	return nulSW(data)
}

func tableFromScan(data []byte) string {
	for off := 0x8000; off+6*6 < len(data); off += 2 {
		if !descRun(data, off) {
			continue
		}
		sw, part := walkTable(data, off)
		if part {
			return sw
		}
	}
	return ""
}

func descRun(data []byte, off int) bool {
	for i := 0; i < 6; i++ {
		at := off + i*6
		if at+6 > len(data) || data[at] != 0x60 {
			return false
		}
		if data[at+1] < 1 || data[at+1] > 32 {
			return false
		}
	}
	return true
}

func walkTable(data []byte, table int) (sw string, part bool) {
	var sw1037 string
	for i := 0; i < 24; i++ {
		at := table + i*6
		if at+6 > len(data) {
			break
		}
		if data[at] != 0x60 || data[at+1] == 0 {
			continue
		}
		ln := int(data[at+1])
		ptr := binary.LittleEndian.Uint16(data[at+2:])
		seg := binary.LittleEndian.Uint16(data[at+4:])
		addr := uint32(seg)<<14 | uint32(ptr)
		if addr <= romBase || int(addr)+ln > romBase+len(data) {
			continue
		}
		s := data[int(addr-romBase) : int(addr-romBase)+ln]
		if !printable(s) {
			continue
		}
		if ln == 10 && bytes.HasPrefix(s, []byte("0261")) && digits(s) {
			part = true
		}
		if id := calID(s); len(id) > len(sw) {
			sw = id
		}
		if sw1037 == "" && ln == 10 && bytes.HasPrefix(s, []byte("1037")) && digits(s) {
			sw1037 = string(s)
		}
	}
	if sw == "" {
		sw = sw1037
	}
	return sw, part
}

// calID is a 0041 calibration string. A shorter copy in the same table
// is a prefix of this one, so the longest is the id.
func calID(s []byte) string {
	if len(s) < 8 || !bytes.HasPrefix(s, []byte("0041")) {
		return ""
	}
	for _, c := range s {
		if c != ' ' && !digits([]byte{c}) && (c < 'A' || c > 'Z') {
			return ""
		}
	}
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		end--
	}
	if end < 8 {
		return ""
	}
	return string(s[:end])
}

// nulSW is the ME7.4 record: a 0261 part number, a NUL, then the 1037
// software number.
func nulSW(data []byte) string {
	key := []byte("0261")
	for i := 0; i+25 <= len(data); i++ {
		if !bytes.HasPrefix(data[i:], key) {
			continue
		}
		if !digits(data[i:i+10]) || data[i+10] != 0 {
			continue
		}
		sw := data[i+11 : i+21]
		if bytes.HasPrefix(sw, []byte("1037")) && digits(sw) && data[i+21] == 0 {
			return string(sw)
		}
	}
	return ""
}
