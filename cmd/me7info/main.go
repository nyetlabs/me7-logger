package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"go.nyet.org/xdfkit/canon"
	"go.nyet.org/xdfkit/model"
	kitxdf "go.nyet.org/xdfkit/xdf"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/info/generate"
	"go.nyet.org/me7-logger/info/opcode"
	"go.nyet.org/me7-logger/info/place"
	"go.nyet.org/me7-logger/internal/cli"
	"go.nyet.org/me7-logger/internal/locate"
)

// version is set from git describe by the Makefile. Do not edit it here.
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "-F", "--format":
		err = cmdConvert(nil, os.Args[1:])
	case "probe":
		err = cmdProbe(os.Args[2:])
	case "place":
		err = cmdPlace(os.Args[2:])
	case "-v", "--version":
		fmt.Println(version)
	case "-h", "--help":
		help()
	case "help":
		err = cmdHelp(os.Args[2:])
	default:
		if !isFormat(os.Args[1]) {
			usage()
			os.Exit(2)
		}
		err = cmdConvert([]string{os.Args[1]}, os.Args[2:])
	}
	if err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return
		}
		fmt.Fprintf(os.Stderr, "me7info: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, commandPage(false))
}

func help() {
	fmt.Fprint(os.Stderr, commandPage(true))
}

// commands is the usage line and the -h summary. The line's first word is the command.
var commands = []struct{ use, text string }{
	{"ecu [flags] <image.bin>", "Writes ./<image>.ecu in the working directory: Connect, Session or SafeOnly, LogSpeed, and the measurements."},
	{"xdf [flags] <image.bin>", "Writes ./<image>.xdf, the tuner maps named in categories.json, filed under those categories, plus the maps at their axis addresses."},
	{"full [flags] <image.bin>", "Writes ./<image>-full.xdf, every located named map, with the rest under Other."},
	{"json [flags] <image.bin>", "Writes ./<image>.json, the full located model."},
	{"kp [flags] <image.bin>", "Writes ./<image>.kp, the full located model as a WinOLS map pack."},
	{"labels [flags] <image.bin>", "Writes ./<image>.tsv, the Ghidra label table: function entries, RAM, and map bodies."},
	{"-F ecu,xdf[,...] [flags] <image.bin>", "Writes each named format from one scan, in the order given, in the working directory. -o applies to one format."},
	{"probe [flags] <image.bin>", "Reports what was found and writes nothing."},
	{"place [flags] <ref.json> <ref.bin> <dst.bin>", "Copies a catalog onto another image."},
}

func commandPage(summary bool) string {
	var b strings.Builder
	b.WriteString("Usage:\n")
	if !summary {
		b.WriteString("  me7info <" + formatWords + "> [flags] <image.bin>\n")
	}
	for _, c := range commands {
		name, _, _ := strings.Cut(c.use, " ")
		if !summary && isFormat(name) {
			continue
		}
		b.WriteString("  me7info ")
		b.WriteString(c.use)
		b.WriteByte('\n')
		if summary {
			b.WriteString(wrap(c.text, 68, "    "))
			b.WriteString("\n\n")
		}
	}
	b.WriteString("  me7info <command> --help\n")
	b.WriteString("  me7info -v, --version\n")
	return b.String()
}

func commandBlurb(name string) string {
	for _, c := range commands {
		if strings.HasPrefix(c.use, name+" ") {
			return c.text
		}
	}
	return ""
}

// wrap breaks s on spaces so each line's text is at most width characters,
// and prefixes every line with indent.
func wrap(s string, width int, indent string) string {
	var b strings.Builder
	col := 0
	for _, w := range strings.Fields(s) {
		if col > 0 && col+1+len(w) <= width {
			b.WriteByte(' ')
			b.WriteString(w)
			col += 1 + len(w)
			continue
		}
		if col > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(indent)
		b.WriteString(w)
		col = len(w)
	}
	return b.String()
}

func cmdHelp(args []string) error {
	if len(args) == 0 {
		help()
		return nil
	}
	var fs *pflag.FlagSet
	switch {
	case len(args) != 1:
		usage()
		os.Exit(2)
	case isFormat(args[0]):
		fs = newConv(args[0]).fs
	case args[0] == "probe":
		fs, _, _ = newProbe()
	case args[0] == "place":
		fs, _ = newPlace()
	default:
		usage()
		os.Exit(2)
	}
	fs.Usage()
	return nil
}

