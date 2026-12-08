package logger

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/ecu"
	"go.nyet.org/me7-logger/ident"
	"go.nyet.org/me7-logger/info/generate"
	"go.nyet.org/me7-logger/log/csvlog"
	"go.nyet.org/me7-logger/log/kwp"
	"go.nyet.org/me7-logger/log/logcfg"
)

// Live K-line bench against a plugged-in ME7. make test skips these.
//
//	ME7_BENCH=1         — run; fail if the cable or ECU does not answer
//	ME7_BENCH_PORT      — force port (else first FTDI/CH340 cu.*/ttyUSB*)
//	ME7_BENCH_BIN       — skip PN probe; flash image for generate
//	ME7_BENCH_NO_ECHO=1 — Session.NoEcho (CH340 adapters that do not loop TX)
//	ME7_BENCH_V         — logger trace 0..3 (default 1, same as me7logger -v)
//	ME7_BENCH_LATENCY   — milliseconds. On darwin a number is applied (IOSSDATALAT).
//	                      Elsewhere it only labels the log; set the driver timer yourself.
//
// Always: ORI bin → me7info generate → prefer or fast. No committed .ecu.

func TestBenchPreferSafe(t *testing.T) {
	benchRequired(t)
	port := benchPortOnly(t)
	f, name := benchGenerate(t, port)
	benchPreferSample(t, port, f, name)
}

func TestBenchFast(t *testing.T) {
	benchRequired(t)
	port := benchPortOnly(t)
	f, name := benchGenerate(t, port)
	benchFastSample(t, port, f, name)
}

// benchGenerate loads a flash image (ME7_BENCH_BIN or KW1281→match) and runs generate.
func benchGenerate(t *testing.T, port string) (*ecu.File, string) {
	t.Helper()
	img, name, part, ver := benchImage(t, port, benchImageRoots(t))
	t.Logf("PartNumber %s SW %s → %s (generate)", part, ver, name)
	res, err := generate.Generate(generate.Options{Image: img, ImageName: name, Scale: "off"})
	if err != nil {
		t.Fatalf("generate %s: %v", name, err)
	}
	return res.File, name
}

func TestBenchBaudBounce(t *testing.T) {
	benchRequired(t)
	port := benchPortOnly(t)
	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, "open %q: %v", port, err)
		return
	}
	benchTuneLatency(t, p)
	defer p.Close()
	if err := p.SetBaud(56000); err != nil {
		t.Fatalf("10400->56000: %v", err)
	}
	if err := p.SetBaud(10400); err != nil {
		t.Fatalf("56000->10400: %v", err)
	}
}

// benchDrop56000 asks the ECU to leave the session, then puts the port back
// at 10400 so the next KW1281 ident is not talking to a 56000 bus.
func benchDrop56000(t *testing.T, s *kwp.Session) {
	t.Helper()
	t.Log("stop comm, baud 10400")
	_ = s.End()
}

// benchFinish is deferred at connect, before the handler restore, so 0x82
// runs once after the distributor is put back.
func benchFinish(t *testing.T, p kwp.Port, s *kwp.Session) {
	t.Helper()
	benchDrop56000(t, s)
	_ = p.Close()
}

// benchSettle waits out the post-session gap so the next init is not a false timeout.
func benchSettle(t *testing.T) {
	t.Helper()
	t.Log("settle 5s")
	time.Sleep(5 * time.Second)
}

func benchNoEcho() bool { return os.Getenv("ME7_BENCH_NO_ECHO") == "1" }

// benchOpt is the logger trace for this run. ME7_BENCH_V is 0..3; default 1.
func benchOpt(t *testing.T) Options {
	t.Helper()
	n := 1
	if v := strings.TrimSpace(os.Getenv("ME7_BENCH_V")); v != "" {
		i, err := strconv.Atoi(v)
		if err != nil || i < 0 || i > 3 {
			t.Fatalf("ME7_BENCH_V %q wants 0..3", v)
		}
		n = i
	}
	return Options{Verbose: n}
}

