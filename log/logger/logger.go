// Package logger samples RAM over KWP2000 and writes a CSV log.
// The default path matches ME7Logger: install the embedded RAM handler and
// log at .ecu LogSpeed. --safe keeps stock 0x23 at 10400.
package logger

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.nyet.org/me7-logger/ecu"
	"go.nyet.org/me7-logger/log/csvlog"
	"go.nyet.org/me7-logger/log/groups"
	"go.nyet.org/me7-logger/log/kwp"
	"go.nyet.org/me7-logger/log/logcfg"
	"go.nyet.org/me7-logger/record"
)

// Options is one logging run. The definition is always the .ecu at MyECU
// (me7info ecu output); the logger does not read a flash bin.
type Options struct {
	Cfg   logcfg.File
	MyECU string
	SPS   int
	Baud  int
	// Count stops after this many samples. Negative means until cancel; 0 is
	// connect/ident only (header, no data rows).
	Count  int
	NoEcho bool // see kwp.Session.NoEcho
	// Session overrides File.Session when nonzero (--session). Zero keeps the
	// .ecu value from me7info ecu (also zero means stock 0x81).
	Session byte
	// Safe forces stock 0x23 sampling at 10400 (no handler, no baud switch).
	Safe bool
	// AbsTime writes clock-of-day TIME (HH:mm:ss.SSS); default is relative sec.ms.
	AbsTime bool
	// Align delays the first sample to the next wall-clock second.
	Align bool
	// NoHeader skips the ME7Logger comment block and three header rows.
	NoHeader bool
	// Verbose is stderr detail: 1 steps, 2 addresses/sizes, 3 hex dumps.
	Verbose int
	// Log receives verbose and SafeOnly warning lines. Nil uses os.Stderr.
	Log io.Writer
	// Groups are -g names, appended after the cfg groups.
	Groups []string
	// All logs every measurement in the .ecu. Same as @All.
	All bool
	// NoThrottle keeps the requested sample rate when a watched column is high.
	NoThrottle bool
	// Quiet skips stderr that is not an error. -v still prints.
	Quiet bool
	// Live receives the -R transcript and each sample row. Nil is off.
	// It must not be the CSV writer: -R with -o - is refused.
	Live io.Writer
	// CfgPath is the config file named on the live transcript.
	CfgPath string
	// stat is the live status line for this run. Nil when the run has none.
	stat *statLine
}

