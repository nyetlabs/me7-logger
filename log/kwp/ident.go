package kwp

import (
	"fmt"
	"strings"
)

// ScalingOptions is the identification options in a 1A 81 table, in table
// order. Each record starts with its length. The option is the next byte.
// A 0xFF length, a zero length, or a record past the payload ends the table.
func ScalingOptions(table []byte) []byte {
	var opts []byte
	for i := 0; i < len(table); {
		n := int(table[i])
		if n == 0 || n == 0xFF || i+n > len(table) {
			break
		}
		if n >= 2 {
			opts = append(opts, table[i+1])
		}
		i += n
	}
	return opts
}

// IdentText is the printable value of one 1A payload.
func IdentText(option byte, raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	switch option {
	case 0x9B:
		return calibrationText(raw)
	case 0x9C:
		return hexBytes(raw)
	}
	end := len(raw)
	for end > 0 && (raw[end-1] == 0x00 || raw[end-1] == 0xFF || raw[end-1] == ' ') {
		end--
	}
	start := 0
	for start < end && (raw[start] == 0x00 || raw[start] == ' ') {
		start++
	}
	for i := start; i < end; i++ {
		if raw[i] < 0x20 || raw[i] >= 0x7F {
			return hexOrBcd(raw)
		}
	}
	if start == end {
		return hexOrBcd(raw)
	}
	return string(raw[start:end])
}

// IdentLine is one comment for an option that is not a CSV ident field.
func IdentLine(option byte, text string) string {
	return fmt.Sprintf("0x%02X %s: %s", option, optionName(option), text)
}

func optionName(option byte) string {
	if name, ok := optionNames[option]; ok {
		return name
	}
	return "option"
}

var optionNames = map[byte]string{
	0x80: "ECU Identification Data Table",
	0x81: "ECU Identification Scaling Table",
	0x87: "Vehicle Manufacturer Spare Part Number",
	0x88: "Vehicle Manufacturer ECU Software Number",
	0x89: "Vehicle Manufacturer ECU Software Version Number",
	0x8A: "System Supplier",
	0x8B: "ECU Manufacturing Date",
	0x8C: "ECU Serial Number",
	0x90: "Vehicle Identification Number",
	0x91: "Vehicle Manufacturer ECU Hardware Number",
	0x92: "System Supplier ECU Hardware Number",
	0x93: "System Supplier ECU Hardware Version Number",
	0x94: "System Supplier ECU Software Number",
	0x95: "System Supplier ECU Software Version Number",
	0x96: "Exhaust Regulation or Type Approval Number",
	0x97: "System Name or Engine Type",
	0x98: "Repair Shop Code or Tester Serial Number",
	0x99: "Programming Date",
	0x9A: "Calibration Repair Shop Code or Calibration Equipment Serial Number",
	0x9B: "Calibration Identifier",
	0x9C: "Flash Status",
	0x9D: "ECU Installation Date",
}

func calibrationText(data []byte) string {
	end := 0
	for end < len(data) && isCalChar(data[end]) {
		end++
	}
	text := strings.TrimSpace(string(data[:end]))
	space := strings.IndexByte(text, ' ')
	if space < 0 {
		return text
	}
	token := space
	for token < len(text) && text[token] == ' ' {
		token++
	}
	stop := token
	for stop < len(text) && text[stop] != ' ' {
		stop++
	}
	if stop > token+2 && isLetter(text[token]) && isLetter(text[stop-1]) && allDigits(text[token+1:stop-1]) {
		stop--
	}
	return text[:stop]
}

func isCalChar(c byte) bool {
	return isLetter(c) || (c >= '0' && c <= '9') || c == ' '
}

func isLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func hexOrBcd(data []byte) string {
	if text, ok := tryBCD(data); ok {
		return text
	}
	return hexBytes(data)
}

func tryBCD(data []byte) (string, bool) {
	var b strings.Builder
	b.Grow(len(data)*2 + 6)
	for _, v := range data {
		hi, lo := v>>4, v&0x0F
		if hi > 9 || lo > 9 {
			return "", false
		}
		b.WriteByte('0' + hi)
		b.WriteByte('0' + lo)
	}
	b.WriteString(" (BCD)")
	return b.String(), true
}

func hexBytes(data []byte) string {
	var b strings.Builder
	for i, v := range data {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%02X", v)
	}
	return b.String()
}
