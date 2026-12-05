package logger

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"go.nyet.org/me7-logger/ecu"
	"go.nyet.org/me7-logger/ident"
	"go.nyet.org/me7-logger/info/generate"
	"go.nyet.org/me7-logger/log/csvlog"
	"go.nyet.org/me7-logger/log/kwp"
	"go.nyet.org/me7-logger/log/logcfg"
)

// Live K-line bench against a plugged-in ME7.
//
//	ME7_BENCH unset     — run when a serial device answers
//	ME7_BENCH=1         — require hardware (fail if missing / no answer)
//	ME7_BENCH=0         — always skip
//	ME7_BENCH_PORT      — force port (else first FTDI/CH340 cu.*/ttyUSB*)
//	ME7_BENCH_BIN       — skip PN probe; flash image for generate
//	ME7_BENCH_NO_ECHO=1 — Session.NoEcho (CH340 adapters that do not loop TX)
//
// Always: ORI bin → me7info generate → prefer or fast. No committed .ecu.

func TestBenchPreferSafe(t *testing.T) {
	require := benchRequired(t)
	port := benchPortOnly(t, require)
	f, name := benchGenerate(t, require, port)
	benchPreferSample(t, require, port, f, name)
}

func TestBenchFast(t *testing.T) {
	require := benchRequired(t)
	port := benchPortOnly(t, require)
	f, name := benchGenerate(t, require, port)
	benchFastSample(t, require, port, f, name)
}

// benchGenerate loads a flash image (ME7_BENCH_BIN or KW1281→match) and runs generate.
func benchGenerate(t *testing.T, require bool, port string) (*ecu.File, string) {
	t.Helper()
	img, name, part, ver := benchImage(t, require, port, benchImageRoots(t))
	t.Logf("PartNumber %s SW %s → %s (generate)", part, ver, name)
	res, err := generate.Generate(generate.Options{Image: img, ImageName: name, Scale: "off"})
	if err != nil {
		t.Fatalf("generate %s: %v", name, err)
	}
	return res.File, name
}

func TestBenchBaudBounce(t *testing.T) {
	require := benchRequired(t)
	port := benchPortOnly(t, require)
	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, require, "open %q: %v", port, err)
		return
	}
	defer p.Close()
	if err := p.SetBaud(56000); err != nil {
		t.Fatalf("10400->56000: %v", err)
	}
	if err := p.SetBaud(10400); err != nil {
		t.Fatalf("56000->10400: %v", err)
	}
}

// benchSettle waits out the post-session gap so the next init is not a false timeout.
func benchSettle() { time.Sleep(5 * time.Second) }

func benchNoEcho() bool { return os.Getenv("ME7_BENCH_NO_ECHO") == "1" }

func benchConnect(t *testing.T, require bool, port string, f *ecu.File, name string) (kwp.Port, *kwp.Session) {
	t.Helper()
	if f.Connect == "" {
		t.Fatalf("%s: empty Connect", name)
	}
	benchSettle()
	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, require, "open %q: %v", port, err)
		t.FailNow()
	}
	s := &kwp.Session{
		Port: p, Src: kwp.Tester, Kind: sessionKind(f.Session, 0),
		NoEcho: benchNoEcho(), SoftContinue: f.SoftContinue, Level3Add: f.SecurityAdd,
	}
	if err := connectSession(s, f); err != nil {
		_ = p.Close()
		benchFail(t, require, "connect %s: %v", f.Connect, err)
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

func benchPreferSample(t *testing.T, require bool, port string, f *ecu.File, name string) {
	t.Helper()
	p, s := benchConnect(t, require, port, f, name)
	defer p.Close()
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
			benchFail(t, require, "SoftContinue sample: %v", err)
			return
		}
	}
	text := benchCSV(t, s, name, 10400, "HM0", f, cols, take)
	t.Logf("prefer/--safe on %s (%s):\n%s", port, name, text)
}

func TestBenchRatePreferSafe(t *testing.T) {
	require := benchRequired(t)
	port := benchPortOnly(t, require)
	f, name := benchGenerate(t, require, port)
	benchRate(t, require, port, f, name, true, 5, 40)
}

func TestBenchRateFast(t *testing.T) {
	require := benchRequired(t)
	port := benchPortOnly(t, require)
	f, name := benchGenerate(t, require, port)
	benchRate(t, require, port, f, name, false, 20, 40)
}

