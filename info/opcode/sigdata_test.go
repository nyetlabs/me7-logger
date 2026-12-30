package opcode

import (
	"slices"
	"testing"
)

func TestParseSigsJoinsLists(t *testing.T) {
	doc, err := ParseSigs(
		[]byte("calls:\n  \"13\": {'0': '0x1', '402': '0x0', '602': '0x2'}\nsignatures:\n- {name: ram, size: 1, pattern: AA}\n"),
		[]byte("mapsigs:\n- {name: flash, pattern: AABB, at: 0}\n"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Rows) != 1 || doc.Rows[0].Name != "ram" || len(doc.Maps) != 1 || doc.Maps[0].Name != "flash" {
		t.Fatalf("rows %+v maps %+v", doc.Rows, doc.Maps)
	}
	if _, ok := doc.Calls["13"]; !ok {
		t.Fatal("call slot dropped")
	}
	if _, err := ParseSigs(
		[]byte("calls:\n  \"13\": {'0': '0x1', '402': '0x0', '602': '0x2'}\n"),
		[]byte("calls:\n  \"13\": {'0': '0x3', '402': '0x0', '602': '0x4'}\n"),
	); err == nil {
		t.Fatal("accepted a call slot twice")
	}
}

func TestParseSigRequiresName(t *testing.T) {
	if _, err := ParseSigs([]byte("signatures:\n- size: 1\n  pattern: AA\n")); err == nil {
		t.Fatal("accepted a row without a name")
	}
}

func TestApplySigSkipsMissingEmbed(t *testing.T) {
	img := make([]byte, 0x4200)
	doc, err := ParseSigs([]byte("signatures:\n- name: got\n  size: 1\n  pattern: \"F2FXxxxx{rk_w:F2FX}1BXX\"\n  at: 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ApplySigs(img, StandardDPP, nil, doc) != nil {
		t.Fatal("a missing embedded name stored a row")
	}
}

func TestApplySigAfterWindow(t *testing.T) {
	// rk_w is 0x380100, so {rk_w:F2FX} is F2FX0081.
	// The follow-up row starts after that hit and stops at DB00.
	body := []byte(`
signatures:
- name: first
  size: 1
  pattern: "F2FXXXXX{rk_w:F2FX}1BXX"
  at: 2
- name: second
  size: 1
  after: first
  pattern: "F6FXXXXX"
  at: 2
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	copy(img[0x4000:], []byte{
		0xF2, 0xF4, 0x02, 0x81, 0xF2, 0xF4, 0x00, 0x81, 0x1B, 0x00,
		0xF6, 0xF4, 0x04, 0x81,
		0xDB, 0x00,
		0xF6, 0xF4, 0x06, 0x81,
	})
	got := ApplySigs(img, StandardDPP, map[string]uint32{"rk_w": 0x380100}, doc)
	var first, second Named
	for _, h := range got {
		switch h.Name {
		case "first":
			first = h
		case "second":
			second = h
		}
	}
	if first.Addr != 0x380102 || first.Size != 1 || second.Addr != 0x380104 || second.Size != 1 {
		t.Fatalf("%v", got)
	}
}

func TestApplySigSteps(t *testing.T) {
	body := []byte(`
signatures:
- name: got
  size: 1
  at: 2
  steps:
  - pattern: "11XX"
  - pattern: "22XX"
    skip: 4
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	copy(img[0x4000:], []byte{0x11, 0x00, 0x00, 0x00, 0x22, 0x00, 0x02, 0x81})
	got := ApplySigs(img, StandardDPP, nil, doc)
	if len(got) != 1 || got[0].Name != "got" || got[0].Addr != 0x380102 {
		t.Fatalf("%v", got)
	}
}

func TestApplySigSlot(t *testing.T) {
	body := []byte(`
calls:
  "1":
    "0": "0x1234"
    "402": "0x0000"
    "602": "0x0000"
signatures:
- name: got
  size: 1
  pattern: "{slot:1}"
  at: 6
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	copy(img[0x4000:], []byte{0xDA, 0x00, 0x34, 0x12, 0xF2, 0xF0, 0x02, 0x81})
	got := ApplySigs(img, StandardDPP, nil, doc)
	if len(got) != 1 || got[0].Addr != 0x380102 {
		t.Fatalf("%v", got)
	}
}

func TestApplySigSingle(t *testing.T) {
	doc, err := ParseSigs([]byte("signatures:\n- name: got\n  size: 1\n  pattern: CCDD\n  single: true\n  at: 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	copy(img[0x4000:], []byte{0xCC, 0xDD, 0x02, 0x81})
	copy(img[0x4010:], []byte{0xCC, 0xDD, 0x04, 0x81})
	if ApplySigs(img, StandardDPP, nil, doc) != nil {
		t.Fatal("a second copy stored a row")
	}
}

func TestApplySigPatternList(t *testing.T) {
	if _, err := ParseSigs([]byte("signatures:\n- name: got\n  size: 1\n  pattern: []\n")); err == nil {
		t.Fatal("accepted an empty pattern list")
	}
	body := []byte(`
signatures:
- name: got
  size: 1
  single: true
  at: 2
  pattern:
  - "AABB"
  - "CCDD"
- name: next
  size: 1
  after: got
  pattern: "EEFF"
  at: 2
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	// AABB is two copies, so that string is skipped. CCDD is the hit.
	// The EEFF before DB00 is in an earlier window.
	copy(img[0x4000:], []byte{
		0xAA, 0xBB, 0x02, 0x81,
		0xAA, 0xBB, 0x04, 0x81,
		0xEE, 0xFF, 0x0A, 0x81,
		0xDB, 0x00,
		0xCC, 0xDD, 0x06, 0x81,
		0xEE, 0xFF, 0x08, 0x81,
		0xDB, 0x00,
	})
	got := ApplySigs(img, StandardDPP, nil, doc)
	have := map[string]uint32{}
	for _, h := range got {
		have[h.Name] = h.Addr
	}
	if have["got"] != 0x380106 || have["next"] != 0x380108 {
		t.Fatalf("%v", got)
	}
}

func TestApplySigNegativeAt(t *testing.T) {
	doc, err := ParseSigs([]byte("signatures:\n- name: got\n  size: 2\n  pattern: CCDD\n  at: -4\n"))
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	copy(img[0x4000:], []byte{0x02, 0x81, 0xAA, 0xBB, 0xCC, 0xDD})
	got := ApplySigs(img, StandardDPP, nil, doc)
	if len(got) != 1 || got[0].Addr != 0x380102 || got[0].Size != 2 {
		t.Fatalf("%v", got)
	}
}

func TestApplySigAdd(t *testing.T) {
	body := []byte(`
signatures:
- name: base
  size: 1
  pattern: "F2F40081"
  at: 2
  also:
  - name: next
    size: 1
    add: 1
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	copy(img[0x4000:], []byte{0xF2, 0xF4, 0x00, 0x81})
	got := ApplySigs(img, StandardDPP, nil, doc)
	have := map[string]uint32{}
	for _, h := range got {
		have[h.Name] = h.Addr
	}
	if have["base"] != 0x380100 || have["next"] != 0x380101 {
		t.Fatalf("%v", got)
	}
}

func TestMapSigPatternAndAnchor(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  pattern: "D74000020000XXXX"
  at: 6
- name: NEXT
  anchor: BASE
  add: 2
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img, []byte{0xD7, 0x40, 0x00, 0x02, 0x00, 0x00, 0x10, 0x00})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	have := map[string]uint32{}
	for _, h := range got {
		have[h.Name] = h.Addr
	}
	if have["BASE"] != 0x800010 || have["NEXT"] != 0x800012 {
		t.Fatalf("%+v", got)
	}
	if got[0].Site != 0x800000 || got[0].SiteN == 0 {
		t.Fatalf("site %+v", got[0])
	}
	img[16] = 0xD7
	copy(img[16:], []byte{0xD7, 0x40, 0x00, 0x02, 0x00, 0x00, 0x10, 0x00})
	if MapAddrs(img, StandardDPP, doc.Maps) != nil {
		t.Fatal("a second copy of the window stored a map")
	}
	list, err := ParseSigs([]byte("mapsigs:\n- {name: BASE, pattern: [AAAA00000000XXXX, D74000020000XXXX], at: 6, cols: 4}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Maps) != 2 || list.Maps[1].Pattern != "D74000020000XXXX" || list.Maps[1].Cols != 4 {
		t.Fatalf("pattern list %+v", list.Maps)
	}
}

func TestMapSigAlsoAndBitmask(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  pattern: "D7400002[00/F0]XXXXXX"
  at: 6
  add: 1
  also:
  - name: NEXT
    add: 3
  - name: SAME
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img, []byte{0xD7, 0x40, 0x00, 0x02, 0x0C, 0x00, 0x10, 0x00})
	have := map[string]uint32{}
	header := map[string]uint32{}
	for _, h := range MapAddrs(img, StandardDPP, doc.Maps) {
		have[h.Name], header[h.Name] = h.Addr, h.Header
	}
	if have["BASE"] != 0x800011 || have["NEXT"] != 0x800013 || have["SAME"] != 0x800010 {
		t.Fatalf("%v", have)
	}
	if header["BASE"] != 0x800010 || header["NEXT"] != 0 {
		t.Fatalf("an also copy has the first name's pointer as its header: %v", header)
	}
	img[4] = 0x1C
	if MapAddrs(img, StandardDPP, doc.Maps) != nil {
		t.Fatal("a masked bit that differs matched")
	}
	for _, p := range []string{"[0F/F0]", "[00/F0", "AA[1/FF]"} {
		if _, _, ok := compilePat(p); ok {
			t.Fatalf("%s compiled", p)
		}
	}
}

func TestMapSigLaterRowFillsAMiss(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  pattern: "D74000020000XXXX"
  at: 6
- name: BASE
  pattern: "D7400002AABBXXXX"
  at: 6
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img[8:], []byte{0xD7, 0x40, 0x00, 0x02, 0xAA, 0xBB, 0x10, 0x00})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Name != "BASE" || got[0].Addr != 0x800010 {
		t.Fatalf("%+v", got)
	}
}

func TestMapSigCodeBeforeTables(t *testing.T) {
	doc, err := ParseSigs([]byte(`
mapsigs:
- {name: CLS, anchor: base, index: tab, code: '1234'}
- {name: base, from: "0x800000", open: "AABB", pattern: "AABBXXXX0002", far: true, count: "46F4XXXX"}
- {name: tab, pattern: "CCDDXXXX0002", far: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x100)
	copy(img[4:], []byte{0xDB, 0x00, 0xAA, 0xBB, 0x40, 0x00, 0x00, 0x02, 0x46, 0xF4, 0x02, 0x00, 0xDB, 0x00, 0xCC, 0xDD, 0x80, 0x00, 0x00, 0x02})
	img[0x90], img[0x91] = 0x34, 0x12
	if got := MapAddrs(img, StandardDPP, doc.Maps); len(got) != 1 || got[0].Name != "CLS" || got[0].Addr != 0x800042 {
		t.Fatalf("%+v", got)
	}
}

func TestGuessFilter(t *testing.T) {
	doc, err := ParseSigs([]byte(`
mapsigs:
- {name: KEEP, pattern: "CCDDXXXX0002", far: true}
- {name: OFF, anchor: KEEP, add: 2}
`), []byte(`
mapsigs:
- {name: OWN, from: "0x800000", open: "CCDD", pattern: "CCDDXXXX0002", far: true, add: 8, cols: 2, count: "46F4XXXX", also: [{name: ALSO, add: 1}]}
- {name: OWN, pattern: "EEFFXXXX0002", far: true}
- {name: CODE, anchor: OWN, index: AX, code: '1234'}
- {name: tab, pattern: "1122", table: true}
- {name: DATA, anchor: tab, add: 0}
- {name: DTC, anchor: OWN, index: tab, code: '5678'}
- {name: axis, pattern: "3344", table: true}
- {name: TWICE, from: "0x800000", open: "AABB", pattern: "AABBXXXX0002", far: true}
- {name: AX, pattern: "EEFFXXXX0002", far: true, cols: 2, xtable: axis}
`), []byte(`
mapsigs:
- {name: OWN, pattern: "EEFFXXXX0002", far: true}
- {name: FAR, pattern: "CCDDXXXX0002", far: true, add: 7, cols: 2}
- {name: BACK, pattern: "CCDDXXXX0002", far: true, add: -1}
- {name: NEAR, pattern: "CCDDXXXX0002", far: true, add: 6, cols: 2}
- {name: SPLIT, pattern: "CCDDXXXX0002", far: true}
- {name: SAME, pattern: "CCDDXXXX0002", far: true}
`), []byte(`
mapsigs:
- {name: FAR, pattern: "CCDDXXXX0002", far: true, add: 7, cols: 2}
- {name: BACK, pattern: "CCDDXXXX0002", far: true, add: -1}
- {name: NEAR, pattern: "CCDDXXXX0002", far: true, add: 6, cols: 2}
- {name: SPLIT, pattern: "EEFFXXXX0002", far: true}
- {name: SAME, pattern: "CCDDXXXX0002", far: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x100)
	copy(img[4:], []byte{0xDB, 0x00, 0xAA, 0xBB, 0x40, 0, 0, 2, 0xAA, 0xBB, 0x40, 0, 0, 2, 0xDB, 0x00,
		0xCC, 0xDD, 0x80, 0, 0, 2, 0xEE, 0xFF, 0xC0, 0, 0, 2, 0x11, 0x22, 0x33, 0x44, 0x46, 0xF4, 1, 0, 0x78, 0x56, 0xDB, 0x00})
	img[0xC8], img[0xC9] = 0x34, 0x12
	rows := GuessFilter(doc.Maps, 4, func(p int) (bool, bool) { return p > 0, p > 1 })
	var got []string
	for _, h := range MapAddrs(img, StandardDPP, rows) {
		got = append(got, h.Name)
	}
	if want := []string{"KEEP", "OWN", "AX", "NEAR", "SAME", "CODE", "OFF"}; !slices.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

func TestMapSigRamWord(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  pattern: "D74000020000XXXX"
  at: 6
  xat: 10
  yat: 14
- name: NEXT
  anchor: BASE
  add: 2
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img, []byte{
		0xD7, 0x40, 0x00, 0x02, 0x00, 0x00, 0x10, 0x00,
		0xF2, 0xF4, 0x68, 0x8F,
		0xF2, 0xF5, 0x66, 0x8F,
	})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 2 || got[0].Addr != 0x800010 || got[0].XRam != 0x8F68 || got[0].YRam != 0x8F66 {
		t.Fatalf("base %+v", got)
	}
	if got[1].Addr != 0x800012 || got[1].XRam != 0x8F68 || got[1].YRam != 0x8F66 {
		t.Fatalf("anchor %+v", got[1])
	}
}

func TestMapSigAbsent(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  absent: "FFFF"
  pattern: "D7400002AABBXXXX"
  at: 6
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img, []byte{0xFF, 0xFF})
	copy(img[8:], []byte{0xD7, 0x40, 0x00, 0x02, 0xAA, 0xBB, 0x10, 0x00})
	if got := MapAddrs(img, StandardDPP, doc.Maps); len(got) != 0 {
		t.Fatalf("absent hit %+v", got)
	}
	img[0], img[1] = 0, 0
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Name != "BASE" || got[0].Addr != 0x800010 {
		t.Fatalf("%+v", got)
	}
}

func TestMapSigHdr(t *testing.T) {
	doc, err := ParseSigs([]byte(`
mapsigs:
- {name: BASE, pattern: "D7400002AABBXXXX", at: 6, cols: 2, hdr: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img[8:], []byte{0xD7, 0x40, 0x00, 0x02, 0xAA, 0xBB, 0x18, 0x00})
	if got := MapAddrs(img, StandardDPP, doc.Maps); len(got) != 0 {
		t.Fatalf("no header %+v", got)
	}
	img[0x18-3] = 2
	if got := MapAddrs(img, StandardDPP, doc.Maps); len(got) != 1 || got[0].Addr != 0x800018 {
		t.Fatalf("%+v", got)
	}
}

func TestMapSigPackedHdr(t *testing.T) {
	doc, err := ParseSigs([]byte(`
mapsigs:
- {name: BASE, pattern: "D7400002AABBXXXX", at: 6, hdr: true, xbits: 16, ybits: 16}
- {name: BASE, pattern: "D7400002AABBXXXX", at: 6, add: 2}
`))
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 64)
	copy(img, []byte{0xD7, 0x40, 0x00, 0x02, 0xAA, 0xBB, 0x10, 0x00})
	copy(img[0x10:], []byte{2, 0, 3, 0, 5, 0, 6, 0, 1, 0, 2, 0, 3, 0})
	if got := MapAddrs(img, StandardDPP, doc.Maps); len(got) != 1 || got[0].Addr != 0x80001E || got[0].Rows != 2 || got[0].Cols != 3 {
		t.Fatalf("%+v", got)
	}
	img[0x1C] = 2
	if got := MapAddrs(img, StandardDPP, doc.Maps); len(got) != 1 || got[0].Addr != 0x800012 {
		t.Fatalf("flat axis %+v", got)
	}
}

func TestMapSigAnchorAbsent(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  pattern: "D7400002AABBXXXX"
  at: 6
- name: NEXT
  anchor: BASE
  add: 2
  absent: "FFFF"
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img, []byte{0xFF, 0xFF})
	copy(img[8:], []byte{0xD7, 0x40, 0x00, 0x02, 0xAA, 0xBB, 0x10, 0x00})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Name != "BASE" {
		t.Fatalf("absent anchor %+v", got)
	}
	img[0], img[1] = 0, 0
	got = MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 2 || got[1].Name != "NEXT" || got[1].Addr != 0x800012 {
		t.Fatalf("%+v", got)
	}
}

func TestMapSigShape(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  pattern: "D74000020000XXXX"
  at: 6
  cols: 4
  rows: 2
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img, []byte{0xD7, 0x40, 0x00, 0x02, 0x00, 0x00, 0x10, 0x00})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Cols != 4 || got[0].Rows != 2 || got[0].XBits != 8 || got[0].YBits != 8 || got[0].Addr != 0x800010 {
		t.Fatalf("%+v", got)
	}
	omitted, err := ParseSigs([]byte("mapsigs:\n- name: A\n  pattern: \"0000XXXX\"\n  cols: 4\n"))
	if err != nil || omitted.Maps[0].At != 2 || omitted.Maps[0].XBits != 8 {
		t.Fatalf("%v %+v", err, omitted.Maps)
	}
	kept, err := ParseSigs([]byte("mapsigs:\n- name: A\n  pattern: XXXX\n  at: 0\n  cols: 4\n  xbits: 16\n"))
	if err != nil || kept.Maps[0].At != 0 || kept.Maps[0].XBits != 16 {
		t.Fatalf("%v %+v", err, kept.Maps)
	}
	if _, err := ParseSigs([]byte("mapsigs:\n- name: A\n  pattern: D74000020000XXXX\n  at: 6\n  cols: 4\n  xbits: 12\n")); err == nil {
		t.Fatal("accepted a width that is not 8 or 16")
	}
}

func TestMapSigAxisPointTable(t *testing.T) {
	body := []byte(`
mapsigs:
- name: TAB
  pattern: "020A14"
  table: true
- name: CURVE
  pattern: "D7400002C2F42000"
  at: 6
  cols: 2
  xtable: TAB
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x30)
	copy(img, []byte{0x02, 0x0A, 0x14})
	copy(img[8:], []byte{0xD7, 0x40, 0x00, 0x02, 0xC2, 0xF4, 0x20, 0x00})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Name != "CURVE" || got[0].Addr != 0x800020 || got[0].XTab != 0x800000 || got[0].Cols != 2 {
		t.Fatalf("%+v", got)
	}
	doc, err = ParseSigs([]byte(`
mapsigs:
- {name: tab, pattern: D7400002C2F4XXXX, at: 6}
- {name: CURVE, pattern: D7400002C2F42000, at: 6, cols: 2, xtable: tab}
`))
	if err != nil {
		t.Fatal(err)
	}
	if got = MapAddrs(img, StandardDPP, doc.Maps); len(got) != 1 || got[0].XTab != 0x800020 {
		t.Fatalf("helper table %+v", got)
	}
	earlier := []byte(`
mapsigs:
- name: TAB
  pattern: "020A14"
  table: true
- name: CURVE
  pattern: "D7400002C2F42000"
  at: 6
- name: CURVE
  pattern: "FFFFFFFF"
  cols: 2
  xtable: TAB
`)
	doc, err = ParseSigs(earlier)
	if err != nil {
		t.Fatal(err)
	}
	got = MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].XTab != 0 {
		t.Fatalf("later row %+v", got)
	}
	if _, err := ParseSigs([]byte("mapsigs:\n- name: A\n  pattern: AA\n  xtable: TAB\n  cols: 2\n")); err == nil {
		t.Fatal("accepted an xtable that is not an axis-point table")
	}
	if _, err := ParseSigs([]byte("mapsigs:\n- name: A\n  anchor: B\n  add: 1\n  table: true\n")); err == nil {
		t.Fatal("accepted an axis-point table that is an anchor")
	}
}

func TestMapSigAfterWindow(t *testing.T) {
	// NEXT matches twice. After BASE, the search starts past that hit and
	// keeps the later copy, stopping at DB00.
	body := []byte(`
mapsigs:
- name: BASE
  pattern: "D74000020000XXXX"
  at: 6
- name: NEXT
  after: BASE
  pattern: "C2F4XXXX"
  at: 2
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x40)
	copy(img, []byte{
		0xC2, 0xF4, 0x01, 0x00,
		0xD7, 0x40, 0x00, 0x02, 0x00, 0x00, 0x10, 0x00,
		0xD7, 0x40, 0x00, 0x02,
		0xC2, 0xF4, 0x20, 0x00,
		0xDB, 0x00,
		0xC2, 0xF4, 0x30, 0x00,
	})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	have := map[string]uint32{}
	for _, h := range got {
		have[h.Name] = h.Addr
	}
	if have["BASE"] != 0x800010 || have["NEXT"] != 0x800020 {
		t.Fatalf("%+v", got)
	}
}

func TestMapSigRejects(t *testing.T) {
	if _, err := ParseSigs([]byte("mapsigs:\n- name: A\n  anchor: B\n")); err == nil {
		t.Fatal("accepted an anchor with no add")
	}
	if _, err := ParseSigs([]byte("mapsigs:\n- name: A\n  pattern: AA\n  anchor: B\n  add: 1\n")); err == nil {
		t.Fatal("accepted a pattern and an anchor")
	}
	if _, err := ParseSigs([]byte("mapsigs:\n- name: A\n  pattern: AA\n  after: B\n  open: CC\n")); err == nil {
		t.Fatal("accepted after and open")
	}
}

func TestMapFramePtr(t *testing.T) {
	body := []byte(`
mapsigs:
- name: CURVE
  pattern: "AAAA100000000002"
  at: 2
  frame: true
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	// offset 0x10, page word 0x0200: 0x10 | (0x200 << 14) = 0x800010
	copy(img, []byte{0xAA, 0xAA, 0x10, 0x00, 0x00, 0x00, 0x00, 0x02})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Addr != 0x800010 {
		t.Fatalf("%+v", got)
	}
}

func TestMapOpenAxes(t *testing.T) {
	body := []byte(`
mapsigs:
- name: BASE
  from: "0x800000"
  pattern: "D74000020000XXXX"
  at: 6
  xat: 10
  yat: 14
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	copy(img, []byte{
		0xD7, 0x40, 0x00, 0x02, 0x00, 0x00, 0x10, 0x00,
		0xF2, 0xF4, 0x68, 0x8F,
		0xF2, 0xF5, 0x66, 0x8F,
	})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Addr != 0x800010 || got[0].XRam != 0x8F68 || got[0].YRam != 0x8F66 {
		t.Fatalf("%+v", got)
	}
}

func TestMapOpenWindow(t *testing.T) {
	body := []byte(`
mapsigs:
- name: CURVE
  from: "0x800000"
  open: "AABB"
  pattern: "CCCC10000002"
  at: 2
  far: true
`)
	doc, err := ParseSigs(body)
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 32)
	// DB00, opener, then a 4-byte far pointer: offset 0x10, page 0x0200.
	copy(img, []byte{0xDB, 0x00, 0xAA, 0xBB, 0xCC, 0xCC, 0x10, 0x00, 0x00, 0x02, 0xDB, 0x00})
	got := MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Addr != 0x800010 {
		t.Fatalf("%+v", got)
	}
	// A second copy outside the window does not drop the row.
	copy(img[18:], []byte{0xCC, 0xCC, 0x10, 0x00, 0x00, 0x02})
	got = MapAddrs(img, StandardDPP, doc.Maps)
	if len(got) != 1 || got[0].Addr != 0x800010 {
		t.Fatalf("window %+v", got)
	}
}

func TestApplySigsMapWindow(t *testing.T) {
	sigDoc, err := ParseSigs([]byte("signatures:\n- {name: nmot, size: 1, in: KFLF, pattern: C2FE88F2, at: 2}\n"))
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x4200)
	// DB00, KFLF hit, C2 FE nmot, DB00, then the same load outside the window.
	copy(img[0x4000:], []byte{
		0xDB, 0x00,
		0xE6, 0xFC, 0x81, 0x0B,
		0xC2, 0xFE, 0x88, 0xF2,
		0xDB, 0x00,
		0xC2, 0xFE, 0x88, 0xF2,
	})
	maps := []MapHit{{Name: "KFLF", Site: 0x804002, SiteN: 4}}
	if ApplySigs(img, StandardDPP, nil, sigDoc) != nil {
		t.Fatal("a map window row ran before the map was located")
	}
	got := ApplySigsMaps(img, StandardDPP, nil, sigDoc, maps)
	if len(got) != 1 || got[0].Name != "nmot" || got[0].Addr != 0xF288 {
		t.Fatalf("%v", got)
	}
	got = ApplySigsMaps(img, StandardDPP, map[string]uint32{"nmot": 0xF81A}, sigDoc, maps)
	if len(got) != 0 {
		t.Fatalf("overwrote nmot %v", got)
	}
}