// formatWords is the help text for the format list. formatSuffix is the
// working-directory name ending for each token.
const formatWords = "ecu, xdf, full, json, kp, labels"

var formatSuffix = map[string]string{
	"ecu":    ".ecu",
	"xdf":    ".xdf",
	"full":   "-full.xdf",
	"json":   ".json",
	"kp":     ".kp",
	"labels": ".tsv",
}

func isFormat(s string) bool {
	_, ok := formatSuffix[s]
	return ok
}

type conv struct {
	fs               *pflag.FlagSet
	d                locate.Defs
	out, scale, conn *string
	clock            *int
	formats          *[]string
}

// newConv is the flag set for one format command, or for the -F list form.
func newConv(name string) conv {
	list := name == "-F"
	syn := "[flags] <image.bin>"
	outHelp := "output `<file>`, - for stdout (default ./<image>" + formatSuffix[name] + ")"
	if list {
		syn = "<list> [flags] <image.bin>"
		outHelp = "output `<file>`, - for stdout (one format only)"
	}
	fs := cli.NewFlagSet("me7info", name, "", "")
	c := conv{fs: fs, d: locate.Flags(fs)}
	if list {
		c.formats = fs.StringSliceP("format", "F", nil, "formats `<list>`: "+formatWords)
	}
	c.out = fs.StringP("output", "o", "", outHelp)
	if list || name == "ecu" {
		c.scale = fs.String("5120", "auto", "mbar scaling `<mode>`: auto reads located PUMN, PUMX, and PUE; on doubles; off leaves factors")
		c.clock = fs.Int("clock", 0, "CPU clock `<MHz>`: 20, 24, 32, or 40; 0 reads it from the image, else config/units.yaml")
		c.conn = fs.String("connect", "", "override Connect with `<mode>`, for example SLOW-0x11")
	}
	groupedUsage(fs, "me7info "+name+" "+syn, commandBlurb(name))
	return c
}

// commonFlag is a flag shared by the image commands: the definition files and -o.
func commonFlag(name string) bool {
	return slices.Contains([]string{"core", "names", "meas", "map", "alias", "output"}, name)
}

// usageHead is the Usage line for a flag set. -h prints the paragraph;
// a bad argument list prints this line and the flags.
var usageHead = map[*pflag.FlagSet]string{}

// groupedUsage sets -h/--help to the command paragraph plus its flags.
func groupedUsage(fs *pflag.FlagSet, head, blurb string) {
	usageHead[fs] = head
	fs.Usage = func() { writeUsage(fs, head, blurb) }
}

// usageError prints the error, then the usage line and the flags.
func usageError(fs *pflag.FlagSet, err error) {
	fmt.Fprintf(os.Stderr, "me7info: %v\n\n", err)
	writeUsage(fs, usageHead[fs], "")
	os.Exit(1)
}

// writeUsage prints the usage line and the flags. A blurb is the -h paragraph.
func writeUsage(fs *pflag.FlagSet, head, blurb string) {
	fmt.Fprintf(fs.Output(), "Usage: %s\n\n", head)
	if blurb != "" {
		fmt.Fprintf(fs.Output(), "%s\n\n", wrap(blurb, 68, ""))
	}
	fmt.Fprintf(fs.Output(), "Common flags:\n%s", flagUsages(fs, true))
	if own := flagUsages(fs, false); own != "" {
		fmt.Fprintf(fs.Output(), "\n%s flags:\n%s", fs.Name(), own)
	}
}

// askedHelp catches "-F --help", which pflag would take as the format.
func askedHelp(args []string) bool {
	return slices.Contains(args, "-h") || slices.Contains(args, "--help")
}

func flagUsages(fs *pflag.FlagSet, common bool) string {
	sub := pflag.NewFlagSet(fs.Name(), pflag.ContinueOnError)
	sub.SortFlags = false
	fs.VisitAll(func(fl *pflag.Flag) {
		if commonFlag(fl.Name) == common {
			sub.AddFlag(fl)
		}
	})
	return sub.FlagUsages()
}

