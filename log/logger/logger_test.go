package logger

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.nyet.org/me7-logger/ecu"
	"go.nyet.org/me7-logger/internal/kwptest"
	"go.nyet.org/me7-logger/log/csvlog"
	"go.nyet.org/me7-logger/log/groups"
	"go.nyet.org/me7-logger/log/kwp"
	"go.nyet.org/me7-logger/log/logcfg"
	"go.nyet.org/me7-logger/record"
)

func TestPlanMergesNeighbors(t *testing.T) {
	items := []record.Item{
		{Name: "a", Addr: 0x100, Size: 2, A: 1},
		{Name: "b", Addr: 0x102, Size: 2, A: 1},
		{Name: "c", Addr: 0x110, Size: 1, A: 1, Unit: "rpm"},
	}
	cfg := logcfg.File{Vars: []logcfg.Var{{Name: "c"}, {Name: "a"}, {Name: "b", Alias: "Bee"}}}
	blocks, cols, err := plan(items, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 2 || blocks[0].size != 4 || blocks[1].addr != 0x110 {
		t.Fatalf("%+v", blocks)
	}
	if cols[0].Name != "c" || cols[2].Alias != "Bee" {
		t.Fatalf("%+v", cols)
	}
}

func TestPlanCapSplitsStockBlocks(t *testing.T) {
	items := []record.Item{
		{Name: "a", Addr: 0x100, Size: 40, A: 1},
		{Name: "b", Addr: 0x128, Size: 40, A: 1},
	}
	cfg := logcfg.File{Vars: []logcfg.Var{{Name: "a"}, {Name: "b"}}}
	wide, _, err := plan(items, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(wide) != 1 || wide[0].size != 80 {
		t.Fatalf("handler %+v", wide)
	}
	stock, _, err := planCap(items, cfg, 64)
	if err != nil {
		t.Fatal(err)
	}
	if len(stock) != 2 || stock[0].size != 40 || stock[1].size != 40 {
		t.Fatalf("stock %+v", stock)
	}
}

func testGroups(t *testing.T) groups.Groups {
	t.Helper()
	g, err := groups.Parse([]byte(`
groups:
  MAF: [nmot_w, mshfm_w]
  Fuel: [nmot_w, mshfm_w, te_w, te2_w]
  Boost: [nmot_w, plsol_w]
  LTTrims: [fra_w, nmot_w]
  Typical: [nmot_w]
  All: ["*"]
optional: [te2_w]
`), "t")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func namesOf(vars []logcfg.Var) []string {
	out := make([]string, len(vars))
	for i, v := range vars {
		out[i] = v.Name
	}
	return out
}

func TestExpand(t *testing.T) {
	items := []record.Item{
		{Name: "nmot_w", Alias: "RPM"},
		{Name: "mshfm_w"},
		{Name: "te_w"},
		{Name: "plsol_w"},
		{Name: "fra_w"},
	}
	g := testGroups(t)
	vars, warns, err := expand(items, logcfg.File{
		Vars:   []logcfg.Var{{Name: "nmot_w", Alias: "Mine"}},
		Groups: []string{"MAF"},
	}, g, []string{"Fuel"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(namesOf(vars), ",") != "nmot_w,mshfm_w,te_w" || vars[0].Alias != "Mine" {
		t.Fatalf("%+v", vars)
	}
	if len(warns) != 0 {
		t.Fatalf("%v", warns)
	}
	_, warns, err = expand(items[:2], logcfg.File{Groups: []string{"Fuel"}}, g, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "te_w") || strings.Contains(warns[0], "te2_w") {
		t.Fatalf("%v", warns)
	}
	if _, _, err := expand(items, logcfg.File{}, g, []string{"NoSuch"}, false); err == nil || !strings.Contains(err.Error(), "unknown group") {
		t.Fatal(err)
	}
	if _, _, err := expand(items, logcfg.File{Vars: []logcfg.Var{{Name: "Boost"}}}, g, nil, false); err == nil || !strings.Contains(err.Error(), "@Boost") {
		t.Fatal(err)
	}
	_, warns, err = expand(items[:1], logcfg.File{Groups: []string{"Boost"}}, g, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "plsol_w") || strings.Contains(warns[0], "te2_w") {
		t.Fatalf("%v", warns)
	}
	vars, _, err = expand(items, logcfg.File{}, g, nil, false)
	if err != nil || strings.Join(namesOf(vars), ",") != "nmot_w" {
		t.Fatalf("%v %+v", err, vars)
	}
	vars, _, err = expand(items, logcfg.File{}, g, nil, true)
	if err != nil || strings.Join(namesOf(vars), ",") != "nmot_w,mshfm_w,te_w,plsol_w,fra_w" {
		t.Fatalf("%v %+v", err, vars)
	}
	vars, _, err = expand(items, logcfg.File{Groups: []string{"All"}}, g, nil, false)
	if err != nil || strings.Join(namesOf(vars), ",") != "nmot_w,mshfm_w,te_w,plsol_w,fra_w" {
		t.Fatalf("%v %+v", err, vars)
	}
	vars, _, err = expand(items, logcfg.File{Vars: []logcfg.Var{{Name: "te_w"}}}, g, nil, false)
	if err != nil || strings.Join(namesOf(vars), ",") != "te_w" {
		t.Fatalf("%v %+v", err, vars)
	}
	vars, warns, err = expand(items, logcfg.File{Groups: []string{"MAF", "MAF"}}, g, nil, false)
	if err != nil || strings.Join(namesOf(vars), ",") != "nmot_w,mshfm_w" || len(warns) != 1 || !strings.Contains(warns[0], "added no columns") {
		t.Fatalf("%v %v %+v", err, warns, vars)
	}
	stampGroups(items, g)
	if strings.Join(items[0].Groups, ",") != "MAF,Fuel,Boost,LTTrims,Typical" {
		t.Fatalf("%v", items[0].Groups)
	}
}

func memReply(t *testing.T, pay []byte) (*kwptest.Mem, *kwp.Session) {
	t.Helper()
	frame := make([]byte, len(pay)+4)
	n, err := kwp.Encode(frame, kwp.Tester, 0x11, pay)
	if err != nil {
		t.Fatal(err)
	}
	p := &kwptest.Mem{Reply: append([]byte(nil), frame[:n]...), Timeout: kwp.ErrTimeout}
	s := &kwp.Session{Port: p, Tgt: 0x11, Src: kwp.Tester, Sleep: func(time.Duration) {}}
	return p, s
}

func TestSampleNoAlloc(t *testing.T) {
	p, s := memReply(t, []byte{0x63, 0x2C, 0x01})
	blocks := []block{{
		addr: 0x100, size: 2,
		vars: []placed{{out: 0, size: 2, a: 10, b: 0}},
	}}
	dst := []float64{0}
	scratch := make([]byte, 8)
	allocs := testing.AllocsPerRun(40, func() {
		p.Reset()
		if err := sample(s, blocks, dst, scratch); err != nil {
			t.Fatalf("sample: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("allocs %v", allocs)
	}
	if dst[0] != 3000 {
		t.Fatalf("val %v", dst[0])
	}
}

func TestSamplePacesFirstBlock(t *testing.T) {
	_, s := memReply(t, []byte{0x63, 0x2C, 0x01})
	var paces int
	s.Sleep = func(d time.Duration) {
		if d == 55*time.Millisecond {
			paces++
		}
	}
	blocks := []block{{
		addr: 0x100, size: 2,
		vars: []placed{{out: 0, size: 2, a: 10, b: 0}},
	}}
	if err := sample(s, blocks, []float64{0}, make([]byte, 8)); err != nil {
		t.Fatal(err)
	}
	if paces != 1 {
		t.Fatalf("paces %d", paces)
	}
}

func TestSessionKind(t *testing.T) {
	for _, tc := range []struct {
		file, opt, want byte
	}{
		{0, 0, 0},
		{0x86, 0, 0x86},
		{0x86, 0x81, 0x81},
		{0, 0x86, 0x86},
	} {
		if got := sessionKind(tc.file, tc.opt); got != tc.want {
			t.Errorf("sessionKind(%#x,%#x)=%#x want %#x", tc.file, tc.opt, got, tc.want)
		}
	}
}

func writeStubECU(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "m.ecu")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// txPort records every byte written on the K-line.
type txPort struct {
	kwp.Port
	tx []byte
}

func (p *txPort) Write(b []byte) (int, error) {
	p.tx = append(p.tx, b...)
	return p.Port.Write(b)
}

func kwpFrame(payload ...byte) []byte {
	buf := make([]byte, len(payload)+4)
	n, err := kwp.Encode(buf, kwp.Tester, 0x10, payload)
	if err != nil {
		panic(err)
	}
	return append([]byte(nil), buf[:n]...)
}

func physFrame(payload ...byte) []byte {
	buf := make([]byte, 16)
	n, _ := kwp.EncodePhysical(buf, 0x10, kwp.Tester, payload)
	return append([]byte(nil), buf[:n]...)
}

func assertStop(t *testing.T, tx []byte) {
	t.Helper()
	if !bytes.Contains(tx, kwpFrame(0x82)) {
		t.Fatalf("no stop communication in % X", tx)
	}
}

func TestLogDoesNotDialWithoutConnect(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\n[Measurements]\n")
	called := false
	err := Run(context.Background(), Options{
		MyECU: ecuPath,
		Cfg:   logcfg.File{SamplesPerSecond: 10},
		Safe:  true,
	}, func() (kwp.Port, error) {
		called = true
		return nil, os.ErrNotExist
	}, ioDiscard{})
	if err == nil || !strings.Contains(err.Error(), "Connect") {
		t.Fatal(err)
	}
	if called {
		t.Fatal("dialed without Connect")
	}
}

func TestLogDialsAfterConnect(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = SLOW-0x11\nSession = 0x86\n[Measurements]\n")
	called := false
	err := Run(context.Background(), Options{
		MyECU: ecuPath,
		Cfg:   logcfg.File{SamplesPerSecond: 10},
		Safe:  true,
	}, func() (kwp.Port, error) {
		called = true
		return nil, os.ErrNotExist
	}, ioDiscard{})
	if called {
		t.Fatal("dialed with no channels")
	}
	if err == nil || !strings.Contains(err.Error(), "no variables selected") {
		t.Fatal(err)
	}
}

func TestLogReadsECU(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = SLOW-0x11\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	called := false
	err := Run(context.Background(), Options{
		MyECU: ecuPath,
		Cfg:   logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
		Safe:  true,
	}, func() (kwp.Port, error) {
		called = true
		return nil, os.ErrNotExist
	}, ioDiscard{})
	if !called {
		t.Fatal("expected dial from .ecu Connect")
	}
	if err == nil {
		t.Fatal("expected dial error")
	}
}

func TestLogRejectsMissingECU(t *testing.T) {
	err := Run(context.Background(), Options{
		Cfg:  logcfg.File{SamplesPerSecond: 10},
		Safe: true,
	}, func() (kwp.Port, error) {
		t.Fatal("dialed")
		return nil, os.ErrNotExist
	}, ioDiscard{})
	if err == nil || !strings.Contains(err.Error(), "ECUCharacteristics") {
		t.Fatal(err)
	}
}

func TestSafeOnlyForcesSafe(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = SLOW-0x11\nSafeOnly = yes\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	var buf bytes.Buffer
	called := false
	err := Run(context.Background(), Options{
		MyECU: ecuPath,
		Cfg:   logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
		Log:   &buf,
	}, func() (kwp.Port, error) {
		called = true
		return nil, os.ErrNotExist
	}, ioDiscard{})
	if !called {
		t.Fatal("expected dial")
	}
	if err == nil {
		t.Fatal("expected dial error")
	}
	if !strings.Contains(buf.String(), "SafeOnly") {
		t.Fatalf("want SafeOnly warning, got %q", buf.String())
	}
}

func TestCountZeroIdentOnly(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = FAST-0x10\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	p := &kwptest.Mem{
		Replies: [][]byte{
			physFrame(0xC1, 0xEF, 0x8F),
			kwpFrame(0x50, 0x81),
			kwpFrame(0x7F, 0x1A, 0x11),
			kwpFrame(0xC2),
		},
		Timeout: kwp.ErrTimeout,
	}
	tap := &txPort{Port: p}
	var csvBuf bytes.Buffer
	err := Run(context.Background(), Options{
		MyECU: ecuPath, Count: 0, Safe: true,
		Cfg: logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
	}, func() (kwp.Port, error) { return tap, nil }, &csvBuf)
	if err != nil {
		t.Fatal(err)
	}
	assertStop(t, tap.tx)
	text := csvBuf.String()
	if !strings.Contains(text, "ECU identified with following data:\n") || !strings.Contains(text, "ModelId     = \n") || !strings.Contains(text, "TimeStamp") {
		t.Fatal(text)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, `"TIME"`) {
		t.Fatalf("want header-only, last=%q", last)
	}
}

func TestLiveIdentHeader(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = FAST-0x10\n[Identification]\n"+
		"HWNumber = {0261207143}\nSWNumber = {1037360857}\nPartNumber = {8D0907551M}\n"+
		"[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	p := &kwptest.Mem{
		Replies: [][]byte{
			physFrame(0xC1, 0xEF, 0x8F),
			kwpFrame(0x50, 0x81),
			kwpFrame(0x5A, 0x81, 0x02, 0x92, 0x02, 0x88, 0x02, 0x9B, 0x02, 0x91, 0x02, 0x9C, 0xFF),
			kwpFrame(0x5A, 0x92, '0', '2', '6', '1', '2', '0', '7', '1', '4', '3'),
			kwpFrame(0x5A, 0x9B, '8', 'D', '0', '9', '0', '7', '5', '5', '1', 'M', ' ', ' ', ' ', '0', '0', '0', '2'),
			kwpFrame(0x5A, 0x91, 'G'),
			kwpFrame(0xC2),
		},
		Timeout: kwp.ErrTimeout,
	}
	tap := &txPort{Port: p}
	var csvBuf bytes.Buffer
	err := Run(context.Background(), Options{
		MyECU: ecuPath, Count: 0, Safe: true,
		Cfg: logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
	}, func() (kwp.Port, error) { return tap, nil }, &csvBuf)
	if err != nil {
		t.Fatal(err)
	}
	text := csvBuf.String()
	for _, want := range []string{
		"ECU identified with following data:",
		"HWNumber    = 0261207143\n",
		"PartNumber  = 8D0907551M   0002\n",
		"ModelId     = G\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q\n%s", want, text)
		}
	}
	if strings.Contains(text, "SWNumber") || strings.Contains(text, "VAGHWNumber") || strings.Contains(text, "requested was") || strings.Contains(text, "ECU identification requested") || strings.Contains(text, "Flash Status") ||
		bytes.Contains(tap.tx, kwpFrame(0x1A, 0x94)) || bytes.Contains(tap.tx, kwpFrame(0x1A, 0x88)) || bytes.Contains(tap.tx, kwpFrame(0x1A, 0x9C)) {
		t.Fatal(text)
	}
	if !bytes.Contains(tap.tx, kwpFrame(0x1A, 0x92)) || !bytes.Contains(tap.tx, kwpFrame(0x1A, 0x9B)) || !bytes.Contains(tap.tx, kwpFrame(0x1A, 0x91)) {
		t.Fatalf("tx % X", tap.tx)
	}
}

func TestLiveIdentOmitsModel(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = FAST-0x10\n[Identification]\n"+
		"HWNumber = {0261207143}\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	p := &kwptest.Mem{
		Replies: [][]byte{
			physFrame(0xC1, 0xEF, 0x8F),
			kwpFrame(0x50, 0x81),
			kwpFrame(0x5A, 0x81, 0x02, 0x92, 0xFF),
			kwpFrame(0x5A, 0x92, '0', '2', '6', '1', '2', '0', '7', '1', '4', '3'),
			kwpFrame(0xC2),
		},
		Timeout: kwp.ErrTimeout,
	}
	var csvBuf bytes.Buffer
	err := Run(context.Background(), Options{
		MyECU: ecuPath, Count: 0, Safe: true,
		Cfg: logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
	}, func() (kwp.Port, error) { return p, nil }, &csvBuf)
	if err != nil {
		t.Fatal(err)
	}
	text := csvBuf.String()
	if !strings.Contains(text, "HWNumber    = 0261207143\nModelId     = \n") {
		t.Fatal(text)
	}
}

func TestWriteLive(t *testing.T) {
	var buf bytes.Buffer
	note := "ECU identified with following data:\nHWNumber    = 0261207143\nModelId     = \nECU refused LogSpeed\n"
	cols := []csvlog.Col{{
		Name: "nmot", Alias: "Engine speed", Unit: "rpm",
		Addr: 0x00F88A, Size: 2, Bitmask: 0xFFFF, A: 0.25,
	}}
	if err := writeLive(&buf, "typical.cfg", "image.ecu", "FAST-0x10", "HM0", 10400, 10, note, cols); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) < 4 || lines[3] != "[Communication]" {
		t.Fatalf("preamble %q", lines)
	}
	for _, want := range []string{
		"-> Reading log config file typical.cfg .... done\n",
		"-> Reading ecu characteristics file image.ecu .... done\n",
		"Used Ecu definition is:\n",
		"Connect = FAST-0x10\n",
		"Communicate = HM0\n",
		"LogSpeed = 10400\n",
		"[Identification]\n",
		"HWNumber    = 0261207143\n",
		"ModelId     = \n",
		"Logged variables are:\n",
		"#001: nmot, Engine speed, 00F88A, 2, FFFF, 0, 0, 0.25, 0, 'rpm'\n",
		"Really logged are 1 entries with 2 bytes.\n",
		"-> Start logging, 10 samples/second\n",
		"Press ^C to stop logging\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q\n%s", want, text)
		}
	}
	if strings.Contains(text, "####") || strings.Contains(text, "ECU refused") || strings.Contains(text, "ECU identified") {
		t.Fatal(text)
	}
}

func TestLiveSampleCopy(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = FAST-0x10\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	p := &kwptest.Mem{
		Replies: [][]byte{
			physFrame(0xC1, 0xEF, 0x8F),
			kwpFrame(0x50, 0x81),
			kwpFrame(0x7F, 0x1A, 0x11),
			kwpFrame(0x63, 0x00, 0x00),
			kwpFrame(0xC2),
		},
		Timeout: kwp.ErrTimeout,
	}
	var csvBuf, live bytes.Buffer
	err := Run(context.Background(), Options{
		MyECU: ecuPath, Count: 1, Safe: true, Live: &live,
		Cfg: logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
	}, func() (kwp.Port, error) { return p, nil }, &csvBuf)
	if err != nil {
		t.Fatal(err)
	}
	csv := csvBuf.String()
	text := live.String()
	if strings.Contains(text, "####") || !strings.Contains(text, "Press ^C to stop logging\n") || !strings.Contains(text, ", 10 samples/second") {
		t.Fatal(text)
	}
	row := lastLine(csv)
	ready := strings.Index(text, "Press ^C to stop logging\n")
	if row == "" || !strings.HasPrefix(row, "0.") || !strings.Contains(text[ready:], row) || !strings.HasSuffix(strings.TrimSuffix(csv, "\n"), row) {
		t.Fatalf("csv %q\nlive %q", csv, text)
	}
}

func lastLine(s string) string {
	s = strings.TrimSuffix(s, "\n")
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func TestLiveIdentPartialKeepsFields(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = FAST-0x10\n[Identification]\n"+
		"HWNumber = {0261207143}\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	p := &kwptest.Mem{
		Replies: [][]byte{
			physFrame(0xC1, 0xEF, 0x8F),
			kwpFrame(0x50, 0x81),
			kwpFrame(0x5A, 0x81, 0x02, 0x92, 0x02, 0x94),
			kwpFrame(0x5A, 0x92, '0', '2', '6', '1', '2', '0', '7', '1', '4', '3'),
		},
		Timeout: kwp.ErrTimeout,
	}
	var csvBuf bytes.Buffer
	err := Run(context.Background(), Options{
		MyECU: ecuPath, Count: 0, Safe: true,
		Cfg: logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
	}, func() (kwp.Port, error) { return p, nil }, &csvBuf)
	if err != nil {
		t.Fatal(err)
	}
	text := csvBuf.String()
	if !strings.Contains(text, "ECU identified with following data:\nHWNumber    = 0261207143\nModelId     = \n") || strings.Contains(text, "SWNumber") || strings.Contains(text, "ECU identification requested") {
		t.Fatal(text)
	}
}

func TestSoftContinueForcesStock(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = FAST-0x10\nSession = 0x86\nSoftContinue = yes\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	var logBuf, csvBuf bytes.Buffer
	p := &kwptest.Mem{
		Replies: [][]byte{
			physFrame(0xC1, 0xEF, 0x8F),
			kwpFrame(0x7F, 0x10, 0x33),
			kwpFrame(0x7F, 0x10, 0x12),
			kwpFrame(0x7F, 0x27, 0x33), // one SecurityAccess seed request
			kwpFrame(0x7F, 0x1A, 0x11),
			kwpFrame(0x63, 0x00, 0x00),
			kwpFrame(0xC2),
		},
		Timeout: kwp.ErrTimeout,
	}
	tap := &txPort{Port: p}
	err := Run(context.Background(), Options{
		MyECU: ecuPath, Count: 1,
		Cfg: logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
		Log: &logBuf,
	}, func() (kwp.Port, error) { return tap, nil }, &csvBuf)
	if err != nil {
		t.Fatalf("%v\n%s", err, logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "Session 0x86 refused") {
		t.Fatalf("want stock fallback warning, got %q", logBuf.String())
	}
	assertStop(t, tap.tx)
}

func TestStartLine(t *testing.T) {
	var buf bytes.Buffer
	opt := Options{Log: &buf}
	opt.startLine(12, 10)
	if !strings.Contains(buf.String(), "12 variables at 10 samples/s") {
		t.Fatal(buf.String())
	}
	buf.Reset()
	opt.Quiet = true
	opt.startLine(12, 10)
	if buf.Len() != 0 {
		t.Fatal(buf.String())
	}
}

func TestStatusLine(t *testing.T) {
	cols := []csvlog.Col{
		{Name: "perffilt_w"}, {Name: "nmot_w"}, {Name: "gangi"}, {Name: "wped_w"},
	}
	if startLive(&Options{Quiet: true, Count: -1}, cols) != nil ||
		startLive(&Options{Count: 0}, cols) != nil ||
		startLive(&Options{Count: 1}, cols) != nil {
		t.Fatal("quiet, -c 0, and -c 1 stay off")
	}
	var buf bytes.Buffer
	opt := Options{Count: -1, Log: &buf}
	s := startLive(&opt, cols)
	if s == nil || startLive(&Options{Count: 2, Log: io.Discard}, cols) == nil {
		t.Fatal("open run and -c 2 stay on")
	}
	s.got = 8
	a := s.text([]float64{41.2, 2400, 3, 12.2}, 10)
	b := s.text([]float64{41.4, 800, 3, 100}, 1)
	if a != " 8/10 sps   41% cpu  2400 rpm  3 g   12% ped" {
		t.Fatal(a)
	}
	if b != " 8/ 1 sps   41% cpu   800 rpm  3 g  100% ped" {
		t.Fatal(b)
	}
	if len(a) != len(b) {
		t.Fatalf("width %d %d", len(a), len(b))
	}
	rpm := startLive(&Options{Count: -1, Log: &buf}, []csvlog.Col{{Name: "nmot_w"}})
	rpm.got = 8
	if rpm.text([]float64{2400}, 10) != " 8/10 sps  2400 rpm" {
		t.Fatal(rpm.text([]float64{2400}, 10))
	}

	buf.Reset()
	s.emit("abcdefghij")
	s.emit("abcdefghij")
	if buf.String() != "abcdefghij" {
		t.Fatalf("same %q", buf.String())
	}
	s.emit("abc")
	if buf.String() != "abcdefghij\rabc       " {
		t.Fatalf("pad %q", buf.String())
	}
	opt.warn("perffilt_w 90%%")
	if !strings.HasSuffix(buf.String(), "abc       \nme7logger: perffilt_w 90%\n") {
		t.Fatalf("break %q", buf.String())
	}
	buf.Reset()
	s.emit("abc")
	if buf.String() != "abc" {
		t.Fatalf("fresh %q", buf.String())
	}

	buf.Reset()
	now := time.Unix(0, 0)
	vals := []float64{41.4, 2400, 3, 12.2}
	s.sample(vals, 10, now)
	s.sample(vals, 10, now.Add(time.Second))
	buf.Reset()
	vals[0] = 41.2
	s.sample(vals, 10, now.Add(time.Second+time.Millisecond))
	if buf.Len() != 0 {
		t.Fatalf("held %q", buf.String())
	}
}

func TestVlogLevels(t *testing.T) {
	var buf bytes.Buffer
	opt := Options{Verbose: 2, Log: &buf}
	opt.vlog(1, "one")
	opt.vlog(2, "two")
	opt.vlog(3, "three")
	s := buf.String()
	if !strings.Contains(s, "one") || !strings.Contains(s, "two") || strings.Contains(s, "three") {
		t.Fatal(s)
	}
	buf.Reset()
	opt.Quiet = true
	opt.vlog(0, "usb")
	opt.vlog(1, "kept")
	opt.warn("cpu")
	s = buf.String()
	if strings.Contains(s, "usb") || strings.Contains(s, "cpu") || !strings.Contains(s, "kept") {
		t.Fatal(s)
	}
}

func TestLogUsesEmbeddedHandler(t *testing.T) {
	dir := t.TempDir()
	ecuPath := writeStubECU(t, dir, "[Communication]\nConnect = SLOW-0x11\nSession = 0x86\n[Measurements]\n"+
		"nmot, {Engine speed}, 0x00F88A, 2, 0xFFFF, {rpm}, 0, 0, 0.25, 0, {}\n")
	called := false
	err := Run(context.Background(), Options{
		MyECU: ecuPath,
		Cfg:   logcfg.File{SamplesPerSecond: 10, Vars: []logcfg.Var{{Name: "nmot"}}},
	}, func() (kwp.Port, error) {
		called = true
		return nil, os.ErrNotExist
	}, ioDiscard{})
	if !called {
		t.Fatalf("expected dial with embedded handler: %v", err)
	}
	if err == nil {
		t.Fatal("expected dial error")
	}
}

func TestWarnFastSplit(t *testing.T) {
	var buf bytes.Buffer
	opt := Options{Log: &buf}
	opt.warnFastReqs(1, 116)
	if buf.Len() != 0 {
		t.Fatalf("one request warned: %q", buf.String())
	}
	opt.warnFastReqs(2, 260)
	got := buf.String()
	if !strings.Contains(got, "260 data bytes") || !strings.Contains(got, "2 handler requests") {
		t.Fatalf("%q", got)
	}
}

func TestPlanFastSplit(t *testing.T) {
	var blocks []block
	addr := uint32(0x1000)
	for i := 0; i < 130; i++ {
		blocks = append(blocks, block{
			addr: addr, size: 2,
			vars: []placed{{out: i, size: 2, a: 1}},
		})
		addr += 0x10
	}
	reqs, total, err := planFast(blocks)
	if err != nil {
		t.Fatal(err)
	}
	if total != 260 || len(reqs) != 2 {
		t.Fatalf("total=%d reqs=%d", total, len(reqs))
	}
	if reqs[0].data != 254 || reqs[1].data != 6 {
		t.Fatalf("%+v", reqs)
	}
	if reqs[0].array[len(reqs[0].array)-1] != 0 {
		t.Fatal("missing terminator")
	}
}

func TestPlanFastTooBig(t *testing.T) {
	var blocks []block
	addr := uint32(0x1000)
	for i := 0; i < 300; i++ {
		blocks = append(blocks, block{
			addr: addr, size: 1,
			vars: []placed{{out: i, size: 1, a: 1}},
		})
		addr += 0x10
	}
	_, _, err := planFast(blocks)
	if err == nil || !strings.Contains(err.Error(), "fit below 0x387FFF") {
		t.Fatal(err)
	}
}

func TestDetectBootrom(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  []byte
		ptr  uint32
	}{
		{"05", []byte{0x00, 0x00, 0x86, 0x2B}, 0xE228},
		{"06-0260", []byte{0x60, 0x02, 0x00, 0x00}, 0xE226},
		{"06-3d62", []byte{0x62, 0x3D, 0x00, 0x00}, 0xE226},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s := memReply(t, append([]byte{0x63}, tc.raw...))
			br, err := detectBootrom(s)
			if err != nil {
				t.Fatal(err)
			}
			if br.distPtr != tc.ptr {
				t.Fatalf("ptr %#x want %#x", br.distPtr, tc.ptr)
			}
		})
	}
}

