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

const helpDetail = `
Sample RAM over KWP2000 and write CSV. Does not write flash or EEPROM.

Requires a cfg with ECUCharacteristics pointing at a .ecu from
me7info generate. See examples/. A flash bin is not accepted here; regenerate the .ecu
when Connect, Session/SafeOnly, LogSpeed, or measurements change
(including --5120 on me7info). The .ecu is the full measurement
list. A cfg with no channels logs @Typical. @Boost in the cfg, or
-g Boost, adds channels. --one reads one sample and stops.
--all logs every measurement, the same as @All. Some images fit;
a long measurement list does not (handler address table is 1024 bytes).
--no-throttle keeps the sample rate when perffilt_w is high. The warning
at 90% still prints. At 95% the rate halves, down to 1 sample per second.

Default path matches ME7Logger when the .ecu has Session 0x86: LogSpeed
(usually 56000), embedded RAM handler (log/logger/handler/),
sample with 0xBE. SafeOnly=yes in the .ecu (or --safe) uses stock 0x23
at 10400. -b overrides LogSpeed. --session overrides .ecu Session.
-v / -vv / -vvv increase stderr detail (connect, baud, handler install).
Connect comes from the .ecu; there is no --connect flag.
-c 0 is connect/ident only; omit -c to run until Ctrl-C.

Commands:
  usb   list FTDI/CH340 cables (index type description serial); no connect

Port: -p/--port path, or --usb N from usb, or the sole listed cable.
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
	fs := cli.NewFlagSet("me7logger", "", "[flags] <config.cfg> | usb", helpDetail)
	port := fs.StringP("port", "p", "", "serial `<port>`, for example /dev/cu.usbserial or COM3")
	usbIdx := fs.Int("usb", 0, "USB device `<index>` from `me7logger usb` (sole cable if omitted)")
	sps := fs.IntP("sps", "s", 0, "`<samples>` per second, overrides the cfg")
	baud := fs.IntP("baud", "b", 0, "`<baud>` override (10400 or 56000); default is .ecu LogSpeed")
	out := fs.StringP("output", "o", "", "csv output `<file>`, appended to; `-` for stdout (default logs/<cfg>_<date>_<time>.csv)")
	tag := fs.String("tag", "", "suffix on the default log filename before `.csv`")
	one := fs.BoolP("one", "1", false, "read one sample and stop (same as --count 1)")
	group := fs.StringP("group", "g", "", "add `<groups>` for this run, comma-separated, for example Fuel")
	all := fs.Bool("all", false, "log every measurement (same as @All); a long list may not fit")
	count := fs.IntP("count", "c", 0, "read `<n>` samples and stop; 0 = ident only (omit for until Ctrl-C)")
	absTime := fs.Bool("abs-time", false, "TIME as clock-of-day HH:mm:ss.SSS (default: relative sec.ms)")
	align := fs.Bool("align", false, "delay first sample to the next wall-clock second")
	noHeader := fs.Bool("no-header", false, "omit CSV comment block and header rows")
	noEcho := fs.Bool("no-echo", false, "adapter does not echo transmitted bytes back; skip echo handling")
	session := fs.String("session", "", "diagnostic `<session>` override (e.g. 0x86); empty uses .ecu Session, else stock 0x81")
	safe := fs.Bool("safe", false, "stock 0x23 at 10400; skip RAM handler and LogSpeed switch")
	noThrottle := fs.Bool("no-throttle", false, "keep the sample rate when CPU load is high")
	verbose := fs.CountP("verbose", "v", "increase stderr verbosity (-v / -vv / -vvv)")

	if len(args) == 0 {
		fs.Usage()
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
	if outPath != "" {
		fmt.Fprintf(os.Stderr, "logging to %s\n", outPath)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return logger.Run(ctx, logger.Options{
		Cfg: cfg, MyECU: myECU, SPS: *sps, Baud: *baud, Count: sampleCount,
		NoEcho: *noEcho, Session: sessionKind, Safe: *safe,
		AbsTime: *absTime, Align: *align, NoHeader: *noHeader, Verbose: *verbose,
		Groups: splitGroups(*group), All: *all, NoThrottle: *noThrottle,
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

// resolvePort picks -p, else --usb / sole cable. On select failure, prints the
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