func benchRate(t *testing.T, require bool, port string, f *ecu.File, name string, safe bool, sps, n int) {
	t.Helper()
	p, s := benchConnect(t, require, port, f, name)
	defer p.Close()
	blocks, cols := benchPlan(t, f)
	take := func(vals []float64, scratch []byte) error { return sample(s, blocks, vals, scratch) }
	baud := 10400
	mode := "HM0"
	if !safe {
		var err error
		baud, err = resolveBaud(false, 0, f.LogSpeed)
		if err != nil {
			t.Fatal(err)
		}
		if baud == 56000 {
			ok, err := raise56000(s, p)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				baud = 10400
			}
		}
		inst, err := installHandler(s, Options{})
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		defer func() { _ = inst.restore(s) }()
		reqs, _, err := planFast(blocks)
		if err != nil {
			t.Fatal(err)
		}
		s.Pace()
		if err := writeFastArrays(s, reqs); err != nil {
			t.Fatalf("fast arrays: %v", err)
		}
		take = func(vals []float64, scratch []byte) error { return sampleFast(s, reqs, vals, scratch) }
		mode = "HM0-fast"
	} else if f.SoftContinue {
		err := take(make([]float64, len(cols)), make([]byte, 254))
		if nrc := kwp.AsNegResponse(err); nrc != nil && nrc.SID == 0x23 && nrc.NRC == 0x11 {
			t.Logf("SoftContinue 0x23 SNS; skip rate")
			return
		}
		if err != nil {
			benchFail(t, require, "sample: %v", err)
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

func benchFastSample(t *testing.T, require bool, port string, f *ecu.File, name string) {
	t.Helper()
	p, s := benchConnect(t, require, port, f, name)
	defer p.Close()
	baud, err := resolveBaud(false, 0, f.LogSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if baud == 56000 {
		ok, err := raise56000(s, p)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			baud = 10400
		}
	}
	inst, err := installHandler(s, Options{})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	defer func() { _ = inst.restore(s) }()
	blocks, cols := benchPlan(t, f)
	reqs, _, err := planFast(blocks)
	if err != nil {
		t.Fatal(err)
	}
	s.Pace()
	if err := writeFastArrays(s, reqs); err != nil {
		t.Fatalf("fast arrays: %v", err)
	}
	text := benchCSV(t, s, name, baud, "HM0-fast", f, cols, func(vals []float64, scratch []byte) error {
		return sampleFast(s, reqs, vals, scratch)
	})
	t.Logf("fast on %s (%s) baud=%d:\n%s", port, name, baud, text)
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

func benchImage(t *testing.T, require bool, port string, roots []string) (img []byte, name, part, ver string) {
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
	part, ver = benchKW1281(t, require, port)
	path := matchBenchBin(t, roots, part, ver)
	if path == "" {
		benchFail(t, require, "no bin for %s-%s under %v", part, ver, roots)
		t.FailNow()
	}
	img, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return img, filepath.Base(path), part, ver
}

func benchKW1281(t *testing.T, require bool, port string) (part, ver string) {
	t.Helper()
	benchSettle()
	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, require, "open %q: %v", port, err)
		t.FailNow()
	}
	lines, err := (&kwp.Session{
		Port: p, Src: kwp.Tester, NoEcho: benchNoEcho(),
	}).ReadKW1281Ident()
	_ = p.Close()
	if err != nil {
		benchFail(t, require, "KW1281 ident on %s: %v", port, err)
		t.FailNow()
	}
	part, ver = parseIdentFromKW1281(lines)
	if part == "" {
		benchFail(t, require, "no PartNumber in KW1281 F6 %q", lines)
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

func benchRequired(t *testing.T) bool {
	t.Helper()
	switch os.Getenv("ME7_BENCH") {
	case "0", "false", "no":
		t.Skip("ME7_BENCH=0")
	}
	return os.Getenv("ME7_BENCH") == "1"
}

func benchPortOnly(t *testing.T, require bool) string {
	t.Helper()
	port := os.Getenv("ME7_BENCH_PORT")
	if port == "" {
		port = kwp.FindUSBSerial()
	}
	if port == "" {
		benchFail(t, require, "no K-line serial device (set ME7_BENCH_PORT or plug in FTDI/CH340)")
		t.FailNow()
	}
	return port
}

func benchFail(t *testing.T, require bool, format string, args ...any) {
	t.Helper()
	if require {
		t.Fatalf(format, args...)
	}
	t.Skipf(format, args...)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}
