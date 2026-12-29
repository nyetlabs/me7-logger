package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/kp"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/info/generate"
	"go.nyet.org/me7-logger/record"
)

func TestFormatPath(t *testing.T) {
	img := filepath.Join("corpus", "dir", "foo.BIN")
	cases := []struct{ format, flag, want string }{
		{"ecu", "", "foo.ecu"},
		{"xdf", "", "foo.xdf"},
		{"full", "", "foo-full.xdf"},
		{"json", "", "foo.json"},
		{"kp", "", "foo.kp"},
		{"labels", "", "foo.tsv"},
		{"ecu", "other.ecu", "other.ecu"},
		{"xdf", "-", "-"},
	}
	for _, c := range cases {
		if got := formatPath(img, c.format, c.flag); got != c.want {
			t.Fatalf("%s %q: got %s, want %s", c.format, c.flag, got, c.want)
		}
	}
}

func TestCheckFormats(t *testing.T) {
	for _, c := range []struct {
		list     []string
		out, err string
	}{
		{nil, "", "wants a format"},
		{[]string{"nope"}, "", "unknown"},
		{[]string{"ecu", "ecu"}, "", "duplicate"},
		{[]string{"ecu", "xdf"}, "out.ecu", "-o"},
		{[]string{"ecu", "xdf"}, "-", "-o"},
		{[]string{"labels"}, "-", ""},
		{[]string{"ecu", "xdf", "full"}, "", ""},
	} {
		err := checkFormats(c.list, c.out)
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Fatalf("%v %q: %v", c.list, c.out, err)
		}
	}
}

func TestFormatCommandHasNoFormatFlag(t *testing.T) {
	for name := range formatSuffix {
		fs := newConv(name).fs
		if fs.Lookup("format") != nil || fs.ShorthandLookup("F") != nil {
			t.Fatalf("%s registers -F", name)
		}
	}
}

func TestFormatListParse(t *testing.T) {
	for want, args := range map[string][]string{
		"ecu,xdf":   {"-F", "ecu", "-F", "xdf", "a.bin"},
		"full,json": {"--format", "full,json", "a.bin"},
	} {
		c := newConv("-F")
		if err := c.fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		if strings.Join(*c.formats, ",") != want {
			t.Fatalf("%v: %v", args, *c.formats)
		}
	}
}

func TestECUFlagsOnlyOnECU(t *testing.T) {
	for _, name := range []string{"xdf", "full", "json", "kp", "labels"} {
		fs := newConv(name).fs
		for _, flag := range []string{"5120", "clock", "connect"} {
			if fs.Lookup(flag) != nil {
				t.Fatalf("%s registers --%s", name, flag)
			}
		}
	}
	for _, c := range []conv{newConv("ecu"), newConv("-F")} {
		for _, flag := range []string{"5120", "clock", "connect"} {
			if c.fs.Lookup(flag) == nil {
				t.Fatalf("%s missing --%s", c.fs.Name(), flag)
			}
		}
	}
}

func TestECUFlagsNeedECUOutput(t *testing.T) {
	cases := []struct {
		args []string
		ok   bool
	}{
		{[]string{"-F", "xdf", "--connect", "SLOW-0x00", "a.bin"}, false},
		{[]string{"-F", "xdf", "--clock", "20", "a.bin"}, false},
		{[]string{"-F", "xdf", "--5120", "on", "a.bin"}, false},
		{[]string{"-F", "ecu,xdf", "--connect", "SLOW-0x00", "a.bin"}, true},
	}
	for _, tc := range cases {
		c := newConv("-F")
		if err := c.fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		err := ecuOnlyFlags(*c.formats, *c.scale, *c.clock, *c.conn)
		if (err == nil) != tc.ok {
			t.Fatalf("%v: %v", tc.args, err)
		}
	}
}

func TestHelpGroups(t *testing.T) {
	text := commandPage(true)
	for _, s := range []string{
		"tuner maps named in categories.json",
		"every located named map",
		"full located model",
		"WinOLS map pack",
		"Ghidra label table",
	} {
		if !strings.Contains(text, s) {
			t.Fatalf("top-level help missing %q", s)
		}
	}
	bare := commandPage(false)
	if strings.Contains(bare, "tuner maps") || strings.Contains(bare, "me7info xdf ") || !strings.Contains(bare, "me7info <"+formatWords+"> [flags] <image.bin>") {
		t.Fatalf("usage:\n%s", bare)
	}
	if strings.Contains(text, "xdf writes") {
		t.Fatal("summary repeats the command name")
	}
	var b bytes.Buffer
	xdf := newConv("xdf").fs
	xdf.SetOutput(&b)
	xdf.Usage()
	help := b.String()
	i := strings.Index(help, "Writes ./<image>.xdf")
	j := strings.Index(help, "Common flags:")
	if !strings.Contains(help, "Common flags:") || strings.Contains(help, "--connect") || !strings.Contains(help, "tuner maps") ||
		i < 0 || j < i || !strings.Contains(help[i:j], "\n") {
		t.Fatalf("xdf help:\n%s", help)
	}
	b.Reset()
	writeUsage(xdf, usageHead[xdf], "")
	if strings.Contains(b.String(), "tuner maps") || !strings.Contains(b.String(), "Usage:") || !strings.Contains(b.String(), "Common flags:") {
		t.Fatalf("xdf usage:\n%s", b.String())
	}
	b.Reset()
	ecu := newConv("ecu").fs
	ecu.SetOutput(&b)
	ecu.Usage()
	out := b.String()
	if !strings.Contains(out, "Common flags:") || !strings.Contains(out, "--connect") || !strings.Contains(out, "ecu flags:") {
		t.Fatalf("ecu help:\n%s", out)
	}
}

func TestFormatListWritesAndReportsEach(t *testing.T) {
	imgPath, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "bench", "images", "8D0907551M-0002.bin"))
	t.Chdir(t.TempDir())
	log, _ := os.Create("stderr")
	stderr := os.Stderr
	os.Stderr = log
	defer func() { os.Stderr = stderr; log.Close() }()
	list := []string{"xdf", "ecu", "labels", "full", "json", "kp"}
	if err := cmdConvert(nil, []string{"-F", strings.Join(list, ","), imgPath}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile("stderr")
	for _, f := range list {
		path := formatPath(imgPath, f, "")
		if _, err := os.Stat(path); err != nil || !strings.Contains(string(got), "wrote "+path+"\n") {
			t.Fatalf("%s: %v\n%s", f, err, got)
		}
	}
}

func TestWriteKP(t *testing.T) {
	imgPath := filepath.Join("..", "..", "testdata", "bench", "images", "8D0907551M-0002.bin")
	img, err := os.ReadFile(imgPath)
	if err != nil {
		t.Skip(err)
	}
	cats, err := config.LoadCategories("")
	if err != nil {
		t.Fatal(err)
	}
	maps := []record.Map{{Name: "ZZTEST", Addr: 0x801000, Bits: 8}}
	b, err := encodeFormat("kp", imgPath, img, &generate.Result{Maps: maps}, cats)
	if err != nil {
		t.Fatal(err)
	}
	f, err := kp.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Project.Maps) != 1 || f.Project.Maps[0].ID != "ZZTEST" {
		t.Fatalf("maps: %+v", f.Project.Maps)
	}
}
