package connect

import "testing"

func TestChooseGroups(t *testing.T) {
	// kwp11: 0x11 is KWP2000, 0x01 is KW1281.
	kwp11 := []Entry{
		{Address: 0x11, Key1: 0xEF, Key2: 0x8F, Complement: 0xEE},
		{Address: 0x33, Key1: 0x08, Key2: 0x08},
		{Address: 0x01, Key1: 0x01, Key2: 0x8A, KW1281: true},
	}
	p := Policy{Key1: 0xEF, Key2: 0x8F, Prefer: 0x11, Fallback: 0x01, Fast: []byte{0x01, 0x10}}
	got, ok := Choose(kwp11, p)
	if !ok || got != "SLOW-0x11" {
		t.Fatalf("%s %v", got, ok)
	}
	// kwp01: 0x01 is KWP2000, no 0x11.
	kwp01 := []Entry{{Address: 0x01, Key1: 0xEF, Key2: 0x8F, Complement: 0xFE}}
	got, ok = Choose(kwp01, p)
	if !ok || got != "SLOW-0x01" {
		t.Fatalf("%s %v", got, ok)
	}
	if _, ok := Choose([]Entry{{Address: 0x33, Key1: 0x08, Key2: 0x08}}, p); ok {
		t.Fatal("OBD-only table should not choose a connect mode")
	}
	if _, ok := FastTarget(0x01, p.Fast); !ok {
		t.Fatal("0x01")
	}
	if _, ok := FastTarget(0x33, p.Fast); ok {
		t.Fatal("0x33 is not a physical target")
	}
	if !DoubleSlowCapable(kwp11, p) {
		t.Fatal("kwp11 should be double-slow capable")
	}
	if DoubleSlowCapable(kwp01, p) {
		t.Fatal("kwp01 (KWP at 0x01, no KW1281) is not double-slow capable")
	}
}

func TestParseTable(t *testing.T) {
	row := make([]byte, 30)
	row[0] = 0x11
	row[1] = 0x55
	row[2] = 0xEF
	row[3] = 0x8F
	row[6] = 0xEE
	data := append(append([]byte{}, row...), row...)
	data[30] = 0x01
	data[32] = 0x01
	data[33] = 0x8A
	data[35] = 1
	ents := ParseTable(data, 0)
	if len(ents) != 2 || ents[0].Complement != 0xEE || !ents[1].KW1281 {
		t.Fatalf("%+v", ents)
	}
	c, ok := Choose(ents, Policy{Key1: 0xEF, Key2: 0x8F, Prefer: 0x11, Fallback: 0x01})
	if !ok || c != "SLOW-0x11" {
		t.Fatalf("%s %v", c, ok)
	}
}

func TestParseTable20(t *testing.T) {
	data := []byte{
		0x11, 0x55, 0xDF, 0x8F, 0x70, 0x00, 0xEE, 0x3C, 0x0A, 0x00, 0x1E, 0x32, 0x01, 0x3B, 0x00, 0x00, 0xD0, 0x1A, 0x82, 0x00,
		0x33, 0x55, 0x08, 0x08, 0xF7, 0x00, 0xCC, 0x3C, 0x05, 0x00, 0x19, 0x32, 0x01, 0x3B, 0x00, 0x00, 0x72, 0x19, 0x82, 0x00,
	}
	ents := ParseTable(data, 0)
	if len(ents) != 2 || ents[0].Key1 != 0xDF || ents[1].Address != 0x33 {
		t.Fatalf("%+v", ents)
	}
	p := Policy{Key1: 0xEF, Key1Alt: 0xDF, Key2: 0x8F, Prefer: 0x11, Fallback: 0x01}
	c, ok := Choose(ents, p)
	if !ok || c != "SLOW-0x11" {
		t.Fatalf("%s %v", c, ok)
	}
	if _, ok := Choose(ents, Policy{Key1: 0xEF, Key2: 0x8F, Prefer: 0x11, Fallback: 0x01}); ok {
		t.Fatal("DF 8F needs the alternate key")
	}
}
