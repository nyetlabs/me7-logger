package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/pflag"

	"go.nyet.org/me7-logger/internal/cli"
	"go.nyet.org/me7-logger/log/kwp"
	"go.nyet.org/me7-logger/log/logcfg"
	"go.nyet.org/me7-logger/log/logger"
)

// version is set from git describe by the Makefile. Do not edit it here.
var version = "dev"

var errUsage = errors.New("usage")

// errAlreadyReported means the user-facing text is already on stderr.
var errAlreadyReported = errors.New("already reported")

const usageText = `Usage:
  me7logger usb                  list FTDI/CH340/OpenPort cables
  me7logger [flags] <config.cfg> log RAM to CSV
`

const helpDetail = `
  cfg        ECUCharacteristics is a .ecu from me7info ecu, not a bin
  channels   none logs @Typical. @Name in the cfg, or -g Name
  rate       startup prints the count and the target. status updates when it changes
             -q quiets stderr except errors. -c 0, -c 1, and --one omit status. 90% warns, 95% halves the rate
`

func main() {
	err := run(os.Args[1:])
	if err == nil {
		return
	}
	if errors.Is(err, pflag.ErrHelp) {
		return
	}
	if errors.Is(err, errUsage) {
		os.Exit(2)
	}
	if errors.Is(err, errAlreadyReported) || errors.Is(err, kwp.ErrNoUSB) {
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "me7logger: %v\n", err)
	os.Exit(1)
}