// benchHandler raises LogSpeed, installs the handler, and writes fast arrays.
// stop restores the distributor. The caller defers benchFinish first so 0x82
// runs once after that restore.
func benchHandler(t *testing.T, s *kwp.Session, p kwp.Port, f *ecu.File, blocks []block) (baud int, reqs []fastReq, stop func()) {
	t.Helper()
	opt := benchOpt(t)
	baud, err := resolveBaud(false, 0, f.LogSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if baud == 56000 {
		ok, err := raise56000(s, p, opt)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			baud = 10400
		}
	}
	inst, err := installHandler(s, opt)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	stop = func() { _ = inst.restore(s) }
	reqs, _, err = planFast(blocks)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	s.Pace()
	if err := writeFastArrays(s, reqs, opt); err != nil {
		stop()
		t.Fatalf("fast arrays: %v", err)
	}
	return baud, reqs, stop
}

func benchConnect(t *testing.T, port string, f *ecu.File, name string) (kwp.Port, *kwp.Session) {
	t.Helper()
	if f.Connect == "" {
		t.Fatalf("%s: empty Connect", name)
	}
	benchSettle(t)
	t.Logf("open %s", port)
	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, "open %q: %v", port, err)
		t.FailNow()
	}
	benchTuneLatency(t, p)
	s := &kwp.Session{
		Port: p, Src: kwp.Tester, Kind: sessionKind(f.Session, 0),
		NoEcho: benchNoEcho(), SoftContinue: f.SoftContinue, Level3Add: f.SecurityAdd,
	}
	t.Logf("connect %s", f.Connect)
	if err := connectSession(s, f); err != nil {
		_ = p.Close()
		benchFail(t, "connect %s: %v", f.Connect, err)
		t.FailNow()
	}
	return p, s
}