func TestBuildParamBlocks(t *testing.T) {
	org := [4]byte{0xBE, 0xAB, 0x81, 0x00}
	p05 := buildParamBlock(bootrom{resptype: 0xE074, reqBuf: 0xE1CE, reqLen: 0xE1CA}, org)
	if p05[0] != 0x74 || p05[1] != 0xE0 {
		t.Fatalf("05 resptype % X", p05[:2])
	}
	if p05[6] != 0xCE || p05[7] != 0xE1 || p05[8] != 0xCA || p05[9] != 0xE1 {
		t.Fatalf("05 buf/len % X", p05[6:10])
	}
	p06 := buildParamBlock(bootrom{resptype: 0xE074, reqBuf: 0xE1CC, reqLen: 0xE1C8}, org)
	if p06[6] != 0xCC || p06[8] != 0xC8 {
		t.Fatalf("06 % X", p06)
	}
	tab := buildDistTable()
	if len(tab) != 160 || tab[0] != 0x00 || tab[1] != 0x7B || tab[2] != 0x38 || tab[3] != 0x00 {
		t.Fatalf("table % X", tab[:4])
	}
	sw := tableFar(segAddr(handlerTable))
	if sw != [4]byte{0x00, 0x3A, 0xE1, 0x00} {
		t.Fatalf("swing % X", sw[:])
	}
	// stock 551: EXTP 0x206:0x2762 → 0x81A762
	if got := tableFar(0x81A762); got != [4]byte{0x62, 0x27, 0x06, 0x02} {
		t.Fatalf("stock % X", got[:])
	}
}

