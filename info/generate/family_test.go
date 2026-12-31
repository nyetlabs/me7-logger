package generate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.nyet.org/me7-logger/config"
)

func TestRomSysLocates(t *testing.T) {
	cases := []struct {
		part, stem, family, shard string
	}{
		{"0261204790", "0261204790-67303621.bin", "ME7.2", "me72.yaml"},
		{"0261206241", "0261206241-56016700.bin", "ME7.8", "me78.yaml"},
		{"0261208376", "0261208376-299BFK41.bin", "ME7.4.4", "me744.yaml"},
	}
	for _, c := range cases {
		img, err := os.ReadFile(filepath.Join("..", "..", "ecu-corpus", "images", c.part, c.stem))
		if err != nil {
			t.Skip(err)
		}
		res, err := Generate(Options{Image: img, ImageName: c.stem, Scale: "off"})
		if err != nil {
			t.Fatalf("%s %v", c.stem, err)
		}
		if res.Layout != c.family || !slices.Equal(res.MapShards, []string{c.shard}) {
			t.Fatalf("%s layout %q shards %v", c.stem, res.Layout, res.MapShards)
		}
		if !strings.Contains(res.MapNote, "calibration maps located") {
			t.Fatalf("%s %s", c.stem, res.MapNote)
		}
		if c.family == "ME7.2" && len(res.Maps) < 200 {
			t.Fatalf("%s located %d", c.stem, len(res.Maps))
		}
		if c.family == "ME7.4.4" {
			low := 0
			for _, m := range res.Maps {
				if m.Addr < 0x810000 {
					low++
				}
			}
			if low > 0 {
				t.Fatalf("%s %d maps below 0x810000", c.stem, low)
			}
		}
	}
}

func TestME72OwnSigs(t *testing.T) {
	for _, stem := range []string{"0261204790-67303621.bin", "0261204790-74003603.bin"} {
		img, err := os.ReadFile(filepath.Join("..", "..", "ecu-corpus", "images", "0261204790", stem))
		if err != nil {
			t.Skip(err)
		}
		res, err := Generate(Options{Image: img, ImageName: stem, Scale: "off"})
		if err != nil {
			t.Fatal(err)
		}
		if res.File.Connect != "SLOW-0x11" || res.File.Session != 0x86 {
			t.Fatalf("%s connect %q session %02X", stem, res.File.Connect, res.File.Session)
		}
		if stem != "0261204790-67303621.bin" {
			continue
		}
		got := map[string]uint32{}
		for _, it := range res.File.Items {
			got[it.Name] = it.Addr
		}
		for _, m := range res.Maps {
			got[m.Name] = m.Addr
			if m.Name == "KFMIOP" && (m.X == nil || m.X.Addr != 0x814578 || m.Y == nil || m.Y.Addr != 0x8146A2) {
				t.Errorf("KFMIOP axes %+v %+v", m.X, m.Y)
			}
		}
		// tmst was a VAG hit on nmot's address.
		for name, want := range map[string]uint32{"nmot": 0xF840, "wkr_5": 0xF7E9, "tmst": 0, "KFMIOP": 0x814376, "TABGBTS": 0x81B3C6} {
			if got[name] != want {
				t.Errorf("%s %#x, want %#x", name, got[name], want)
			}
		}
	}
}

func TestVAGShardSelection(t *testing.T) {
	img, err := os.ReadFile(filepath.Join("..", "..", "ecu-corpus", "images", "4B0906018", "4B0906018P-0006.bin"))
	if err != nil {
		t.Skip(err)
	}
	fam, shard, err := config.RomFamily(img)
	if err != nil || fam != "" || shard != "" {
		t.Fatalf("family %q shard %q %v", fam, shard, err)
	}
	res, err := Generate(Options{Image: img, ImageName: "4B0906018P-0006.bin", Scale: "off"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"common.yaml", "family.yaml", "x22.yaml"}
	if res.Layout != "F22" || !slices.Equal(res.MapShards, want) {
		t.Fatalf("layout %q shards %v", res.Layout, res.MapShards)
	}
	if res.File.Connect != "SLOW-0x11" {
		t.Fatalf("connect %q", res.File.Connect)
	}
}

func TestEGKSRefine(t *testing.T) {
	for _, c := range []struct{ part, stem, layout string }{
		{"8E0909518", "8E0909518AA-0004.bin", "24G"},
		{"8E0909518", "8E0909518AK-0003.bin", "24KS"},
		{"4B0906018", "4B0906018DC-0001.bin", "24E"},
	} {
		img, err := os.ReadFile(filepath.Join("..", "..", "ecu-corpus", "images", c.part, c.stem))
		if err != nil {
			t.Skip(err)
		}
		res, err := Generate(Options{Image: img, ImageName: c.stem, Scale: "off"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Layout != c.layout || res.LayoutLine != "layout: "+c.layout {
			t.Fatalf("%s layout %q note %q", c.stem, res.Layout, res.LayoutLine)
		}
	}
}