func benchPlan(t *testing.T, f *ecu.File) ([]block, []csvlog.Col) {
	t.Helper()
	blocks, cols, err := plan(f.Items, logcfg.File{
		SamplesPerSecond: 10,
		Vars:             []logcfg.Var{{Name: "nmot"}, {Name: "rl"}, {Name: "tmot"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return blocks, cols
}

func benchPreferSample(t *testing.T, port string, f *ecu.File, name string) {
	t.Helper()
	p, s := benchConnect(t, port, f, name)
	defer benchFinish(t, p, s)
	s.Pace()
	if data, err := s.ReadECUIdentification(0x9B); err != nil {
		t.Logf("0x1A 9B: %v", err)
	} else {
		t.Logf("0x1A 9B %q", data)
	}
	blocks, cols := benchPlan(t, f)
	take := func(vals []float64, scratch []byte) error { return sample(s, blocks, vals, scratch) }
	if f.SoftContinue {
		err := take(make([]float64, len(cols)), make([]byte, 254))
		if n := kwp.AsNegResponse(err); n != nil && n.SID == 0x23 && n.NRC == 0x11 {
			t.Logf("SoftContinue Active=0x%02X: 0x23 SNS 0x11 (Connect OK; no stock sample)", s.Active)
			return
		}
		if err != nil {
			benchFail(t, "SoftContinue sample: %v", err)
			return
		}
	}
	text := benchCSV(t, s, name, 10400, "HM0", f, cols, take)
	t.Logf("prefer/--safe on %s (%s):\n%s", port, name, text)
}

func TestBenchRatePreferSafe(t *testing.T) { benchRunRate(t, true, 5, 40, benchPlan) }

func TestBenchRateFast(t *testing.T) { benchRunRate(t, false, 20, 40, benchPlan) }

func TestBenchTypical(t *testing.T) { benchRunRate(t, false, 10, 10, benchTypical) }

func benchRunRate(t *testing.T, safe bool, sps, n int, planFn func(*testing.T, *ecu.File) ([]block, []csvlog.Col)) {
	t.Helper()
	benchRequired(t)
	port := benchPortOnly(t)
	f, name := benchGenerate(t, port)
	blocks, cols := planFn(t, f)
	benchRate(t, port, f, name, safe, sps, n, blocks, cols)
}

func benchTypical(t *testing.T, f *ecu.File) ([]block, []csvlog.Col) {
	t.Helper()
	g, err := config.LoadGroups("")
	if err != nil {
		t.Fatal(err)
	}
	vars, warns, err := expand(f.Items, logcfg.File{}, g, nil, false)
	for _, w := range warns {
		t.Log(w)
	}
	if err != nil {
		t.Fatal(err)
	}
	blocks, cols, err := plan(f.Items, logcfg.File{Vars: vars})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("@Typical %d column(s), %d block(s)", len(cols), len(blocks))
	return blocks, cols
}

func benchRate(t *testing.T, port string, f *ecu.File, name string, safe bool, sps, n int, blocks []block, cols []csvlog.Col) {
	t.Helper()
	p, s := benchConnect(t, port, f, name)
	defer benchFinish(t, p, s)
	take := func(vals []float64, scratch []byte) error { return sample(s, blocks, vals, scratch) }
	baud := 10400
	mode := "HM0"
	if !safe {
		var reqs []fastReq
		var stop func()
		baud, reqs, stop = benchHandler(t, s, p, f, blocks)
		defer stop()
		take = func(vals []float64, scratch []byte) error { return sampleFast(s, reqs, vals, scratch) }
		mode = "HM0-fast"
	} else if f.SoftContinue {
		err := take(make([]float64, len(cols)), make([]byte, 254))
		if nrc := kwp.AsNegResponse(err); nrc != nil && nrc.SID == 0x23 && nrc.NRC == 0x11 {
			t.Logf("SoftContinue 0x23 SNS; skip rate")
			return
		}
		if err != nil {
			benchFail(t, "sample: %v", err)
			return
		}
	}
	period := time.Second / time.Duration(sps)
	vals := make([]float64, len(cols))
	scratch := make([]byte, 254)
	stamps := make([]time.Time, 0, n)
	start := time.Now()
	for i := 0; i < n; i++ {
		next := start.Add(time.Duration(i) * period)
		for time.Now().Before(next) {
		}
		t.Logf("sample %d/%d", i+1, n)
		if err := take(vals, scratch); err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
		stamps = append(stamps, time.Now())
	}
	elapsed := stamps[len(stamps)-1].Sub(stamps[0])
	achieved := float64(len(stamps)-1) / elapsed.Seconds()
	late := Lateness(stamps, period)
	t.Logf("rate %s %s mode=%s baud=%d want=%d sps n=%d achieved=%.2f max_late=%v",
		port, name, mode, baud, sps, n, achieved, late)
}

func benchFastSample(t *testing.T, port string, f *ecu.File, name string) {
	t.Helper()
	p, s := benchConnect(t, port, f, name)
	defer benchFinish(t, p, s)
	blocks, cols := benchPlan(t, f)
	baud, reqs, stop := benchHandler(t, s, p, f, blocks)
	defer stop()
	text := benchCSV(t, s, name, baud, "HM0-fast", f, cols, func(vals []float64, scratch []byte) error {
		return sampleFast(s, reqs, vals, scratch)
	})
	t.Logf("fast on %s (%s) baud=%d:\n%s", port, name, baud, text)
}

func TestBenchPhases(t *testing.T) {
	benchRequired(t)
	port := benchPortOnly(t)
	f, name := benchGenerate(t, port)
	benchPhases(t, port, f, name)
}

// benchPhases logs an unpaced 0xBE split: write, echo, first response byte, frame.
// No scheduler wait. benchConnect already applied ME7_BENCH_LATENCY.
func benchPhases(t *testing.T, port string, f *ecu.File, name string) {
	t.Helper()
	p, s := benchConnect(t, port, f, name)
	defer benchFinish(t, p, s)
	if runtime.GOOS == "darwin" && os.Getenv("ME7_BENCH_LATENCY") != "" {
		defer func() { _ = applyBenchLatency(p, 16*time.Millisecond) }()
	}
	blocks, cols := benchPlan(t, f)
	baud, reqs, stop := benchHandler(t, s, p, f, blocks)
	defer stop()
	if len(reqs) != 1 {
		t.Fatalf("phase bench wants one 0xBE, got %d", len(reqs))
	}
	timer := benchLatency(port)
	s.Phases = &kwp.Phases{}
	vals := make([]float64, len(cols))
	scratch := make([]byte, 254)
	const n = 8
	var sum kwp.Phases
	for i := 0; i < n; i++ {
		t.Logf("sample %d/%d", i+1, n)
		if err := sampleFast(s, reqs, vals, scratch); err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
		ph := *s.Phases
		sum.Write += ph.Write
		sum.Echo += ph.Echo
		sum.First += ph.First
		sum.Frame += ph.Frame
		t.Logf("phase %d write=%s echo=%s first=%s frame=%s total=%s",
			i, ph.Write, ph.Echo, ph.First, ph.Frame, ph.Write+ph.Echo+ph.First+ph.Frame)
	}
	mean := kwp.Phases{
		Write: sum.Write / n,
		Echo:  sum.Echo / n,
		First: sum.First / n,
		Frame: sum.Frame / n,
	}
	total := mean.Write + mean.Echo + mean.First + mean.Frame
	leg, best := "write", mean.Write
	if mean.Echo > best {
		leg, best = "echo", mean.Echo
	}
	if mean.First > best {
		leg, best = "first", mean.First
	}
	if mean.Frame > best {
		leg = "frame"
	}
	t.Logf("phase mean %s baud=%d timer=%s leg=%s write=%s echo=%s first=%s frame=%s total=%s",
		name, baud, timer, leg, mean.Write, mean.Echo, mean.First, mean.Frame, total)
}

// benchTuneLatency applies a numeric ME7_BENCH_LATENCY on darwin, right after
// open, so the FTDI register is set before the first echo read. A bad value
// closes p and fails the test.
func benchTuneLatency(t *testing.T, p kwp.Port) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		return
	}
	v := strings.TrimSpace(os.Getenv("ME7_BENCH_LATENCY"))
	if v == "" {
		return
	}
	ms, err := strconv.Atoi(v)
	if err != nil || ms < 1 || ms > 255 {
		_ = p.Close()
		t.Fatalf("ME7_BENCH_LATENCY %q wants 1..255", v)
	}
	if err := applyBenchLatency(p, time.Duration(ms)*time.Millisecond); err != nil {
		_ = p.Close()
		t.Fatal(err)
	}
}

// benchLatency is ME7_BENCH_LATENCY, else the Linux usb-serial latency_timer.
// Darwin has no sysfs knob; an empty result is "unset".
func benchLatency(port string) string {
	if v := strings.TrimSpace(os.Getenv("ME7_BENCH_LATENCY")); v != "" {
		return v + "ms"
	}
	b, err := os.ReadFile(filepath.Join("/sys/bus/usb-serial/devices", filepath.Base(port), "latency_timer"))
	if err != nil {
		return "unset"
	}
	return strings.TrimSpace(string(b)) + "ms"
}

func benchCSV(t *testing.T, s *kwp.Session, name string, baud int, mode string, f *ecu.File, cols []csvlog.Col, take func([]float64, []byte) error) string {
	t.Helper()
	var out bytes.Buffer
	if err := csvlog.WriteHeader(&out, csvlog.Header{
		ECUFile: name, SPS: 10, Baud: baud, Mode: mode,
		Started: time.Now(), IdentNote: identNote(f),
	}, cols); err != nil {
		t.Fatal(err)
	}
	vals := make([]float64, len(cols))
	scratch := make([]byte, 254)
	start := time.Now()
	for i := 0; i < 3; i++ {
		if i > 0 {
			s.Pace()
		}
		t.Logf("sample %d/3", i+1)
		if err := take(vals, scratch); err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
		if _, err := out.Write(csvlog.AppendRow(nil, time.Since(start).Seconds(), vals)); err != nil {
			t.Fatal(err)
		}
	}
	text := out.String()
	if !strings.Contains(text, "nmot") || !strings.Contains(text, "TimeStamp") {
		t.Fatalf("csv shape:\n%s", text)
	}
	return text
}

func benchImageRoots(t *testing.T) []string {
	t.Helper()
	return existingDirs(t, "testdata/bench/images", "ecu-corpus/images")
}

func existingDirs(t *testing.T, rels ...string) []string {
	t.Helper()
	root := repoRoot(t)
	var dirs []string
	for _, rel := range rels {
		d := filepath.Join(root, filepath.FromSlash(rel))
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

func benchImage(t *testing.T, port string, roots []string) (img []byte, name, part, ver string) {
	t.Helper()
	if path := os.Getenv("ME7_BENCH_BIN"); path != "" {
		if !filepath.IsAbs(path) {
			path = filepath.Join(repoRoot(t), path)
		}
		img, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		id := ident.Find(img)
		return img, filepath.Base(path), strings.TrimSpace(id.PartNumber), id.SWVersion
	}
	part, ver = benchKW1281(t, port)
	path := matchBenchBin(t, roots, part, ver)
	if path == "" {
		benchFail(t, "no bin for %s-%s under %v", part, ver, roots)
		t.FailNow()
	}
	img, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return img, filepath.Base(path), part, ver
}

func benchKW1281(t *testing.T, port string) (part, ver string) {
	t.Helper()
	benchSettle(t)
	t.Logf("open %s", port)
	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, "open %q: %v", port, err)
		t.FailNow()
	}
	benchTuneLatency(t, p)
	t.Logf("KW1281 ident %s", port)
	lines, err := (&kwp.Session{
		Port: p, Src: kwp.Tester, NoEcho: benchNoEcho(),
	}).ReadKW1281Ident()
	_ = p.Close()
	if err != nil {
		benchFail(t, "KW1281 ident on %s: %v", port, err)
		t.FailNow()
	}
	part, ver = parseIdentFromKW1281(lines)
	if part == "" {
		benchFail(t, "no PartNumber in KW1281 F6 %q", lines)
		t.FailNow()
	}
	return part, ver
}

var (
	partLineRE = regexp.MustCompile(`^[0-9A-Z]{3}[0-9]{6}[0-9A-Z]{0,3}$`)
	verLineRE  = regexp.MustCompile(`^[0-9]{4}$`)
)

func parseIdentFromKW1281(lines []string) (part, ver string) {
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if part == "" && partLineRE.MatchString(s) {
			part = s
			continue
		}
		if ver == "" && verLineRE.MatchString(s) {
			ver = s
		}
	}
	return part, ver
}

func matchBenchBin(t *testing.T, roots []string, part, ver string) string {
	t.Helper()
	stem := ""
	if ver != "" {
		stem = part + "-" + ver + ".bin"
	}
	var byName []string
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".bin") {
				return nil
			}
			base := filepath.Base(path)
			if stem != "" && base == stem {
				byName = append(byName, path)
				return nil
			}
			if stem == "" && strings.HasPrefix(base, part+"-") {
				byName = append(byName, path)
			}
			return nil
		})
	}
	if len(byName) > 0 {
		return byName[0] // roots order: testdata/bench before ecu-corpus
	}
	var byIdent []string
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".bin") {
				return nil
			}
			img, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			id := ident.Find(img)
			if strings.TrimSpace(id.PartNumber) != part {
				return nil
			}
			if ver != "" && id.SWVersion != ver {
				return nil
			}
			byIdent = append(byIdent, path)
			return nil
		})
	}
	if len(byIdent) == 0 {
		return ""
	}
	sort.Strings(byIdent)
	return byIdent[0]
}

func benchRequired(t *testing.T) {
	t.Helper()
	if os.Getenv("ME7_BENCH") != "1" {
		t.Skip("set ME7_BENCH=1")
	}
}

func benchPortOnly(t *testing.T) string {
	t.Helper()
	port := os.Getenv("ME7_BENCH_PORT")
	if port == "" {
		port = kwp.FindUSBSerial()
	}
	if port == "" {
		benchFail(t, "no K-line serial device (set ME7_BENCH_PORT or plug in FTDI/CH340)")
		t.FailNow()
	}
	return port
}

func benchFail(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Fatalf(format, args...)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}