func TestSampleFastNoAlloc(t *testing.T) {
	p, s := memReply(t, []byte{0xFE, 0x2C, 0x01})
	reqs := []fastReq{{
		near: 0x7C00, data: 2,
		vars: []placed{{out: 0, size: 2, a: 10}},
	}}
	dst := []float64{0}
	scratch := make([]byte, 8)
	allocs := testing.AllocsPerRun(40, func() {
		p.Reset()
		if err := sampleFast(s, reqs, dst, scratch); err != nil {
			t.Fatalf("sample: %v", err)
		}
	})
	if allocs != 0 {
		t.Fatalf("allocs %v", allocs)
	}
	if dst[0] != 3000 {
		t.Fatalf("val %v", dst[0])
	}
}

func TestResolveBaud(t *testing.T) {
	for _, tc := range []struct {
		safe             bool
		opt, speed, want int
		err              bool
	}{
		{true, 0, 56000, 10400, false},
		{true, 56000, 56000, 0, true},
		{false, 0, 56000, 56000, false},
		{false, 10400, 56000, 10400, false},
		{false, 0, 125000, 0, true},
	} {
		got, err := resolveBaud(tc.safe, tc.opt, tc.speed)
		if tc.err {
			if err == nil {
				t.Fatalf("%+v: want err", tc)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("%+v: got %d %v", tc, got, err)
		}
	}
}

func TestLateness(t *testing.T) {
	start := time.Unix(0, 0)
	period := 100 * time.Millisecond
	stamps := []time.Time{start, start.Add(100 * time.Millisecond), start.Add(250 * time.Millisecond)}
	if got := Lateness(stamps, period); got != 50*time.Millisecond {
		t.Fatalf("%s", got)
	}
}

func TestCSVShape(t *testing.T) {
	var b bytes.Buffer
	err := csvlog.WriteHeader(&b, csvlog.Header{ECUFile: "m.ecu", SPS: 10, Baud: 10400}, []csvlog.Col{
		{Name: "nmot", Unit: "rpm", Alias: "EngineSpeed"},
		{Name: "dwkrz_1", Unit: "kw", Alias: "IgnitionRetardCyl$2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := csvlog.AppendRow(nil, 0, []float64{800})
	b.Write(row)
	text := b.String()
	if !strings.Contains(text, "ME7-Logger") || !strings.Contains(text, "TimeStamp") {
		t.Fatal(text)
	}
	if !strings.Contains(text, "sec.ms") || !strings.Contains(text, "EngineSpeed") || !strings.Contains(text, `"IgnitionRetardCyl1"`) || strings.Contains(text, "$") {
		t.Fatal(text)
	}

	var abs bytes.Buffer
	if err := csvlog.WriteHeader(&abs, csvlog.Header{AbsTime: true, SPS: 1, Baud: 10400}, nil); err != nil {
		t.Fatal(err)
	}
	abs.Write(csvlog.AppendAbsRow(nil, time.Date(2026, 12, 4, 15, 4, 5, 123000000, time.Local), []float64{1}))
	got := abs.String()
	if !strings.Contains(got, "HH:mm:ss.SSS") || strings.Contains(got, "sec.ms") {
		t.Fatal(got)
	}
	if !strings.Contains(got, "15:04:05.123") {
		t.Fatal(got)
	}
}

func TestCPUPace(t *testing.T) {
	var buf bytes.Buffer
	opt := Options{Log: &buf}
	t0 := time.Unix(0, 0)
	p := cpuPace{name: "perffilt_w", warn: 90, slow: 95}
	if got := p.note(opt, 10, 89, t0); got != 10 || buf.Len() != 0 {
		t.Fatalf("under %d %q", got, buf.String())
	}
	if got := p.note(opt, 10, 90, t0); got != 10 || !strings.Contains(buf.String(), "perffilt_w 90%") {
		t.Fatalf("warn %d %q", got, buf.String())
	}
	buf.Reset()
	if got := p.note(opt, 10, 94, t0); got != 10 || buf.Len() != 0 {
		t.Fatalf("94 %d %q", got, buf.String())
	}
	if got := p.note(opt, 10, 95, t0); got != 5 || !strings.Contains(buf.String(), "samples per second 5") {
		t.Fatalf("cut %d %q", got, buf.String())
	}
	buf.Reset()
	if got := p.note(opt, 5, 95, t0.Add(time.Second)); got != 5 || buf.Len() != 0 {
		t.Fatalf("hold %d %q", got, buf.String())
	}
	if got := p.note(opt, 5, 95, t0.Add(cpuHold)); got != 2 || !strings.Contains(buf.String(), "samples per second 2") {
		t.Fatalf("again %d %q", got, buf.String())
	}

	buf.Reset()
	opt.NoThrottle = true
	held := cpuPace{name: "perffilt_w", warn: 90, slow: 95}
	if got := held.note(opt, 10, 95, t0); got != 10 || !strings.Contains(buf.String(), "perffilt_w 95%") || strings.Contains(buf.String(), "samples per second") {
		t.Fatalf("no-throttle %d %q", got, buf.String())
	}

	buf.Reset()
	opt.NoThrottle = false
	floor := cpuPace{name: "perffilt_w", warn: 90, slow: 95}
	if got := floor.note(opt, 1, 95, t0); got != 1 || !strings.Contains(buf.String(), "already 1/s") {
		t.Fatalf("floor %d %q", got, buf.String())
	}
	buf.Reset()
	if got := floor.note(opt, 1, 95, t0.Add(cpuHold)); got != 1 || buf.Len() != 0 {
		t.Fatalf("floor again %d %q", got, buf.String())
	}
	if cpuPaces([]csvlog.Col{{Name: "fra_w"}}, []groups.Watch{{Name: "perffilt_w", Warn: 90, Slow: 95}}) != nil {
		t.Fatal("trim")
	}
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }

// breakPort counts 5-baud start/zero bits. Read never answers.
type breakPort struct {
	kwptest.Nop
	breaks int
}

func (p *breakPort) Break(time.Duration) error {
	p.breaks++
	return nil
}

func (p *breakPort) Read([]byte) (int, error) { return 0, kwp.ErrTimeout }

func TestSlowTimeoutSkipsDoubleSlow(t *testing.T) {
	s, lines := releaseSession()
	p := s.Port.(*breakPort)
	err := connectSession(s, &ecu.File{Connect: "SLOW-0x11", DoubleSlow: true})
	if !errors.Is(err, kwp.ErrTimeout) {
		t.Fatal(err)
	}
	// Three SLOW-0x11 attempts (7 breaks each). Double slow at 0x01 would add 8.
	if p.breaks != 21 {
		t.Fatalf("breaks %d", p.breaks)
	}
	got := strings.Join(*lines, "\n")
	if !strings.Contains(got, "release 0x82 at 10400") || !strings.Contains(got, "release 0x82 at 56000") || !strings.Contains(got, "no answer") || !strings.Contains(got, "release: retry") {
		t.Fatalf("log %q", got)
	}
	if n := countLine(*lines, "release 0x82 at 10400"); n != 1 {
		t.Fatalf("10400 stops %d in %q", n, got)
	}
}

func TestReleaseRetryReturnsLaterError(t *testing.T) {
	s, lines := releaseSession()
	want := errors.New("kwp: sync 0x00")
	err := releaseRetry(s, kwp.ErrTimeout, func() error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
	if countLine(*lines, "release 0x82 at 10400") != 1 || countLine(*lines, "release: retry") != 0 {
		t.Fatalf("log %q", strings.Join(*lines, "\n"))
	}
}

func TestReleaseRetryStopsAgainWhenLive(t *testing.T) {
	s, lines := releaseSession()
	n := 0
	err := releaseRetry(s, kwp.ErrTimeout, func() error {
		n++
		if n == 1 {
			return kwp.Live(kwp.ErrTimeout)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || countLine(*lines, "release 0x82 at 10400") != 2 || countLine(*lines, "release: retry") != 1 {
		t.Fatalf("calls %d log %q", n, strings.Join(*lines, "\n"))
	}
}

func TestReleaseRetryReleasesLiveWithoutSecondInit(t *testing.T) {
	s, lines := releaseSession()
	inner := errors.New("kwp: start communication response")
	err := releaseRetry(s, kwp.Live(inner), func() error {
		t.Fatal("retried")
		return nil
	})
	if err == nil || err.Error() != inner.Error() || !errors.Is(err, kwp.ErrLive) {
		t.Fatalf("got %v", err)
	}
	if countLine(*lines, "release 0x82 at 10400") != 1 {
		t.Fatalf("log %q", strings.Join(*lines, "\n"))
	}
}

func releaseSession() (*kwp.Session, *[]string) {
	var now time.Time
	var lines []string
	s := &kwp.Session{
		Port:  &breakPort{},
		Sleep: func(time.Duration) {},
		Now: func() time.Time {
			now = now.Add(time.Second)
			return now
		},
		Log: func(format string, args ...any) {
			lines = append(lines, fmt.Sprintf(format, args...))
		},
	}
	return s, &lines
}

func countLine(lines []string, want string) int {
	n := 0
	for _, line := range lines {
		if line == want {
			n++
		}
	}
	return n
}
