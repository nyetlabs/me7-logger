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
	if err := checkFormats(nil, ""); err == nil || !strings.Contains(err.Error(), "wants a format") {
		t.Fatalf("empty: %v", err)
	}
	if err := checkFormats([]string{"nope"}, ""); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown: %v", err)
	}
	if err := checkFormats([]string{"ecu", "ecu"}, ""); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate: %v", err)
	}
	if err := checkFormats([]string{"ecu", "xdf"}, "out.ecu"); err == nil || !strings.Contains(err.Error(), "-o") {
		t.Fatalf("multi -o: %v", err)
	}
	if err := checkFormats([]string{"ecu", "xdf"}, "-"); err == nil {
		t.Fatal("stdout with two formats")
	}
	if err := checkFormats([]string{"labels"}, "-"); err != nil {
		t.Fatal(err)
	}
	if err := checkFormats([]string{"ecu", "xdf", "full"}, ""); err != nil {
		t.Fatal(err)
	}
}

func TestFormatCommandHasNoFormatFlag(t *testing.T) {
	for name := range formatSuffix {
		fs := newConv(name, false).fs
		if fs.Lookup("format") != nil || fs.ShorthandLookup("F") != nil {
			t.Fatalf("%s registers -F", name)
		}
	}
}

func TestFormatListParse(t *testing.T) {
	c := newConv("-F", true)
	if c.fs.Lookup("format") == nil || c.fs.ShorthandLookup("F") == nil {
		t.Fatal("-F missing on the list form")
	}
	if err := c.fs.Parse([]string{"-F", "ecu", "-F", "xdf", "a.bin"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*c.formats, ",") != "ecu,xdf" {
		t.Fatalf("repeated -F: %v", *c.formats)
	}
	if err := checkFormats(*c.formats, ""); err != nil {
		t.Fatal(err)
	}
	c = newConv("-F", true)
	if err := c.fs.Parse([]string{"--format", "full,json", "a.bin"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(*c.formats, ",") != "full,json" {
		t.Fatalf("comma list: %v", *c.formats)
	}
}

func TestECUFlagsOnlyOnECU(t *testing.T) {
	for _, name := range []string{"xdf", "full", "json", "kp", "labels"} {
		fs := newConv(name, false).fs
		for _, flag := range []string{"5120", "clock", "connect"} {
			if fs.Lookup(flag) != nil {
				t.Fatalf("%s registers --%s", name, flag)
			}
		}
	}
	for _, c := range []conv{newConv("ecu", false), newConv("-F", true)} {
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
		c := newConv("-F", true)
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
	xdf := newConv("xdf", false).fs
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
	ecu := newConv("ecu", false).fs
	ecu.SetOutput(&b)
	ecu.Usage()
	out := b.String()
	if !strings.Contains(out, "Common flags:") || !strings.Contains(out, "--connect") || !strings.Contains(out, "ecu flags:") {
		t.Fatalf("ecu help:\n%s", out)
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
	out := filepath.Join(t.TempDir(), "out.kp")
	maps := []record.Map{{Name: "ZZTEST", Addr: 0x801000, Bits: 8}}
	if err := writeKP(out, imgPath, img, &generate.Result{Maps: maps}, cats); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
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