// Run loads the .ecu definition, then dials the port and samples.
// dial is not called when Connect is empty or the definition fails.
func Run(ctx context.Context, opt Options, dial func() (kwp.Port, error), w io.Writer) error {
	f, err := definition(opt)
	if err != nil {
		return err
	}
	if f.Connect == "" {
		return fmt.Errorf("ecu has no Connect value; set Connect in the .ecu or add the slow-init needle from config/units.yaml")
	}
	if f.SafeOnly && !opt.Safe {
		opt.warn("SafeOnly: no Session 0x86; using stock 0x23 at 10400 (pass --safe to silence)")
		opt.Safe = true
	}

	baud, err := resolveBaud(opt.Safe, opt.Baud, f.LogSpeed)
	if err != nil {
		return err
	}
	opt.vlog(1, "Connect=%s Session=0x%02X LogSpeed=%d wantBaud=%d",
		f.Connect, sessionKind(f.Session, opt.Session), f.LogSpeed, baud)

	g, err := groups.Load("")
	if err != nil {
		return err
	}
	stampGroups(f.Items, g)
	vars, warns, err := expand(f.Items, opt.Cfg, g, opt.Groups, opt.All)
	for _, w := range warns {
		opt.vlog(1, "%s", w)
	}
	if err != nil {
		return err
	}
	cfg := opt.Cfg
	cfg.Vars = vars
	blocks, cols, err := plan(f.Items, cfg)
	if err != nil {
		return err
	}

	if dial == nil {
		return fmt.Errorf("no serial port")
	}
	port, err := dial()
	if err != nil {
		return err
	}
	defer port.Close()
	if u, ok := port.(interface {
		DebugUSB(func(int, string, ...any))
	}); ok {
		u.DebugUSB(func(level int, format string, args ...any) { opt.vlog(level, format, args...) })
	}
	sess := &kwp.Session{
		Port: port, Src: kwp.Tester, NoEcho: opt.NoEcho,
		Kind: sessionKind(f.Session, opt.Session), SoftContinue: f.SoftContinue,
		Level3Add: f.SecurityAdd,
		Log:       func(format string, args ...any) { opt.vlog(1, format, args...) },
	}
	opt.vlog(1, "connecting")
	if err := connectSession(sess, f); err != nil {
		return err
	}
	opt.vlog(1, "connected tgt=0x%02X session=0x%02X soft=%v", sess.Tgt, sess.Active, f.SoftContinue)
	// 0x82 on every opened session. Placed before handler restore so that
	// runs first. End waits for the reply and, after 56000, returns the
	// port to 10400 before close.
	defer func() {
		msg := "stop communication"
		if err := sess.End(); err != nil {
			msg += ": " + err.Error()
		}
		opt.vlog(1, "%s", msg)
	}()
	if !opt.Safe && sess.Active != 0x86 {
		opt.warn("Session 0x86 refused (active 0x%02X); stock 0x23 at 10400", sess.Active)
		opt.Safe = true
	}
	if opt.Safe {
		blocks, _, err = planCap(f.Items, cfg, 64)
		if err != nil {
			return err
		}
	}

	sps := opt.SPS
	if sps == 0 {
		sps = opt.Cfg.SamplesPerSecond
	}
	ecuName := opt.Cfg.ECU
	if ecuName == "" {
		ecuName = "ecu"
	}
	note := identNote(f)
	if sps < 1 || sps > 50 {
		return fmt.Errorf("samples per second %d wants 1..50", sps)
	}
	opt.startLine(len(cols), sps)

	// Ident-only: connect + header, no handler / samples.
	if opt.Count == 0 {
		note = withLiveIdent(sess, note, "")
		if err := writeLive(opt.Live, opt.CfgPath, opt.MyECU, f.Connect, "HM0", 10400, sps, note, cols); err != nil {
			return err
		}
		return writeCSVHeader(w, opt, ecuName, sps, 10400, "HM0", note, cols)
	}

	logBaud := 10400
	mode := "HM0"
	var reqs []fastReq
	if !opt.Safe {
		var dataBytes int
		reqs, dataBytes, err = planFast(blocks)
		if err != nil {
			return err
		}
		opt.vlog(2, "fast plan: %d block(s) -> %d data byte(s) in %d request(s)",
			len(blocks), dataBytes, len(reqs))
		opt.warnFastReqs(len(reqs), dataBytes)
		suffix := ""
		if baud == 56000 {
			ok, err := raise56000(sess, port, opt)
			if err != nil {
				return err
			}
			if !ok {
				suffix = "ECU refused LogSpeed 56000; logging at 10400\n"
			} else {
				logBaud = 56000
			}
		}
		note = withLiveIdent(sess, note, suffix)
		inst, err := installHandler(sess, opt)
		if err != nil {
			return err
		}
		defer func() { _ = inst.restore(sess) }()
		sess.Pace()
		if err := writeFastArrays(sess, reqs, opt); err != nil {
			return err
		}
		mode = "HM0-fast"
	} else {
		opt.vlog(1, "safe mode: stock 0x23 at 10400")
		suffix := ""
		if f.LogSpeed != 0 && f.LogSpeed != 10400 {
			suffix = fmt.Sprintf("ECU LogSpeed %d ignored with --safe; logging at 10400\n", f.LogSpeed)
		}
		note = withLiveIdent(sess, note, suffix)
	}
	opt.vlog(1, "mode=%s baud=%d", mode, logBaud)
	if err := writeCSVHeader(w, opt, ecuName, sps, logBaud, mode, note, cols); err != nil {
		return err
	}
	if err := writeLive(opt.Live, opt.CfgPath, opt.MyECU, f.Connect, mode, logBaud, sps, note, cols); err != nil {
		return err
	}

	vals := make([]float64, len(cols))
	scratch := make([]byte, 254)
	row := make([]byte, 0, 4096)
	start := time.Now()
	if opt.Align {
		start = start.Truncate(time.Second).Add(time.Second)
		if err := waitUntil(ctx, start); err != nil {
			return nil
		}
	}
	anchor := start
	tick := 0
	period := time.Second / time.Duration(sps)
	paces := cpuPaces(cols, g.Watch)
	st := startLive(&opt, cols)
	defer st.brk()
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return nil
		}
		if opt.Safe {
			err = sample(sess, blocks, vals, scratch)
		} else {
			err = sampleFast(sess, reqs, vals, scratch)
		}
		if err != nil {
			return err
		}
		now := time.Now()
		if opt.AbsTime {
			row = csvlog.AppendAbsRow(row[:0], now, vals)
		} else {
			row = csvlog.AppendRow(row[:0], time.Since(start).Seconds(), vals)
		}
		if _, err := w.Write(row); err != nil {
			return err
		}
		if opt.Live != nil {
			if _, err := opt.Live.Write(row); err != nil {
				return err
			}
		}
		for i := range paces {
			next := paces[i].note(opt, sps, vals[paces[i].col], now)
			if next == sps {
				continue
			}
			sps = next
			period = time.Second / time.Duration(sps)
			anchor = now
			tick = 0
		}
		st.sample(vals, sps, now)
		if opt.Count >= 0 && n+1 >= opt.Count {
			return nil
		}
		tick++
		if err := waitUntil(ctx, anchor.Add(time.Duration(tick)*period)); err != nil {
			return nil
		}
	}
}