// checkFormats rejects an empty list, an unknown token, a duplicate, and -o
// (including "-") when more than one format is selected.
func checkFormats(list []string, out string) error {
	if len(list) == 0 {
		return errors.New("wants a format: " + formatWords)
	}
	for i, f := range list {
		if !isFormat(f) {
			return fmt.Errorf("unknown format %q", f)
		}
		if slices.Contains(list[:i], f) {
			return fmt.Errorf("duplicate format %q", f)
		}
	}
	if len(list) > 1 && out != "" {
		return errors.New("-o applies to one format")
	}
	return nil
}

// ecuOnlyFlags rejects .ecu flags when the format list does not write an .ecu.
func ecuOnlyFlags(list []string, scale string, clock int, conn string) error {
	if !slices.Contains(list, "ecu") && (conn != "" || clock != 0 || scale != "auto") {
		return errors.New("--5120, --clock, and --connect apply to an ecu output")
	}
	return nil
}

// formatPath is the output path. An explicit flag, including "-", is returned
// unchanged. Otherwise the file is <stem><suffix> in the working directory.
func formatPath(imgPath, format, flag string) string {
	if flag != "" {
		return flag
	}
	stem := strings.TrimSuffix(filepath.Base(imgPath), filepath.Ext(imgPath))
	return stem + formatSuffix[format]
}