func run(args []string) error {
	fs := cli.NewFlagSet("me7logger", "", "[flags] <config.cfg>", helpDetail)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "%s\nFlags:\n%s%s", usageText, fs.FlagUsages(), helpDetail)
	}
	port := fs.StringP("port", "p", "", "serial `<port>`, for example /dev/cu.usbserial or COM3")
	usbIdx := fs.Int("usb", 0, "USB device `<index>` from `me7logger usb` (first cable if omitted)")
	sps := fs.IntP("sps", "s", 0, "`<samples>` per second, overrides the cfg")
	baud := fs.IntP("baud", "b", 0, "`<baud>` override (10400 or 56000); default is .ecu LogSpeed")
	out := fs.StringP("output", "o", "", "csv output `<file>`, appended to; `-` for stdout (default logs/<cfg>_<date>_<time>.csv)")
	tag := fs.String("tag", "", "suffix on the default log filename before `.csv`")
	one := fs.BoolP("one", "1", false, "read one sample and stop (same as --count 1)")
	group := fs.StringP("group", "g", "", "add `<groups>` for this run, comma-separated, for example Fuel")
	all := fs.Bool("all", false, "log every measurement (same as @All); a long list may not fit")
	count := fs.IntP("count", "c", 0, "read `<n>` samples and stop; 0 = ident only (omit for until Ctrl-C)")
	absTime := fs.BoolP("abs-time", "a", false, "TIME as clock-of-day HH:mm:ss.SSS (default: relative sec.ms)")
	align := fs.BoolP("time-align", "t", false, "delay first sample to the next wall-clock second")
	_ = fs.BoolP("r", "r", false, "")
	_ = fs.MarkHidden("r")
	live := fs.BoolP("realtime", "R", false, "live transcript and samples on stdout")
	noHeader := fs.Bool("no-header", false, "omit CSV comment block and header rows")
	noEcho := fs.Bool("no-echo", false, "adapter does not echo transmitted bytes back; skip echo handling")
	session := fs.String("session", "", "diagnostic `<session>` override (e.g. 0x86); empty uses .ecu Session, else stock 0x81")
	safe := fs.Bool("safe", false, "stock 0x23 at 10400; skip RAM handler and LogSpeed switch")
	noThrottle := fs.Bool("no-throttle", false, "keep the sample rate when CPU load is high")
	quiet := fs.BoolP("quiet", "q", false, "quiet stderr except errors")
	verbose := fs.CountP("verbose", "v", "increase stderr verbosity (-v / -vv / -vvv)")

	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "%s\nFlags:\n%s", usageText, fs.FlagUsages())
		return errUsage
	}
	if len(args) == 1 {
		switch args[0] {
		case "--version":
			fmt.Println(version)
			return nil
		case "help":
			fs.Usage()
			return nil
		case "usb":
			return cmdUSB(os.Stdout, os.Stderr)
		}
	}
	if err := fs.Parse(cli.ExpandCountShorthand(args, 'v')); err != nil {
		return err
	}
	if *live && *out == "-" {
		return fmt.Errorf("-R and -o - both use stdout")
	}
	if !*quiet {
		fmt.Fprintf(os.Stderr, "me7logger: %s\n", version)
	}
	sessionKind, err := parseSession(*session)
	if err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("wants a config file")
	}
	cfgPath := fs.Arg(0)
	var idx *int
	if fs.Changed("usb") {
		idx = usbIdx
	}
	name, err := resolvePort(*port, idx, os.Stderr)
	if err != nil {
		return err
	}
	sampleCount := -1 // until Ctrl-C
	if fs.Changed("count") {
		if *count < 0 {
			return fmt.Errorf("--count wants >= 0")
		}
		sampleCount = *count
	}
	if *one {
		if sampleCount < 0 || sampleCount == 1 {
			sampleCount = 1
		} else {
			return fmt.Errorf("--one and --count %d disagree", sampleCount)
		}
	}

	cfg, err := logcfg.Load(cfgPath)
	if err != nil {
		return err
	}

	myECU := cfg.ECU
	if myECU != "" && !filepath.IsAbs(myECU) {
		myECU = filepath.Join(filepath.Dir(cfgPath), myECU)
	}
	w, closer, outPath, err := openCSV(*out, cfgPath, *tag, defaultLogDir, time.Now())
	if err != nil {
		return err
	}
	if closer != nil {
		defer closer()
	}
	if outPath != "" && !*quiet {
		fmt.Fprintf(os.Stderr, "logging to %s\n", outPath)
	}
	// SIGTERM is kill and service stop on Unix, and console close, logoff,
	// and shutdown on Windows. SIGHUP is closing the terminal on Unix.
	// Windows never sends SIGHUP. SIGKILL and Process.Kill are not signals.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	var liveOut io.Writer
	if *live {
		liveOut = os.Stdout
	}
	return logger.Run(ctx, logger.Options{
		Cfg: cfg, CfgPath: cfgPath, MyECU: myECU, SPS: *sps, Baud: *baud, Count: sampleCount,
		NoEcho: *noEcho, Session: sessionKind, Safe: *safe,
		AbsTime: *absTime, Align: *align, NoHeader: *noHeader, Verbose: *verbose,
		Groups: splitGroups(*group), All: *all, NoThrottle: *noThrottle, Quiet: *quiet,
		Live: liveOut,
	}, func() (kwp.Port, error) {
		return kwp.Open(name)
	}, w)
}

func splitGroups(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p), "@"))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func cmdUSB(stdout, stderr io.Writer) error {
	devs, err := kwp.ListUSBDevices()
	if err != nil {
		return err
	}
	if len(devs) == 0 {
		kwp.ReportUSBSelect(stderr, kwp.ErrNoUSB, nil)
		return kwp.ErrNoUSB
	}
	kwp.WriteUSBDevices(stdout, devs)
	return nil
}

// resolvePort picks -p, else --usb / the first listed cable. On select failure, prints the
// ecuflash-style message and device list to stderr.
func resolvePort(port string, usbIdx *int, stderr io.Writer) (string, error) {
	if port != "" {
		return port, nil
	}
	name, devs, err := kwp.SelectUSBDevice(usbIdx)
	if err != nil {
		kwp.ReportUSBSelect(stderr, err, devs)
		return "", errAlreadyReported
	}
	return name, nil
}

// parseSession parses --session. Empty means use .ecu / stock (reported as 0).
func parseSession(v string) (byte, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 0, 8)
	if err != nil {
		return 0, fmt.Errorf("--session: %w", err)
	}
	return byte(n), nil
}
