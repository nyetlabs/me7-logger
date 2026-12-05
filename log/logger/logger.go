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
	"go.nyet.org/me7-logger/log/kwp"
	"go.nyet.org/me7-logger/log/logcfg"
	"go.nyet.org/me7-logger/record"
)

// Options is one logging run. The definition is always the .ecu at MyECU
// (me7info generate output); the logger does not read a flash bin.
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
	// .ecu value from generate (also zero means stock 0x81).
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

	blocks, cols, err := plan(f.Items, opt.Cfg)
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
	sess := &kwp.Session{
		Port: port, Src: kwp.Tester, NoEcho: opt.NoEcho,
		Kind: sessionKind(f.Session, opt.Session), SoftContinue: f.SoftContinue,
		Level3Add: f.SecurityAdd,
	}
	opt.vlog(1, "connecting")
	if err := connectSession(sess, f); err != nil {
		return err
	}
	opt.vlog(1, "connected tgt=0x%02X session=0x%02X soft=%v", sess.Tgt, sess.Active, f.SoftContinue)
	if !opt.Safe && sess.Active != 0x86 {
		opt.warn("Session 0x86 refused (active 0x%02X); stock 0x23 at 10400", sess.Active)
		opt.Safe = true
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

	// Ident-only: connect + header, no handler / samples.
	if opt.Count == 0 {
		return writeCSVHeader(w, opt, ecuName, sps, 10400, "HM0", note, cols)
	}
	if sps < 1 || sps > 50 {
		return fmt.Errorf("samples per second %d wants 1..50", sps)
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
		if baud == 56000 {
			opt.vlog(1, "request LogSpeed 56000 (session 0x86 baud 0x%02X)", kwp.BaudByte56000)
			ok, err := raise56000(sess, port)
			if err != nil {
				return err
			}
			if !ok {
				note += "ECU refused LogSpeed 56000; logging at 10400\n"
				opt.vlog(1, "LogSpeed 56000 refused; stay at 10400")
			} else {
				logBaud = 56000
				opt.vlog(1, "host baud 56000")
			}
		}
		inst, err := installHandler(sess, opt)
		if err != nil {
			return err
		}
		defer func() { _ = inst.restore(sess) }()
		sess.Pace()
		opt.vlog(1, "write fast arrays")
		if err := writeFastArrays(sess, reqs); err != nil {
			return err
		}
		mode = "HM0-fast"
	} else {
		opt.vlog(1, "safe mode: stock 0x23 at 10400")
		if f.LogSpeed != 0 && f.LogSpeed != 10400 {
			note += fmt.Sprintf("ECU LogSpeed %d ignored with --safe; logging at 10400\n", f.LogSpeed)
		}
	}
	opt.vlog(1, "mode=%s baud=%d", mode, logBaud)
	if err := writeCSVHeader(w, opt, ecuName, sps, logBaud, mode, note, cols); err != nil {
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
	period := time.Second / time.Duration(sps)
	for i := 0; ; i++ {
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
		if opt.AbsTime {
			row = csvlog.AppendAbsRow(row[:0], time.Now(), vals)
		} else {
			row = csvlog.AppendRow(row[:0], time.Since(start).Seconds(), vals)
		}
		if _, err := w.Write(row); err != nil {
			return err
		}
		if opt.Count >= 0 && i+1 >= opt.Count {
			return nil
		}
		next := start.Add(time.Duration(i+1) * period)
		if err := waitUntil(ctx, next); err != nil {
			return nil
		}
	}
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
func raise56000(s *kwp.Session, p kwp.Port) (ok bool, err error) {
	if err := s.StartSessionBaud(0x86, kwp.BaudByte56000); err != nil {
		if errors.Is(err, kwp.ErrBaudRefused) {
			return false, nil
		}
		return false, err
	}
	if err := p.SetBaud(56000); err != nil {
		return false, err
	}
	s.Tight = true
	return true, nil
}

func identNote(f *ecu.File) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ECU identification requested:\n")
	fmt.Fprintf(&b, "HWNumber    = %s\n", f.ID.HWNumber)
	fmt.Fprintf(&b, "SWNumber    = %s\n", f.ID.SWNumber)
	fmt.Fprintf(&b, "PartNumber  = %s\n", strings.TrimSpace(f.ID.PartNumber))
	fmt.Fprintf(&b, "SWVersion   = %s\n", f.ID.SWVersion)
	fmt.Fprintf(&b, "EngineId    = %s\n", strings.TrimRight(f.ID.EngineID, " "))
	return b.String()
}

// connectSession opens KWP using Connect, with SLOW-0x00 / DoubleSlowCapable fallback.
func connectSession(sess *kwp.Session, f *ecu.File) error {
	delay := kwp.DoubleDelay(f.DoubleDelay)
	rpm0 := "engine RPM must be zero"
	if strings.HasPrefix(f.Connect, "SLOW-0x00") {
		err := sess.StartDoubleSlow(delay)
		if err == nil {
			return nil
		}
		if _, err2 := sess.StartSlow(0x11); err2 == nil {
			return nil
		}
		return fmt.Errorf("double slowinit failed (%s for SLOW-0x00): %w", rpm0, err)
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
		if !f.DoubleSlow {
			return err
		}
		if err2 := sess.StartDoubleSlow(delay); err2 != nil {
			return fmt.Errorf("connect failed; double slowinit also failed (%s): %w", rpm0, err)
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

func plan(items []record.Item, cfg logcfg.File) ([]block, []csvlog.Col, error) {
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
		cols[s.ord] = csvlog.Col{Name: s.it.Name, Unit: s.it.Unit, Alias: s.alias}
		sz := s.it.Size
		if sz == 0 {
			sz = 1
		}
		if len(blocks) > 0 {
			bl := &blocks[len(blocks)-1]
			end := bl.addr + uint32(bl.size)
			newEnd := s.it.Addr + uint32(sz)
			if s.it.Addr <= end && newEnd-bl.addr <= 254 {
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
	if opt.Verbose < level {
		return
	}
	opt.warn(format, args...)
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

func (opt Options) warn(format string, args ...any) {
	w := opt.Log
	if w == nil {
		w = os.Stderr
	}
	fmt.Fprintf(w, "me7logger: "+format+"\n", args...)
}

// sample reads every block into scratch and fills dst. It does not allocate.
func sample(s *kwp.Session, blocks []block, dst []float64, scratch []byte) error {
	for i, bl := range blocks {
		if i > 0 {
			s.Pace()
		}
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