// cmdConvert writes formats, or the -F list in args when formats is nil.
func cmdConvert(formats []string, args []string) error {
	name := "-F"
	if formats != nil {
		name = formats[0]
	}
	c := newConv(name)
	imgPath, img, err := image(c.fs, args)
	if err != nil {
		return err
	}
	if formats == nil {
		formats = *c.formats
	}
	if err := checkFormats(formats, *c.out); err != nil {
		return err
	}
	scale, clock, conn := "auto", 0, ""
	if c.scale != nil {
		scale, clock, conn = *c.scale, *c.clock, *c.conn
		if err := ecuOnlyFlags(formats, scale, clock, conn); err != nil {
			return err
		}
	}
	res, err := c.d.Generate(imgPath, img, clock, scale, conn)
	if err != nil {
		return err
	}
	for _, s := range []string{res.ScaleNote, res.MapNote, res.StubNote} {
		if s != "" {
			fmt.Fprintln(os.Stderr, s)
		}
	}
	if res.File.Connect == "" {
		fmt.Fprintln(os.Stderr, "Connect was not set; add the slow-init needle named in config/units.yaml")
	}
	fmt.Fprintln(os.Stderr, config.LayoutLine(res.Layout, res.LayoutOverride))
	var cats *model.CategoryTable
	for _, f := range formats {
		if f != "ecu" && cats == nil {
			if cats, err = config.LoadCategories(""); err != nil {
				return err
			}
		}
		b, err := encodeFormat(f, imgPath, img, res, cats)
		if err != nil {
			return err
		}
		if b == nil {
			continue
		}
		path := formatPath(imgPath, f, *c.out)
		if path == "-" {
			_, err = os.Stdout.Write(b)
		} else if err = os.WriteFile(path, b, 0o644); err == nil {
			fmt.Fprintf(os.Stderr, "wrote %s\n", path)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// encodeFormat renders one format. It returns nil for an empty model.
func encodeFormat(format, imgPath string, img []byte, res *generate.Result, cats *model.CategoryTable) ([]byte, error) {
	if format == "ecu" {
		return res.File.Bytes(), nil
	}
	m, _, err := locate.Model(imgPath, img, res, cats, format == "xdf")
	switch {
	case err != nil:
		return nil, err
	case format == "labels":
		return generate.LabelsTSV(res.Labels(img, m.Objects)), nil
	case len(m.Objects) == 0:
		return nil, nil
	case format == "xdf" || format == "full":
		return kitxdf.Write(m, img, filepath.Base(imgPath))
	}
	config.ApplyDisplay(m)
	if format == "json" {
		return canon.MarshalStamped(m, "me7info json")
	}
	f, err := m.KP(nil)
	if err != nil {
		return nil, err
	}
	return f.Encode()
}

// image parses args and wants one flash image.
func image(fs *pflag.FlagSet, args []string) (path string, img []byte, err error) {
	if askedHelp(args) {
		fs.Usage()
		err = pflag.ErrHelp
		return
	}
	if err = fs.Parse(args); err != nil {
		return
	}
	if fs.NArg() != 1 {
		usageError(fs, fmt.Errorf("%s wants one flash image", fs.Name()))
	}
	path = fs.Arg(0)
	img, err = os.ReadFile(path)
	return
}

func newProbe() (fs *pflag.FlagSet, d locate.Defs, maps *bool) {
	fs = cli.NewFlagSet("me7info", "probe", "", "")
	d = locate.Flags(fs)
	maps = fs.Bool("maps", false, "also count the calibration maps xdf and full would write")
	groupedUsage(fs, "me7info probe [flags] <image.bin>", commandBlurb("probe"))
	return
}

func cmdProbe(args []string) error {
	fs, d, maps := newProbe()
	imgPath, img, err := image(fs, args)
	if err != nil {
		return err
	}
	ns, err := config.LoadNeedles(*d.Core)
	if err != nil {
		return err
	}
	if dpp, offs, ok := opcode.FindDPP(img); ok {
		parts := make([]string, len(offs))
		for i, o := range offs {
			parts[i] = fmt.Sprintf("0x%X", o)
		}
		fmt.Printf("dpp: DPP0=0x%04X DPP1=0x%04X DPP2=0x%04X DPP3=0x%04X (file+%s)\n",
			dpp[0], dpp[1], dpp[2], dpp[3], strings.Join(parts, " "))
	} else {
		fmt.Println("dpp: no full DPP0-3 init block found")
	}
	for _, n := range ns {
		for _, ln := range n.Report(img) {
			fmt.Println(ln)
		}
	}
	res, err := d.Generate(imgPath, img, 0, "auto", "")
	if err != nil {
		return err
	}
	fmt.Println(config.LayoutLine(res.Layout, res.LayoutOverride))
	if !*maps {
		return nil
	}
	named, grids, curves, scalars := generate.NamedMapCounts(res.Maps)
	cats, err := config.LoadCategories("")
	if err != nil {
		return err
	}
	fmt.Printf("maps: %d named (%d maps, %d curves, %d scalars), %d unnamed\n",
		named, grids, curves, scalars, len(res.Maps)-named)
	var n [2]int
	var conflicts []string
	for i, tuner := range []bool{true, false} {
		m, c, err := locate.Model(imgPath, img, res, cats, tuner)
		if err != nil {
			return err
		}
		n[i], conflicts = len(m.Objects), c
	}
	fmt.Printf("xdf: %d in the tuner xdf, %d in the full xdf\n", n[0], n[1])
	for _, c := range res.Conflicts {
		fmt.Println("xdf:", c)
	}
	for _, c := range conflicts {
		fmt.Println("xdf:", c)
	}
	return nil
}

func newPlace() (fs *pflag.FlagSet, out *string) {
	fs = cli.NewFlagSet("me7info", "place", "", "")
	out = fs.StringP("output", "o", "-", "model output `<file>`, - for stdout")
	groupedUsage(fs, "me7info place [flags] <ref.json> <ref.bin> <dst.bin>", commandBlurb("place"))
	return
}

func cmdPlace(args []string) error {
	fs, out := newPlace()
	if askedHelp(args) {
		fs.Usage()
		return pflag.ErrHelp
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 3 {
		usageError(fs, fmt.Errorf("place wants a model and two images"))
	}
	raw, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	var refModel model.Model
	if err := canon.Unmarshal(raw, &refModel); err != nil {
		return err
	}
	ref, err := os.ReadFile(fs.Arg(1))
	if err != nil {
		return err
	}
	dst, err := os.ReadFile(fs.Arg(2))
	if err != nil {
		return err
	}
	placed, rep, err := place.Place(&refModel, ref, dst)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(dst)
	placed.Provenance = &model.Provenance{
		Format: "image", Origin: "detected",
		File: filepath.Base(fs.Arg(2)), SHA256: hex.EncodeToString(sum[:]),
	}
	if err := placed.Check(); err != nil {
		return err
	}
	text, err := canon.MarshalStamped(placed, "me7info place")
	if err != nil {
		return err
	}
	if *out == "-" {
		if _, err := os.Stdout.Write(text); err != nil {
			return err
		}
	} else if err := os.WriteFile(*out, text, 0o644); err != nil {
		return err
	}
	return rep.Format(os.Stderr)
}