// cpuHold is how long a rate cut waits before another. perffilt_w is already
// filtered in the ECU, so the next sample can still be the tail of the last one.
const cpuHold = 2 * time.Second

type cpuPace struct {
	col        int
	name       string
	warn, slow float64
	saidWarn   bool
	saidFloor  bool
	hold       time.Time
}

func cpuPaces(cols []csvlog.Col, watch []groups.Watch) []cpuPace {
	var out []cpuPace
	for _, w := range watch {
		if i := colAt(cols, w.Name); i >= 0 {
			out = append(out, cpuPace{col: i, name: w.Name, warn: w.Warn, slow: w.Slow})
		}
	}
	return out
}

func colAt(cols []csvlog.Col, name string) int {
	for i, c := range cols {
		if c.Name == name {
			return i
		}
	}
	return -1
}

// note warns once at warn and halves sps at slow. The header keeps the rate
// the user asked for. --no-throttle skips the cut.
func (p *cpuPace) note(opt Options, sps int, v float64, now time.Time) int {
	if v >= p.warn && !p.saidWarn {
		p.saidWarn = true
		opt.warn("%s %.0f%%", p.name, v)
	}
	if opt.NoThrottle || v < p.slow || now.Before(p.hold) {
		return sps
	}
	if sps <= 1 {
		if !p.saidFloor {
			p.saidFloor = true
			opt.warn("%s %.0f%%; sample rate is already 1/s", p.name, v)
		}
		return sps
	}
	next := sps / 2
	p.hold = now.Add(cpuHold)
	opt.warn("%s %.0f%%; samples per second %d", p.name, v, next)
	return next
}

func writeCSVHeader(w io.Writer, opt Options, ecuName string, sps, baud int, mode, note string, cols []csvlog.Col) error {
	if opt.NoHeader {
		return nil
	}
	return csvlog.WriteHeader(w, csvlog.Header{
		ECUFile: ecuName, SPS: sps, Baud: baud, Mode: mode,
		Started: time.Now(), IdentNote: note, AbsTime: opt.AbsTime,
	}, cols)
}

