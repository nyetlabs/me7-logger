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
//	ME7_BENCH_PORT      — force port (else first cu.usbserial* / ttyUSB*)
//	ME7_BENCH_BIN       — skip PN probe; use this flash image path
//
// Flow: KW1281 F6 → PartNumber/SW → matching bin under testdata/bench/images
// or ecu-corpus/images → generate.Generate (no oracle .ecu) → prefer sample.
// Flash 0x23 / KWP 0x1A may not return identity; KW1281 F6 is the fallback.

func TestBenchPreferSafe(t *testing.T) {
	require := benchRequired(t)
	port := benchPortOnly(t, require)
	roots := benchImageRoots(t)

	img, name, part, ver := benchImage(t, require, port, roots)
	t.Logf("PartNumber %s SW %s → %s (generate, no oracle .ecu)", part, ver, name)

	// Bus idle after KW1281 EOC before prefer.
	time.Sleep(3 * time.Second)

	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, require, "open %q: %v", port, err)
		return
	}
	defer p.Close()

	res, err := generate.Generate(generate.Options{
		Image: img, ImageName: name, Scale: "off",
	})
	if err != nil {
		t.Fatalf("generate %s: %v", name, err)
	}
	if res.File.Connect == "" {
		t.Fatalf("%s: generate produced empty Connect", name)
	}

	s := &kwp.Session{
		Port: p, Src: kwp.Tester,
		Kind: sessionKind(res.File.Session, 0),
	}
	if err := connectSession(s, res.File); err != nil {
		benchFail(t, require, "connect %s: %v", res.File.Connect, err)
		return
	}

	cfg := logcfg.File{
		SamplesPerSecond: 10,
		Vars:             []logcfg.Var{{Name: "nmot"}, {Name: "rl"}, {Name: "tmot"}},
	}
	blocks, cols, err := plan(res.File.Items, cfg)
	if err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := csvlog.WriteHeader(&out, csvlog.Header{
		ECUFile: name, SPS: 10, Baud: 10400, Mode: "HM0",
		Started: time.Now(), IdentNote: identNote(res.File),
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
		if err := sample(s, blocks, vals, scratch); err != nil {
			t.Fatalf("sample %d: %v", i, err)
		}
		row := csvlog.AppendRow(nil, time.Since(start).Seconds(), vals)
		if _, err := out.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	text := out.String()
	if !strings.Contains(text, "nmot") || !strings.Contains(text, "TimeStamp") {
		t.Fatalf("csv shape:\n%s", text)
	}
	t.Logf("prefer/--safe on %s (%s):\n%s", port, name, text)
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

func benchImageRoots(t *testing.T) []string {
	t.Helper()
	root := repoRoot(t)
	var dirs []string
	for _, d := range []string{
		filepath.Join(root, "testdata", "bench", "images"),
		filepath.Join(root, "ecu-corpus", "images"),
	} {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

func benchImage(t *testing.T, require bool, port string, roots []string) (img []byte, name, part, ver string) {
	t.Helper()
	if path := os.Getenv("ME7_BENCH_BIN"); path != "" {
		img, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		id := ident.Find(img)
		return img, filepath.Base(path), strings.TrimSpace(id.PartNumber), id.SWVersion
	}

	p, err := kwp.Open(port)
	if err != nil {
		benchFail(t, require, "open %q: %v", port, err)
		t.FailNow()
	}
	s := &kwp.Session{Port: p, Src: kwp.Tester}
	lines, err := s.ReadKW1281Ident()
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

	path := matchBenchBin(t, roots, part, ver)
	if path == "" {
		benchFail(t, require, "no bin for %s-%s under %v", part, ver, roots)
		t.FailNow()
	}
	img, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return img, filepath.Base(path), part, ver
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
	var byName, byIdent []string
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
		port = findBenchPort()
	}
	if port == "" {
		benchFail(t, require, "no K-line serial device (set ME7_BENCH_PORT or plug in FTDI)")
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

func findBenchPort() string {
	var patterns []string
	switch runtime.GOOS {
	case "darwin":
		patterns = []string{"/dev/cu.usbserial*", "/dev/cu.usbmodem*"}
	default:
		patterns = []string{"/dev/ttyUSB*", "/dev/ttyACM*"}
	}
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		if len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}
