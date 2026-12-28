package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGuessShardsParity(t *testing.T) {
	ns, err := LoadNeedles("")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "parity", "images.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	guessed := 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		stem := strings.TrimPrefix(line, "- ")
		img := readCorpusBin(t, stem)
		if img == nil {
			t.Skip("ecu-corpus images missing")
		}
		fam, _, err := RomFamily(img)
		if err != nil {
			t.Fatal(err)
		}
		if fam != "" {
			continue
		}
		sel, err := SelectMapSigsImage(img, ns)
		if err != nil {
			t.Fatal(err)
		}
		if sel.Override {
			t.Fatalf("%s used override", stem)
		}
		if sel.Block == "" {
			_, shardFrom, err := guessBlock(img, ns)
			if err != nil {
				t.Fatal(err)
			}
			if shardFrom == "" {
				t.Fatalf("%s: layout not detected", stem)
			}
		}
		guessed++
	}
	if guessed == 0 {
		t.Fatal("no parity image guessed a shard set")
	}
}

func TestSelectMapSigsImageGuess(t *testing.T) {
	ns, err := LoadNeedles("")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		stem, block string
		shards      []string
	}{
		{"06A906032HF-0006", "24BCD", []string{"common.yaml", "24bcd.yaml", "24bcd-nl-lp-cb.yaml"}},
		{"06A906032S-0004", "X22", []string{"common.yaml", "family.yaml", "x22.yaml"}},
		{"8N0906018Q-0004", "X22", []string{"common.yaml", "family.yaml", "x22.yaml"}},
	} {
		img := readCorpusBin(t, c.stem)
		if img == nil {
			t.Skip("ecu-corpus images missing")
		}
		sel, err := SelectMapSigsImage(img, ns)
		if err != nil {
			t.Fatal(err)
		}
		if sel.Block != c.block || sel.Override || !slices.Equal(sel.Shards, c.shards) {
			t.Fatalf("%s %#v", c.stem, sel)
		}
	}
}

func TestLayoutLine(t *testing.T) {
	if got := LayoutLine("X22", false); got != "layout: X22" {
		t.Fatalf("%q", got)
	}
	if got := LayoutLine("X22", true); got != "layout: X22 (override)" {
		t.Fatalf("%q", got)
	}
	if got := LayoutLine("", false); got != "warning: layout not detected" {
		t.Fatalf("%q", got)
	}
}

func TestRefineEGKS(t *testing.T) {
	shards := []string{"common.yaml", "family.yaml", "24egks.yaml"}
	has := func(names ...string) func(string) bool {
		set := map[string]bool{}
		for _, n := range names {
			set[n] = true
		}
		return func(n string) bool { return set[n] }
	}
	if got := RefineEGKS("", shards, has("NMAXF")); got != "24E" {
		t.Fatalf("24E %q", got)
	}
	if got := RefineEGKS("", shards, has("SNM16OPUW")); got != "24G" {
		t.Fatalf("24G %q", got)
	}
	if got := RefineEGKS("", shards, has()); got != "24KS" {
		t.Fatalf("24KS %q", got)
	}
	if got := RefineEGKS("24G", shards, has()); got != "24G" {
		t.Fatalf("kept %q", got)
	}
	if got := RefineEGKS("", append(shards, "05a.yaml"), has()); got != "" {
		t.Fatalf("05A %q", got)
	}
}

func readCorpusBin(t *testing.T, stem string) []byte {
	t.Helper()
	hits, err := filepath.Glob(filepath.Join("..", "ecu-corpus", "images", "*", stem+".bin"))
	if err != nil || len(hits) == 0 {
		return nil
	}
	img, err := os.ReadFile(hits[0])
	if err != nil {
		return nil
	}
	return img
}
