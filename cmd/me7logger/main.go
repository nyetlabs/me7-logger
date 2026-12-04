package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/pflag"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/internal/cli"
	"go.nyet.org/me7-logger/log/kwp"
	"go.nyet.org/me7-logger/log/logcfg"
	"go.nyet.org/me7-logger/log/logger"
)

// version is set from git describe by the Makefile. Do not edit it here.
var version = "dev"

var errUsage = errors.New("usage")

const helpDetail = `
Sample RAM over KWP2000 and write CSV. Does not write flash or EEPROM.

Default path matches ME7Logger: after connect, switch to .ecu LogSpeed
(usually 56000), install an external RAM handler, and sample with 0xBE.
--handler <file> or ME7_HANDLER is required for that path. The MIT release
does not ship the handler; a build that does is GPLv3.

--safe keeps stock 0x23 at 10400 (no handler, no baud switch).
-b overrides LogSpeed (10400 or 56000). --session overrides .ecu Session.
Connect comes from generate / the .ecu; there is no --connect flag.
-1/--one stops after one sample; -c/--count N stops after N samples.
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
	fmt.Fprintf(os.Stderr, "me7logger: %v\n", err)
	os.Exit(1)
}

func run(args []string) error {
	fs := cli.NewFlagSet("me7logger", "", "[flags] <image.bin> <config.cfg>", helpDetail)
	core := fs.String("core", config.Path("ME7_CORE", config.NeedlesFile), "needle YAML `<file>`")
	names := fs.StringP("names", "n", config.Path("ME7_NAMES", config.NamesFile), "ME7 name YAML `<file>`")
	meas := fs.String("meas", config.Path("ME7_MEAS", config.MeasuresFile), "per-part measurement YAML `<file>`")
	mapPath := fs.String("map", config.Path("ME7_MAP", config.MapDir), "result-type catalog `<dir>`")
	alias := fs.StringP("alias", "a", config.Path("ME7_ALIAS", config.AliasFile), "alias `<file>`")
	port := fs.StringP("port", "p", "", "serial `<port>`, for example /dev/tty.usbserial or COM3 (required)")
	sps := fs.IntP("sps", "s", 0, "`<samples>` per second, overrides the cfg")
	baud := fs.IntP("baud", "b", 0, "`<baud>` override (10400 or 56000); default is .ecu LogSpeed")
	out := fs.StringP("output", "o", "", "csv output `<file>`, appended to; `-` for stdout (default logs/<cfg>_<date>_<time>.csv)")
	tag := fs.String("tag", "", "suffix on the default log filename before `.csv`")
	one := fs.BoolP("one", "1", false, "read one sample and stop (same as --count 1)")
	count := fs.IntP("count", "c", 0, "read `<n>` samples and stop (0 = until Ctrl-C)")
	scale := fs.String("5120", "auto", "mbar scaling `<mode>`: auto reads located PUMN, PUMX, and PUE; on doubles; off leaves factors")
	clock := fs.Int("clock", 0, "CPU clock `<MHz>`: 20, 24, 32, or 40; 0 uses config/units.yaml")
	user := fs.StringP("user", "u", config.Path("ME7_USER", "user"), "`<dir>` of user needles, measurements, and conversions")
	noEcho := fs.Bool("no-echo", false, "adapter does not echo transmitted bytes back; skip echo handling")
	session := fs.String("session", "", "diagnostic `<session>` override (e.g. 0x86); empty uses .ecu Session, else stock 0x81")
	safe := fs.Bool("safe", false, "stock 0x23 at 10400; skip RAM handler and LogSpeed switch")
	handler := fs.String("handler", "", "RAM handler `<file>` (or ME7_HANDLER); required unless --safe")

	if len(args) == 0 {
		fs.Usage()
		return errUsage
	}
	if len(args) == 1 {
		switch args[0] {
		case "-v", "--version":
			fmt.Println(version)
			return nil
		case "help":
			fs.Usage()
			return nil
		}
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	sessionKind, err := parseSession(*session)
	if err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("wants a flash image and a cfg file")
	}
	if *port == "" {
		return fmt.Errorf("wants -p, --port <serial port>")
	}
	sampleCount := *count
	if *one {
		if sampleCount == 0 {
			sampleCount = 1
		} else if sampleCount != 1 {
			return fmt.Errorf("--one and --count %d disagree", sampleCount)
		}
	}
	if sampleCount < 0 {
		return fmt.Errorf("--count wants >= 0")
	}
	img, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	cfgPath := fs.Arg(1)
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
	userDir, err := config.ResolveUserDir(*user, os.Getenv("ME7_USER") != "" || fs.Changed("user"))
	if err != nil {
		return err
	}
	name := *port
	return logger.Run(ctx, logger.Options{
		Image: img, ImageName: filepath.Base(fs.Arg(0)),
		CorePath: *core, NamesPath: *names, MeasPath: *meas,
		MapPath: *mapPath, AliasPath: *alias,
		Cfg: cfg, MyECU: myECU, SPS: *sps, Baud: *baud, Count: sampleCount, One: *one,
		Clock: *clock, Scale: *scale, UserDir: userDir, NoEcho: *noEcho, Session: sessionKind,
		Safe: *safe, Handler: *handler,
	}, func() (kwp.Port, error) {
		return kwp.Open(name)
	}, w)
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
