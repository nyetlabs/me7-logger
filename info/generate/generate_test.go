package generate

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/ecu"
	"go.nyet.org/me7-logger/info/opcode"
	"go.nyet.org/me7-logger/internal/heximg"
	"go.nyet.org/me7-logger/record"
)

func TestGenerateSelector(t *testing.T) {
	dir := t.TempDir()
	yml := filepath.Join(dir, "core.yaml")
	body := "functions:\n  - name: meas\n    needle_hex: \"D440120066F40F00\"\n    unique: true\n"
	if err := os.WriteFile(yml, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	mapPath := filepath.Join(dir, "m.yaml")
	mapBody := "variables:\n- rt: \"0x0001\"\n  name: nmot\n  size: 0\n  unit: rpm\n  factor: 40\n  offset: 0\n  comment: speed\n"
	if err := os.WriteFile(mapPath, []byte(mapBody), 0o644); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "a.yaml")
	if err := os.WriteFile(alias, []byte("aliases:\n  nmot: EngineSpeed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := readHex(t, "walk-selector.hex")
	res, err := Generate(Options{
		Image: img, ImageName: "t.bin", CorePath: yml, MapPath: mapPath, AliasPath: alias,
		Scale: "off",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.File.Connect != "" {
		t.Fatalf("connect %q", res.File.Connect)
	}
	if len(res.File.Items) != 1 || res.File.Items[0].Name != "nmot" || res.File.Items[0].Addr != 0x380100 {
		t.Fatalf("%+v", res.File.Items)
	}
	if res.File.Items[0].Alias != "EngineSpeed" || res.File.Items[0].A != 40 {
		t.Fatalf("%+v", res.File.Items[0])
	}
	text := string(res.File.Bytes())
	if strings.Contains(text, "Connect      = SLOW") {
		t.Fatal("generate set Connect without a table needle")
	}
	if !strings.Contains(text, "nmot") {
		t.Fatal(text)
	}
}

func TestConnectNeedles(t *testing.T) {
	img := readHex(t, "connect.hex")
	res, err := Generate(Options{Image: img, ImageName: "t.bin", Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if res.File.Connect != "SLOW-0x11" || res.File.Fast != 0x10 {
		t.Fatalf("connect %q fast %X", res.File.Connect, res.File.Fast)
	}
	if res.File.Session != 0x86 || res.File.SafeOnly {
		t.Fatalf("session %02X safeOnly %v", res.File.Session, res.File.SafeOnly)
	}
	if res.File.SoftContinue {
		t.Fatal("connect.hex must not SoftContinue")
	}
}

func TestSoftContinueNeedle(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "core.yaml")
	body := "functions:\n" +
		"  - name: diag_session_86\n    needle_hex: \"47 FA 81 00 2D 07 47 FA 85 00 2D 09 47 FA 86 00 2D 0B\"\n" +
		"  - name: diag_session_soft\n    needle_hex: \"27 FA 83 00 49 A6\"\n"
	if err := os.WriteFile(core, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x200)
	copy(img[0:], []byte{0x47, 0xFA, 0x81, 0x00, 0x2D, 0x07, 0x47, 0xFA, 0x85, 0x00, 0x2D, 0x09, 0x47, 0xFA, 0x86, 0x00, 0x2D, 0x0B})
	copy(img[32:], []byte{0x27, 0xFA, 0x83, 0x00, 0x49, 0xA6})
	copy(img[0x40:], vagKeyTablePrefix)
	binary.LittleEndian.PutUint32(img[0x40+0x160:], 0xA05B)
	res, err := Generate(Options{Image: img, ImageName: "t.bin", CorePath: core, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if res.File.Session != 0x86 || !res.File.SoftContinue || res.File.SafeOnly {
		t.Fatalf("session %02X soft %v safeOnly %v", res.File.Session, res.File.SoftContinue, res.File.SafeOnly)
	}
	if res.File.SecurityAdd != 0xA05B {
		t.Fatalf("SecurityAdd %X", res.File.SecurityAdd)
	}
	raw := string(res.File.Bytes())
	if !strings.Contains(raw, "SoftContinue = yes") || !strings.Contains(raw, "SecurityAdd") {
		t.Fatal(raw)
	}
}

func TestDoubleSlowCapableNoAutoConnect(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "core.yaml")
	body := "functions:\n  - name: slow_init_table\n    needle_hex: \"11 55 EF 8F\"\n"
	if err := os.WriteFile(core, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 60)
	// prefer KWP @ 0x11, then KW1281 @ 0x01
	copy(img[0:], []byte{0x11, 0x55, 0xEF, 0x8F, 0x70, 0x00, 0xEE})
	copy(img[30:], []byte{0x01, 0x55, 0x01, 0x8A, 0x00, 0x01, 0xFE})
	res, err := Generate(Options{Image: img, ImageName: "t.bin", CorePath: core, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if res.File.Connect != "SLOW-0x11" || !res.File.DoubleSlow {
		t.Fatalf("connect %q doubleSlow %v", res.File.Connect, res.File.DoubleSlow)
	}
	if !res.File.SafeOnly || res.File.Session != 0 {
		t.Fatalf("want SafeOnly without Session, got session %02X safeOnly %v", res.File.Session, res.File.SafeOnly)
	}
	raw := string(res.File.Bytes())
	if !strings.Contains(raw, "DoubleSlowCapable") || strings.Contains(raw, "Connect      = SLOW-0x00") {
		t.Fatal(raw)
	}
}

func TestConnectMultiHitChooses(t *testing.T) {
	// Two slow_init hits: first is KW1281 (Choose fails), second is SLOW-0x11.
	dir := t.TempDir()
	core := filepath.Join(dir, "core.yaml")
	body := "functions:\n  - name: slow_init_table\n    unique: false\n    needle_hex: \"11 55 EF 8F\"\n"
	if err := os.WriteFile(core, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x60)
	copy(img[0:], []byte{0x11, 0x55, 0xEF, 0x8F, 0x70, 0x01}) // KW1281 row
	copy(img[0x30:], []byte{0x11, 0x55, 0xEF, 0x8F, 0x70, 0x00, 0xEE, 0x01, 0x3C, 0x00, 0x2C, 0x01})
	res, err := Generate(Options{Image: img, ImageName: "t.bin", CorePath: core, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if res.File.Connect != "SLOW-0x11" {
		t.Fatalf("connect %q", res.File.Connect)
	}
}

func TestResultSelectorNeedle(t *testing.T) {
	img := readHex(t, "result-selector.hex")
	res, err := Generate(Options{Image: img, ImageName: "t.bin", Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, it := range res.File.Items {
		if it.Name != "nmot" {
			continue
		}
		found = true
		if it.Addr != 0x380100 || it.A != 40 || it.Size != 2 || it.ResultType != 1 {
			t.Fatalf("%+v", it)
		}
	}
	if !found {
		t.Fatalf("%+v", res.File.Items)
	}
}

func TestNmotNeedleJoinsCase(t *testing.T) {
	dir := t.TempDir()
	mapPath := filepath.Join(dir, "m.yaml")
	// No shipped needle for this name. The catalog row is the measurement.
	mapBody := "variables:\n- rt: \"0x0001\"\n  name: nmot\n  unit: rpm\n  factor: 99\n  comment: catalog\n"
	if err := os.WriteFile(mapPath, []byte(mapBody), 0o644); err != nil {
		t.Fatal(err)
	}
	img := readHex(t, "result-selector.hex")
	res, err := Generate(Options{Image: img, ImageName: "t.bin", MapPath: mapPath, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	for _, it := range res.File.Items {
		if it.Name != "nmot" {
			continue
		}
		n++
		if it.Addr != 0x380100 || it.A != 99 || it.Size != 2 || it.ResultType != 1 || it.Unit != "rpm" || it.Bitmask != 0 || it.Alias != "RPM_8" || it.Comment != "catalog" {
			t.Fatalf("%+v", it)
		}
	}
	if n != 1 {
		t.Fatalf("nmot rows %d %+v", n, res.File.Items)
	}
}

func TestBitRowsShareCaseAddress(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "core.yaml")
	if err := os.WriteFile(core, []byte("functions:\n  - name: meas\n    needle_hex: \"D440120066F40F00\"\n    unique: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mapPath := filepath.Join(dir, "m.yaml")
	mapBody := "variables:\n- rt: 0x0001/0x02\n  name: nmot_bit\n  unit: rpm\n  factor: 40\n- rt: 0x0001/0x01\n  name: tmot_bit\n  unit: rpm\n  factor: 40\n"
	if err := os.WriteFile(mapPath, []byte(mapBody), 0o644); err != nil {
		t.Fatal(err)
	}
	img := readHex(t, "walk-selector.hex")
	res, err := Generate(Options{Image: img, ImageName: "t.bin", CorePath: core, MapPath: mapPath, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.File.Items) != 0 {
		t.Fatalf("bit rows %d", len(res.File.Items))
	}
	// A single-bit AND is not a template, so the bit row stays unwritten.
	copy(img[0x20:], []byte{0x66, 0xF4, 0x02, 0x00, 0xF2, 0xF4, 0x00, 0x81, 0xDB, 0x00})
	res, err = Generate(Options{Image: img, ImageName: "t.bin", CorePath: core, MapPath: mapPath, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.File.Items) != 0 {
		t.Fatalf("%+v", res.File.Items)
	}
}

func TestSFRBitRow(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "core.yaml")
	if err := os.WriteFile(core, []byte("functions:\n  - name: meas\n    needle_hex: \"D440120066F40F00\"\n    unique: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mapPath := filepath.Join(dir, "m.yaml")
	if err := os.WriteFile(mapPath, []byte("variables:\n- rt: 0x0001/0x01\n  name: B_hsve\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := readHex(t, "sfr-bit.hex")
	res, err := Generate(Options{Image: img, ImageName: "t.bin", CorePath: core, MapPath: mapPath, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.File.Items) != 1 || res.File.Items[0].Name != "B_hsve" || res.File.Items[0].Addr != 0xFD40 || res.File.Items[0].Size != 2 || res.File.Items[0].Bitmask != 0x1000 {
		t.Fatalf("%+v", res.File.Items)
	}
}

func TestMeasureNeedle(t *testing.T) {
	dir := t.TempDir()
	body := "measurements:\n  - name: dzwb\n    size: 1\n    conversion: retard\n    needle_hex: \"39 A0 F7 FA XX XX 49 A0 DD 02\"\n    back_up: -4\n"
	path := filepath.Join(dir, "meas.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 16)
	copy(img, []byte{0x39, 0xA0, 0xF7, 0xFA, 0xAD, 0x8C, 0x49, 0xA0, 0xDD, 0x02})
	res, err := Generate(Options{Image: img, ImageName: "t.bin", Scale: "off", MeasPath: path})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.File.Items {
		if it.Name != "dzwb" {
			continue
		}
		if it.Addr != 0x380CAD || it.Size != 1 || it.A != -0.75 || !it.Signed {
			t.Fatalf("%+v", it)
		}
		return
	}
	t.Fatal("dzwb missing")
}

func TestExtpOperandPage(t *testing.T) {
	dir := t.TempDir()
	body := "measurements:\n  - name: dzwb\n    needle_hex: \"E1 00 F6 8E XX XX\"\n"
	path := filepath.Join(dir, "meas.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	// F6 8E FC 07 is 0x3847FC when EXTP #0xE1 precedes it, else a DPP0 operand.
	for _, tc := range []struct {
		img  []byte
		addr uint32
	}{
		{[]byte{0xD7, 0x40, 0xE1, 0x00, 0xF6, 0x8E, 0xFC, 0x07}, 0x3847FC},
		{[]byte{0xE1, 0x00, 0xF6, 0x8E, 0xFC, 0x07}, 0x8107FC},
	} {
		res, err := Generate(Options{Image: tc.img, ImageName: "t.bin", Scale: "off", MeasPath: path})
		if err != nil {
			t.Fatal(err)
		}
		var got uint32
		for _, it := range res.File.Items {
			if it.Name == "dzwb" {
				got = it.Addr
			}
		}
		if got != tc.addr {
			t.Fatalf("%#x", got)
		}
	}
}

func TestMeasureBitWord(t *testing.T) {
	dir := t.TempDir()
	body := "measurements:\n  - name: B_ar\n    bitmask: \"0x0200\"\n    bit: true\n    needle_hex: \"F0 94 9A XX 04 50\"\n    back_up: -2\n"
	path := filepath.Join(dir, "meas.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 16)
	copy(img, []byte{0xF0, 0x94, 0x9A, 0x4E, 0x04, 0x50})
	res, err := Generate(Options{Image: img, ImageName: "t.bin", Scale: "off", MeasPath: path})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.File.Items {
		if it.Name != "B_ar" {
			continue
		}
		if it.Addr != 0xFD9C || it.Bitmask != 0x0200 || it.Size != 2 {
			t.Fatalf("%+v", it)
		}
		return
	}
	t.Fatal("B_ar missing")
}

func TestMeasureConversion(t *testing.T) {
	dir := t.TempDir()
	body := `
measurements:
  - name: dzwb
    size: 1
    signed: true
    factor: -0.5
    needle_hex: "39 A0 F7 FA XX XX 49 A0 DD 02"
    back_up: -4
  - name: user_rpm
    size: 1
    unit: rpm
    needle_hex: "AA 55 BB 66 XX XX CC 11 DD 22"
    back_up: -4
    unique: true
  - name: user_flag
    size: 1
    bitmask: "0x01"
    needle_hex: "11 22 33 44 XX XX 55 66 77 88"
    back_up: -4
    unique: true
`
	path := filepath.Join(dir, "meas.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 48)
	copy(img, []byte{0x39, 0xA0, 0xF7, 0xFA, 0xAD, 0x8C, 0x49, 0xA0, 0xDD, 0x02})
	copy(img[16:], []byte{0xAA, 0x55, 0xBB, 0x66, 0x00, 0x10, 0xCC, 0x11, 0xDD, 0x22})
	copy(img[32:], []byte{0x11, 0x22, 0x33, 0x44, 0x02, 0x00, 0x55, 0x66, 0x77, 0x88})
	res, err := Generate(Options{Image: img, ImageName: "t.bin", Scale: "off", MeasPath: path})
	if err != nil {
		t.Fatal(err)
	}
	var dzwb, rpm, flag bool
	for _, it := range res.File.Items {
		switch it.Name {
		case "dzwb":
			dzwb = true
			if it.Addr != 0x380CAD || it.Size != 1 || it.A != -0.5 || !it.Signed {
				t.Fatalf("%+v", it)
			}
		case "user_rpm":
			rpm = true
			if it.Addr != 0x811000 || it.Size != 1 || it.A != 40 || it.Unit != "rpm" || it.Signed {
				t.Fatalf("%+v", it)
			}
		case "user_flag":
			flag = true
			if it.Addr != 0x810002 || it.A != 1 || it.Unit != "" || it.Bitmask != 0x01 {
				t.Fatalf("%+v", it)
			}
		}
	}
	if !dzwb || !rpm || !flag {
		t.Fatalf("dzwb %v rpm %v flag %v", dzwb, rpm, flag)
	}
}

func TestStubsAreNotWritten(t *testing.T) {
	img := make([]byte, 36)
	copy(img[0:12], []byte("8D0907551M  "))
	copy(img[12:32], []byte("2.7l V6/5VT         "))
	copy(img[32:36], []byte("0002"))
	res, err := Generate(Options{Image: img, ImageName: "8D0907551M.bin", Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.File.Items {
		if it.Name == "nmot" || it.Name == "dzwb" || it.Name == "mimax_w" {
			t.Fatalf("stub written: %+v", it)
		}
	}
	if !strings.Contains(res.StubNote, "nmot") || !strings.Contains(res.StubNote, "not located") {
		t.Fatal(res.StubNote)
	}
}

func TestInterpCall(t *testing.T) {
	img := readHex(t, "interp.hex")
	res, err := Generate(Options{Image: img, ImageName: "t.bin", Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Maps) != 1 {
		t.Fatalf("%d maps", len(res.Maps))
	}
	m := res.Maps[0]
	if m.Name != "" || m.Addr != 0x810200 || m.Cols != 4 || m.Bits != 0 {
		t.Fatalf("%+v", m)
	}
	if m.X == nil || m.X.Addr != 0x810111 || m.X.Count != 4 || m.X.Bits != 8 {
		t.Fatalf("%+v", m.X)
	}
	if !strings.Contains(res.MapNote, "1 calibration map located") {
		t.Fatal(res.MapNote)
	}
	if strings.Contains(res.MapNote, "named map") {
		t.Fatal(res.MapNote)
	}
}

func TestCallTableFillsUnsetRow(t *testing.T) {
	img := make([]byte, 32)
	copy(img[4:], []byte{6, 1, 2, 3, 4, 5, 6})
	maps := []record.Map{{Name: "KFDMDADP", Addr: 0x800010, Cols: 8}}
	calls := []record.Call{{Name: "KFDMDADP", Rows: 6, YBits: 8, YTable: "SGA06MDUB"}}
	tabs := map[string]uint32{"SGA06MDUB": opcode.FlashBase + 4}
	maps, conflicts := applyCallTables(img, maps, calls, tabs, nil)
	if maps[0].Y == nil || maps[0].Y.Addr != opcode.FlashBase+5 || maps[0].Y.Count != 6 || maps[0].Y.Bits != 8 || maps[0].Rows != 6 {
		t.Fatalf("%+v", maps[0].Y)
	}
	if len(conflicts) != 0 {
		t.Fatalf("%q", conflicts)
	}
	maps[0].Y = &record.Axis{Addr: 0x800001, Count: 6, Bits: 8}
	maps, conflicts = applyCallTables(img, maps, calls, tabs, nil)
	if maps[0].Y == nil || maps[0].Y.Addr != opcode.FlashBase+5 {
		t.Fatalf("%+v", maps[0].Y)
	}
	if len(conflicts) != 1 || !strings.Contains(conflicts[0], "Y axis") {
		t.Fatalf("%q", conflicts)
	}
}

func TestGuessedOverlap(t *testing.T) {
	maps := []record.Map{{Name: "A", Addr: 0x800100, Cols: 8, Bits: 16}}
	got, _ := mergeMaps(nil, [4]uint16{}, maps, []opcode.MapHit{
		{Name: "B", Addr: 0x80010F, Guessed: true}, {Name: "C", Addr: 0x800110, Guessed: true}})
	if len(got) != 2 || got[1].Name != "C" {
		t.Fatalf("%+v", got)
	}
}

func TestCallAxisWins(t *testing.T) {
	callX := &record.Axis{Addr: 0x800020, Count: 8, Bits: 16}
	maps := []record.Map{{Addr: 0x800100, Cols: 8, X: callX}}
	hits := []opcode.MapHit{{Name: "KFDMDARO", Addr: 0x800100, Pattern: "E6FC", Cols: 6, Rows: 8, XTab: 0x800010, XBits: 8}}
	img := make([]byte, 0x40)
	copy(img[0x10:], []byte{6, 1, 2, 3, 4, 5, 6})
	got, conflicts := mergeMaps(img, [4]uint16{}, maps, hits)
	if len(got) != 1 || got[0].Name != "KFDMDARO" || got[0].X == nil || got[0].X.Addr != callX.Addr || got[0].Cols != 8 {
		t.Fatalf("%+v", got)
	}
	if len(conflicts) != 1 || !strings.Contains(conflicts[0], "X axis") || !strings.Contains(conflicts[0], "E6FC") {
		t.Fatalf("%q", conflicts)
	}
	// Stored Y is a second copy of the call's column axis. The stored X becomes Y.
	img = make([]byte, 0x50)
	copy(img[0x10:], []byte{6, 1, 2, 3, 4, 5, 6})
	copy(img[0x20:], []byte{8, 10, 20, 30, 40, 50, 60, 70, 80})
	copy(img[0x30:], []byte{8, 10, 20, 30, 40, 50, 60, 70, 80})
	callX = &record.Axis{Addr: 0x800021, Count: 8, Bits: 8}
	maps = []record.Map{{Addr: 0x800100, Cols: 8, X: callX}}
	hits = []opcode.MapHit{{Name: "NLLMG", Addr: 0x800100, Pattern: "E6FC", Cols: 6, Rows: 8, XTab: 0x800010, XBits: 8, YTab: 0x800030, YBits: 8}}
	got, conflicts = mergeMaps(img, [4]uint16{}, maps, hits)
	if len(got) != 1 || got[0].X == nil || got[0].X.Addr != callX.Addr || got[0].Cols != 8 || got[0].Rows != 6 {
		t.Fatalf("%+v", got[0])
	}
	if got[0].Y == nil || got[0].Y.Addr != 0x800011 || got[0].Y.Count != 6 {
		t.Fatalf("y %+v", got[0].Y)
	}
	if len(conflicts) != 1 || !strings.Contains(conflicts[0], "X axis") {
		t.Fatalf("%q", conflicts)
	}
}

func TestNoSerialImport(t *testing.T) {
	b, err := os.ReadFile("generate.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "\"go.nyet.org/me7-logger/log/kwp\"") || strings.Contains(s, "go.bug.st/serial") {
		t.Fatal("generate must not open a serial port")
	}
}

func readHex(t *testing.T, name string) []byte {
	t.Helper()
	img, err := heximg.Read(filepath.Join("..", "..", "testdata", "opcode", name))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestApplyAxesYOrd(t *testing.T) {
	var m record.Map
	applyAxes(nil, [4]uint16{}, opcode.MapHit{Rows: 8, Cols: 6, YOrd: true, Bits: 16}, &m)
	if m.Bits != 16 || m.Rows != 8 || m.Y == nil || m.Y.Addr != 0 || m.Y.Count != 8 {
		t.Fatalf("%+v %+v", m, m.Y)
	}
	img := []byte{0xE6, 0xFC, 16, 0, 0xC2, 0xFD, 0, 0xF8, 0xDA, 0, 0, 0, 0xF6, 0xF4, 0, 0x8E, 3, 10, 20, 30}
	m = record.Map{}
	applyAxes(img, [4]uint16{0x200}, opcode.MapHit{Rows: 1, Cols: 3, XBits: 8, XRam: 0x8E00}, &m)
	if m.Rows != 1 || m.Cols != 3 || m.X == nil || m.Y != nil {
		t.Fatalf("%+v", m)
	}
}

func TestPressureConsts(t *testing.T) {
	names, err := config.LoadNames("")
	if err != nil {
		t.Fatal(err)
	}
	scales, err := config.LoadScales("", "")
	if err != nil {
		t.Fatal(err)
	}
	img := make([]byte, 0x20)
	binary.LittleEndian.PutUint16(img[0x10:], 20000)
	binary.LittleEndian.PutUint16(img[0x12:], 8000)
	pue := record.Map{Name: "PUE", Addr: opcode.FlashBase + 0x10}
	pumn := record.Map{Name: "PUMN", Addr: opcode.FlashBase + 0x12}
	decide := func(maps []record.Map, mode ecu.ScaleMode) (bool, string, []ecu.Const) {
		t.Helper()
		cs := pressureConsts(img, maps, "", names.Scale.Ambient, names.Scale.Units, scales)
		apply, note := ecu.Decide5120(mode, cs, names.Scale.Ambient, names.Scale.Low, names.Scale.High)
		return apply, note, cs
	}
	apply, note, cs := decide([]record.Map{pue}, ecu.ScaleAuto)
	if apply || !strings.Contains(note, "stock") || len(cs) != 1 || cs[0].Raw != 20000 || cs[0].A != 10.0/256 || cs[0].B != 0 {
		t.Fatalf("stock %v %s %+v", apply, note, cs)
	}
	apply, note, cs = decide([]record.Map{pumn}, ecu.ScaleAuto)
	if !apply || !strings.Contains(note, "doubled") || cs[0].Raw != 8000 {
		t.Fatalf("doubled %v %s %+v", apply, note, cs)
	}
	apply, note, cs = decide([]record.Map{pue, pumn}, ecu.ScaleAuto)
	if apply || !strings.Contains(note, "PUE") || !strings.Contains(note, "PUMN") || !strings.Contains(note, "stock") {
		t.Fatalf("conflict %v %s %+v", apply, note, cs)
	}
	apply, note, cs = decide([]record.Map{{Name: "LAMFA", Addr: opcode.FlashBase + 0x10}}, ecu.ScaleAuto)
	if apply || len(cs) != 0 || !strings.Contains(note, "no pressure constants") {
		t.Fatalf("absent %v %s %+v", apply, note, cs)
	}
	if apply, note, _ = decide([]record.Map{pue}, ecu.ScaleOn); !apply || !strings.Contains(note, "override on") {
		t.Fatal(note)
	}
	if apply, note, _ = decide([]record.Map{pumn}, ecu.ScaleOff); apply || !strings.Contains(note, "override off") {
		t.Fatal(note)
	}
	if cs := pressureConsts(img, []record.Map{{Name: "PUE", Addr: opcode.FlashBase + 0x100}}, "", names.Scale.Ambient, names.Scale.Units, scales); len(cs) != 0 {
		t.Fatalf("past image %+v", cs)
	}
	img[0] = 0x56
	img[1] = 0xEE
	bytePUE := pressureConsts(img, []record.Map{{Name: "PUE", Addr: opcode.FlashBase}}, "8D0907558E", names.Scale.Ambient, names.Scale.Units, scales)
	if len(bytePUE) != 1 || bytePUE[0].Raw != 0x56 || bytePUE[0].A != 1 {
		t.Fatalf("8-bit %+v", bytePUE)
	}
	dup := pressureConsts(img, []record.Map{pue, {Name: "PUE", Addr: opcode.FlashBase + 0x14}}, "", names.Scale.Ambient, names.Scale.Units, scales)
	if len(dup) != 1 || dup[0].Raw != 20000 {
		t.Fatalf("dup %+v", dup)
	}
}

func TestScaleFlag(t *testing.T) {
	dir := t.TempDir()
	body := "measurements:\n  - name: pu_scale\n    unit: mbar\n    needle_hex: \"DE AD F2 F4 XX XX BE EF\"\n    back_up: -4\n    unique: true\n"
	path := filepath.Join(dir, "meas.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	img := []byte{0xDE, 0xAD, 0xF2, 0xF4, 0x34, 0x12, 0xBE, 0xEF}
	want := map[string]struct {
		a    float64
		note string
	}{
		"auto": {10.0 / 256, "no pressure constants"},
		"on":   {20.0 / 256, "override on"},
		"off":  {10.0 / 256, "override off"},
	}
	for scale, exp := range want {
		res, err := Generate(Options{Image: img, ImageName: "t.bin", Scale: scale, MeasPath: path})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.ScaleNote, exp.note) {
			t.Fatalf("%s %s", scale, res.ScaleNote)
		}
		var found bool
		for _, it := range res.File.Items {
			if it.Name != "pu_scale" {
				continue
			}
			found = true
			if it.A != exp.a || it.Unit != "mbar" {
				t.Fatalf("%s %+v", scale, it)
			}
		}
		if !found {
			t.Fatalf("%s missing %+v", scale, res.File.Items)
		}
	}
}

// 23g K/Q: STV10LDSW body is after LDRQ1ST; the add gap is not a packed X.
func TestSTV10LDSW23gOrdinal(t *testing.T) {
	for _, stem := range []string{"8D0907551K-0001.bin", "8D0907551Q-0001.bin"} {
		path := filepath.Join("..", "..", "ecu-corpus", "images", "8D0907551", stem)
		img, err := os.ReadFile(path)
		if err != nil {
			t.Skip(err)
		}
		res, err := Generate(Options{Image: img, ImageName: stem, Scale: "off"})
		if err != nil {
			t.Fatal(err)
		}
		var m *record.Map
		for i := range res.Maps {
			if res.Maps[i].Name == "STV10LDSW" {
				m = &res.Maps[i]
				break
			}
		}
		if m == nil || opcode.FileOffset(m.Addr) != 0x1E46E || m.Cols != 10 || m.X != nil {
			t.Fatalf("%s locate %+v", stem, m)
		}
	}
}

func TestLocatedNmotOmitsStubNote(t *testing.T) {
	stem := "8D0907551K-0001.bin"
	img, err := os.ReadFile(filepath.Join("..", "..", "ecu-corpus", "images", "8D0907551", stem))
	if err != nil {
		t.Skip(err)
	}
	res, err := Generate(Options{Image: img, ImageName: stem, Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range res.File.Items {
		if it.Name == "nmot" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("nmot missing")
	}
	if res.StubNote != "" {
		t.Fatal(res.StubNote)
	}
	if !strings.Contains(res.MapNote, "calibration maps located") || !strings.Contains(res.MapNote, "named maps") {
		t.Fatal(res.MapNote)
	}
}

func Test07KConnect(t *testing.T) {
	dir := filepath.Join("..", "..", "ecu-corpus", "images", "07K906032")
	want := map[string]struct{ part, ver, engine string }{
		"07K906032AA-8837.bin": {"07K906032AA", "8837", "NB R5 AT"},
		"07K906032AA-9792.bin": {"07K906032AA", "9792", "NB R5 AT"},
		"07K906032BQ-1864.bin": {"07K906032BQ", "1864", "NB R5 AT"},
		"07K906032B-7615.bin":  {"07K906032B", "7615", "NB/C R5 AT"},
	}
	for stem, exp := range want {
		img, err := os.ReadFile(filepath.Join(dir, stem))
		if err != nil {
			t.Skip(err)
		}
		res, err := Generate(Options{Image: img, ImageName: stem, Scale: "off"})
		if err != nil {
			t.Fatal(err)
		}
		if res.File.Connect != "SLOW-0x01" || !res.File.SafeOnly || res.File.Session != 0 {
			t.Fatalf("%s connect %q safe %v session %02X", stem, res.File.Connect, res.File.SafeOnly, res.File.Session)
		}
		id := res.File.ID
		if strings.TrimSpace(id.PartNumber) != exp.part || id.SWVersion != exp.ver || strings.TrimSpace(id.EngineID) != exp.engine {
			t.Fatalf("%s %+v", stem, id)
		}
	}
}

func TestLayoutConnectYieldsToNeedle(t *testing.T) {
	img, err := os.ReadFile(filepath.Join("..", "..", "ecu-corpus", "images", "07K906032", "07K906032AA-8837.bin"))
	if err != nil {
		t.Skip(err)
	}
	img = append([]byte(nil), img...)
	// Prefer address 0x11. Byte 31 is the next row's sync, so the needle matches
	// and Choose keeps SLOW-0x11. The S11038 layout line must not replace it.
	row := []byte{0x11, 0x55, 0xEF, 0x8F, 0x70, 0x00, 0xEE, 0x01, 0x3C, 0x00, 0x2C, 0x01}
	copy(img[0xE1052:], row)
	img[0xE1052+31] = 0x55
	res, err := Generate(Options{Image: img, ImageName: "07K906032AA-8837.bin", Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Layout != "S11038" || res.File.Connect != "SLOW-0x11" {
		t.Fatalf("layout %q connect %q", res.Layout, res.File.Connect)
	}
}