// writeLive prints the VisualME7Logger stdout transcript. The first three
// lines are unread and must be non-empty. [Communication] is the fourth.
// LogSpeed closes that section. A key = value line closes identification.
// The start line's first comma is ", N samples/second". Press ^C marks the
// first sample.
func writeLive(w io.Writer, cfg, ecu, connect, mode string, baud, sps int, note string, cols []csvlog.Col) error {
	if w == nil {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "-> Reading log config file%s .... done\n", livePath(cfg))
	fmt.Fprintf(&b, "-> Reading ecu characteristics file%s .... done\n", livePath(ecu))
	b.WriteString("Used Ecu definition is:\n")
	b.WriteString("[Communication]\n")
	fmt.Fprintf(&b, "Connect = %s\n", connect)
	fmt.Fprintf(&b, "Communicate = %s\n", mode)
	fmt.Fprintf(&b, "LogSpeed = %d\n", baud)
	b.WriteString("[Identification]\n")
	for _, line := range strings.Split(note, "\n") {
		if strings.Count(line, "=") == 1 {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	b.WriteString("Logged variables are:\n")
	n := 0
	for i, c := range cols {
		sz := c.Size
		if sz == 0 {
			sz = 1
		}
		n += sz
		sign, inv := 0, 0
		if c.Signed {
			sign = 1
		}
		if c.Inverse {
			inv = 1
		}
		fmt.Fprintf(&b, "#%03d: %s, %s, %06X, %d, %04X, %d, %d, %s, %s, '%s'\n",
			i+1, c.Name, c.Alias, c.Addr, sz, c.Bitmask, sign, inv,
			strconv.FormatFloat(c.A, 'g', 8, 64), strconv.FormatFloat(c.B, 'g', 8, 64), c.Unit)
	}
	fmt.Fprintf(&b, "Really logged are %d entries with %d bytes.\n", len(cols), n)
	fmt.Fprintf(&b, "-> Start logging, %d samples/second\n", sps)
	b.WriteString("Press ^C to stop logging\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func livePath(p string) string {
	if p == "" {
		return ""
	}
	return " " + p
}

// definition loads MyECU (with the my_ overlay).
func definition(opt Options) (*ecu.File, error) {
	if opt.MyECU == "" {
		return nil, fmt.Errorf("wants ECUCharacteristics in the config")
	}
	f, err := ecu.Parse(opt.MyECU)
	if err != nil {
		return nil, err
	}
	if err := ecu.MergeMy(opt.MyECU, f); err != nil {
		return nil, err
	}
	return f, nil
}

func resolveBaud(safe bool, optBaud, logSpeed int) (int, error) {
	if safe {
		if optBaud != 0 && optBaud != 10400 {
			return 0, fmt.Errorf("--safe only allows baud 10400; got %d", optBaud)
		}
		return 10400, nil
	}
	baud := logSpeed
	if optBaud != 0 {
		baud = optBaud
	}
	if baud == 0 {
		baud = 56000
	}
	switch baud {
	case 10400, 56000:
		return baud, nil
	default:
		return 0, fmt.Errorf("logging baud %d is not implemented; use 10400, 56000, or --safe", baud)
	}
}

// raise56000 negotiates LogSpeed 56000. ok false means the ECU refused (stay 10400).
func raise56000(s *kwp.Session, p kwp.Port, opt Options) (ok bool, err error) {
	opt.vlog(1, "request LogSpeed 56000 (session 0x86 baud 0x%02X)", kwp.BaudByte56000)
	if err := s.StartSessionBaud(0x86, kwp.BaudByte56000); err != nil {
		if errors.Is(err, kwp.ErrBaudRefused) {
			opt.vlog(1, "LogSpeed 56000 refused; stay at 10400")
			return false, nil
		}
		return false, err
	}
	if err := p.SetBaud(56000); err != nil {
		return false, err
	}
	s.Tight = true
	opt.vlog(1, "host baud 56000")
	return true, nil
}

func identNote(f *ecu.File) string {
	var b strings.Builder
	b.WriteString("ECU identified with following data:\n")
	for _, row := range []struct{ key, val string }{
		{"HWNumber", f.ID.HWNumber},
		{"SWNumber", f.ID.SWNumber},
		{"PartNumber", strings.TrimSpace(f.ID.PartNumber)},
		{"SWVersion", f.ID.SWVersion},
		{"EngineId", strings.TrimRight(f.ID.EngineID, " ")},
		{"ModelId", ""},
	} {
		fmt.Fprintf(&b, "%-11s = %s\n", row.key, row.val)
	}
	return b.String()
}

// withLiveIdent uses the KWP block when a named field came back. suffix
// stays after the block. No named field keeps note, which is the same
// shape with the .ecu values and an empty ModelId.
func withLiveIdent(s *kwp.Session, note, suffix string) string {
	if live := liveIdent(s); live != "" {
		note = live
	}
	return note + suffix
}

var identOrder = []struct {
	opt byte
	key string
}{
	{0x92, "HWNumber"},
	{0x94, "SWNumber"},
	{0x9B, "PartNumber"},
	{0x95, "SWVersion"},
	{0x97, "EngineId"},
	{0x91, "ModelId"},
}

func identKey(opt byte) string {
	for _, field := range identOrder {
		if field.opt == opt {
			return field.key
		}
	}
	return ""
}

// liveIdent reads 1A 81, then 1A for each listed option that has a field.
// A negative reply skips that option. Any other error keeps the fields
// already read. ModelId is last. It is the 0x91 text, or empty when that
// option was absent. No named text returns "" so the .ecu block is kept.
func liveIdent(s *kwp.Session) string {
	table, err := s.ReadECUIdentification(0x81)
	if err != nil {
		return ""
	}
	got := map[byte]string{}
	for _, opt := range kwp.ScalingOptions(table) {
		if identKey(opt) == "" {
			continue
		}
		raw, err := s.ReadECUIdentification(opt)
		if err != nil {
			if kwp.AsNegResponse(err) != nil {
				continue
			}
			break
		}
		text := kwp.IdentText(opt, raw)
		if text == "" {
			continue
		}
		got[opt] = text
	}
	if len(got) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("ECU identified with following data:\n")
	for _, field := range identOrder {
		text, ok := got[field.opt]
		if field.key != "ModelId" && !ok {
			continue
		}
		fmt.Fprintf(&b, "%-11s = %s\n", field.key, text)
	}
	return b.String()
}

// connectSession opens KWP using Connect, with SLOW-0x00 / DoubleSlowCapable fallback.
func connectSession(sess *kwp.Session, f *ecu.File) error {
	delay := kwp.DoubleDelay(f.DoubleDelay)
	if strings.HasPrefix(f.Connect, "SLOW-0x00") {
		err := sess.StartDoubleSlow(delay)
		if err != nil {
			err = releaseRetry(sess, err, func() error { return sess.StartDoubleSlow(delay) })
		}
		if err == nil {
			return nil
		}
		if _, err2 := sess.StartSlow(0x11); err2 == nil {
			return nil
		}
		return fmt.Errorf("double slowinit failed (%s for SLOW-0x00): %w", connectFail(err), err)
	}
	fast, addr, err := parseConnect(f.Connect)
	if err != nil {
		return err
	}
	if fast {
		target := addr
		if f.Fast != 0 {
			target = f.Fast
		}
		// NefMoto-style scan (0x10 then preferred); FastInit alone is one target.
		if err := sess.FastConnect(target); err != nil {
			return err
		}
		sess.Pace()
		if err := sess.StartSession(); err != nil {
			return err
		}
		return maybeUnlock(sess, f)
	}
	if _, err = sess.StartSlow(addr); err != nil {
		rerr := releaseRetry(sess, err, func() error { _, e := sess.StartSlow(addr); return e })
		if rerr == nil {
			return maybeUnlock(sess, f)
		}
		// A timeout already tried 0x82 at both bauds. Double slow on a deaf
		// line only adds another 5-baud wait.
		if !f.DoubleSlow || errors.Is(err, kwp.ErrTimeout) {
			return rerr
		}
		if err2 := sess.StartDoubleSlow(delay); err2 != nil {
			return fmt.Errorf("connect failed; double slowinit also failed (%s): %w", connectFail(err), err)
		}
	}
	return maybeUnlock(sess, f)
}

// maybeUnlock tries SecurityAccess + 0x86 on SoftContinue layouts (EG/DQ).
// Failure leaves Active unchanged so the caller can force stock 0x23.
func maybeUnlock(sess *kwp.Session, f *ecu.File) error {
	if !f.SoftContinue || sess.Active == 0x86 || sessionKind(f.Session, 0) != 0x86 {
		return nil
	}
	_ = sess.UnlockDevelopment()
	return nil
}

// releaseRetry sends 0x82 after a timeout, then runs again. A second run
// follows only when that attempt times out, and only after another 0x82 when
// that attempt had already opened a session. The last attempt's error is
// returned. A nil return means a retry connected.
func releaseRetry(sess *kwp.Session, err error, again func() error) error {
	if errors.Is(err, kwp.ErrTimeout) {
		sess.Release()
	}
	for try := 0; try < 2 && errors.Is(err, kwp.ErrTimeout); try++ {
		if try == 1 {
			if sess.Log != nil {
				sess.Log("release: retry")
			}
			if errors.Is(err, kwp.ErrLive) {
				sess.Release()
			}
		}
		err = again()
	}
	if errors.Is(err, kwp.ErrLive) {
		sess.Release()
	}
	return err
}

// connectFail is the hint for a failed slow init. A timeout is a live
// session still at 56000, not the SLOW-0x00 RPM requirement.
func connectFail(err error) string {
	if errors.Is(err, kwp.ErrTimeout) {
		return "previous session may still be up; wait and retry, or cycle key power"
	}
	return "engine RPM must be zero"
}

func parseConnect(s string) (fast bool, addr byte, err error) {
	switch {
	case strings.HasPrefix(s, "SLOW-0x"):
		addr, err = parseAddr(s[len("SLOW-0x"):])
		return false, addr, err
	case strings.HasPrefix(s, "FAST-0x"):
		addr, err = parseAddr(s[len("FAST-0x"):])
		return true, addr, err
	default:
		return false, 0, fmt.Errorf("connect %q", s)
	}
}

func parseAddr(s string) (byte, error) {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " ;"); i >= 0 {
		s = s[:i]
	}
	v, err := strconv.ParseUint(s, 16, 8)
	if err != nil {
		return 0, fmt.Errorf("connect address %q", s)
	}
	return byte(v), nil
}

func waitUntil(ctx context.Context, t time.Time) error {
	d := time.Until(t)
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Lateness is the worst sample lag against a fixed period.
func Lateness(stamps []time.Time, period time.Duration) time.Duration {
	if len(stamps) == 0 {
		return 0
	}
	var max time.Duration
	for i, ts := range stamps {
		late := ts.Sub(stamps[0]) - time.Duration(i)*period
		if late > max {
			max = late
		}
	}
	return max
}

type placed struct {
	out             int
	off             int
	size            int
	mask            uint16
	signed, inverse bool
	a, b            float64
}

type block struct {
	addr uint32
	size int
	vars []placed
}

func stampGroups(items []record.Item, g groups.Groups) {
	for i := range items {
		if names := g.Of[items[i].Name]; len(names) > 0 {
			items[i].Groups = append([]string(nil), names...)
		}
	}
}

// expand selects columns. Explicit cfg names come first, then cfg groups,
// then extra (-g). The first selection of a name wins. all adds every
// measurement. An empty selection logs Typical.
func expand(items []record.Item, cfg logcfg.File, g groups.Groups, extra []string, all bool) ([]logcfg.Var, []string, error) {
	byName := map[string]record.Item{}
	for _, it := range items {
		byName[it.Name] = it
	}
	seen := map[string]bool{}
	var out []logcfg.Var
	var warns []string
	addName := func(name, alias string) error {
		if _, ok := g.By[name]; ok {
			return fmt.Errorf("%s is a group; write @%s in the cfg, or pass -g %s", name, name, name)
		}
		if seen[name] {
			return nil
		}
		if _, ok := byName[name]; !ok {
			return fmt.Errorf("variable %s is not in the ecu file", name)
		}
		seen[name] = true
		out = append(out, logcfg.Var{Name: name, Alias: alias})
		return nil
	}
	addEvery := func() {
		n := len(out)
		for _, it := range items {
			if seen[it.Name] {
				continue
			}
			seen[it.Name] = true
			out = append(out, logcfg.Var{Name: it.Name})
		}
		if len(out) == n && len(items) == 0 {
			warns = append(warns, "All added no columns")
		}
	}
	addGroup := func(group string) error {
		if _, ok := g.By[group]; !ok {
			return fmt.Errorf("unknown group %s", group)
		}
		if g.Every[group] {
			addEvery()
			return nil
		}
		n := len(out)
		for _, m := range g.By[group] {
			if seen[m.Name] {
				continue
			}
			if _, ok := byName[m.Name]; !ok {
				if !m.Optional && !g.Quiet[group] {
					warns = append(warns, fmt.Sprintf("%s: %s is not in the ecu file", group, m.Name))
				}
				continue
			}
			seen[m.Name] = true
			out = append(out, logcfg.Var{Name: m.Name})
		}
		if len(out) == n {
			warns = append(warns, fmt.Sprintf("%s added no columns", group))
		}
		return nil
	}
	for _, v := range cfg.Vars {
		if err := addName(v.Name, v.Alias); err != nil {
			return nil, warns, err
		}
	}
	for _, group := range cfg.Groups {
		if err := addGroup(group); err != nil {
			return nil, warns, err
		}
	}
	for _, group := range extra {
		if err := addGroup(group); err != nil {
			return nil, warns, err
		}
	}
	if all {
		if err := addGroup("All"); err != nil {
			return nil, warns, err
		}
	}
	if len(out) == 0 {
		if err := addGroup("Typical"); err != nil {
			return nil, warns, err
		}
	}
	if len(out) == 0 {
		return nil, warns, fmt.Errorf("no variables selected")
	}
	return out, warns, nil
}

func plan(items []record.Item, cfg logcfg.File) ([]block, []csvlog.Col, error) {
	return planCap(items, cfg, 254)
}

func planCap(items []record.Item, cfg logcfg.File, cap int) ([]block, []csvlog.Col, error) {
	byName := map[string]record.Item{}
	for _, it := range items {
		byName[it.Name] = it
	}
	type sel struct {
		it    record.Item
		alias string
		ord   int
	}
	var sels []sel
	for i, v := range cfg.Vars {
		it, ok := byName[v.Name]
		if !ok {
			return nil, nil, fmt.Errorf("variable %s is not in the ecu file", v.Name)
		}
		alias := it.Alias
		if v.Alias != "" {
			alias = v.Alias
		}
		sels = append(sels, sel{it: it, alias: alias, ord: i})
	}
	sort.SliceStable(sels, func(i, j int) bool { return sels[i].it.Addr < sels[j].it.Addr })
	var blocks []block
	cols := make([]csvlog.Col, len(cfg.Vars))
	for _, s := range sels {
		sz := s.it.Size
		if sz == 0 {
			sz = 1
		}
		cols[s.ord] = csvlog.Col{
			Name: s.it.Name, Unit: s.it.Unit, Alias: s.alias,
			Addr: s.it.Addr, Size: sz, Bitmask: s.it.Bitmask,
			Signed: s.it.Signed, Inverse: s.it.Inverse, A: s.it.A, B: s.it.B,
		}
		if len(blocks) > 0 {
			bl := &blocks[len(blocks)-1]
			end := bl.addr + uint32(bl.size)
			newEnd := s.it.Addr + uint32(sz)
			if s.it.Addr <= end && newEnd-bl.addr <= uint32(cap) {
				bl.size = int(newEnd - bl.addr)
				bl.vars = append(bl.vars, placed{
					out: s.ord, off: int(s.it.Addr - bl.addr), size: sz,
					mask: s.it.Bitmask, signed: s.it.Signed, inverse: s.it.Inverse,
					a: s.it.A, b: s.it.B,
				})
				continue
			}
		}
		blocks = append(blocks, block{
			addr: s.it.Addr,
			size: sz,
			vars: []placed{{
				out: s.ord, off: 0, size: sz,
				mask: s.it.Bitmask, signed: s.it.Signed, inverse: s.it.Inverse,
				a: s.it.A, b: s.it.B,
			}},
		})
	}
	return blocks, cols, nil
}

// sessionKind prefers the CLI override when set; otherwise the .ecu value.
func sessionKind(fileSession, optSession byte) byte {
	if optSession != 0 {
		return optSession
	}
	return fileSession
}

func (opt Options) vlog(level int, format string, args ...any) {
	if level < 1 {
		opt.warn(format, args...)
		return
	}
	if opt.Verbose < level {
		return
	}
	opt.say(format, args...)
}

// warnFastReqs tells the user when one sample needs more than one 0xBE.
// A second request pays another round trip plus the inter-request gap, so a
// target near 20 sps will not hold. One request is silent.
func (opt Options) warnFastReqs(n, dataBytes int) {
	if n < 2 {
		return
	}
	opt.warn("%d data bytes need %d handler requests; each extra request adds a gap, so the sample will lag", dataBytes, n)
}

func (opt Options) startLine(n, sps int) {
	opt.warn("%d variables at %d samples/s", n, sps)
}

func (opt Options) warn(format string, args ...any) {
	if opt.Quiet {
		return
	}
	opt.say(format, args...)
}

func (opt Options) say(format string, args ...any) {
	opt.stat.brk()
	w := opt.Log
	if w == nil {
		w = os.Stderr
	}
	fmt.Fprintf(w, "me7logger: "+format+"\n", args...)
}

// statLine is one stderr row, rewritten in place when its text changes.
// A count of 0 or 1, and -q, leave it nil.
type statLine struct {
	w                   io.Writer
	cpu, rpm, gear, ped int
	last                string
	wide                int
	sec                 time.Time
	n, got              int
}

func startLive(opt *Options, cols []csvlog.Col) *statLine {
	if opt.Quiet || opt.Count == 0 || opt.Count == 1 {
		return nil
	}
	s := &statLine{
		w:   opt.Log,
		cpu: colAt(cols, "perffilt_w"), rpm: colAt(cols, "nmot_w"),
		gear: colAt(cols, "gangi"), ped: colAt(cols, "wped_w"),
	}
	if s.w == nil {
		s.w = os.Stderr
	}
	opt.stat = s
	return s
}

func (s *statLine) sample(vals []float64, sps int, now time.Time) {
	if s == nil {
		return
	}
	if s.sec.IsZero() {
		s.sec = now
	}
	s.n++
	if now.Sub(s.sec) >= time.Second {
		s.got, s.n, s.sec = s.n, 0, now
	} else if s.got == 0 {
		s.got = s.n
	}
	s.emit(s.text(vals, sps))
}

func (s *statLine) text(vals []float64, sps int) string {
	b := make([]byte, 0, 64)
	b = fmt.Appendf(b, "%2d/%2d sps", s.got, sps)
	if s.cpu >= 0 {
		b = fmt.Appendf(b, "  %3.0f%% cpu", vals[s.cpu])
	}
	if s.rpm >= 0 {
		b = fmt.Appendf(b, "  %4.0f rpm", vals[s.rpm])
	}
	if s.gear >= 0 {
		b = fmt.Appendf(b, "  %.0f g", vals[s.gear])
	}
	if s.ped >= 0 {
		b = fmt.Appendf(b, "  %3.0f%% ped", vals[s.ped])
	}
	return string(b)
}

func (s *statLine) emit(line string) {
	if line == s.last && s.wide > 0 {
		return
	}
	var b strings.Builder
	if s.wide > 0 {
		b.WriteByte('\r')
	}
	b.WriteString(line)
	if n := s.wide - len(line); n > 0 {
		b.WriteString(strings.Repeat(" ", n))
	} else {
		s.wide = len(line)
	}
	_, _ = io.WriteString(s.w, b.String())
	s.last = line
}

// brk ends the status row so the next stderr line is not written over it.
func (s *statLine) brk() {
	if s == nil || s.wide == 0 {
		return
	}
	_, _ = io.WriteString(s.w, "\n")
	s.wide, s.last = 0, ""
}

// sample reads every block into scratch and fills dst. It does not allocate.
func sample(s *kwp.Session, blocks []block, dst []float64, scratch []byte) error {
	for _, bl := range blocks {
		s.Pace()
		if len(scratch) < bl.size {
			return fmt.Errorf("scratch")
		}
		if err := s.ReadMemory(bl.addr, bl.size, scratch); err != nil {
			return err
		}
		fillVars(dst, scratch, bl.vars)
	}
	return nil
}
