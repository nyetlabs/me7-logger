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
		id := LayoutID(img)
		listed, err := SelectMapSigs(id)
		if err != nil {
			t.Fatal(err)
		}
		sel, err := SelectMapSigsImage(img, ns)
		if err != nil {
			t.Fatal(err)
		}
		if listed.Block == "" {
			continue
		}
		if sel.Block != listed.Block || !slices.Equal(sel.Shards, listed.Shards) {
			t.Fatalf("%s listed select %#v", stem, sel)
		}
		block, shardFrom, err := guessBlock(img, ns)
		if err != nil {
			t.Fatal(err)
		}
		if block != "" && block != listed.Block {
			t.Fatalf("%s guessed %q, listed %s", stem, block, listed.Block)
		}
		if shardFrom == "" {
			continue
		}
		got, _, err := mapSigShardNamesForBlock(shardFrom)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, listed.Shards) {
			t.Fatalf("%s guessed %s shards %v, listed %s %v", stem, shardFrom, got, listed.Block, listed.Shards)
		}
		guessed++
	}
	if guessed == 0 {
		t.Fatal("no parity image guessed a shard set")
	}
}

func TestSelectMapSigsImageListed(t *testing.T) {
	img := readCorpusBin(t, "06A906032HF-0006")
	if img == nil {
		t.Skip("ecu-corpus images missing")
	}
	ns, err := LoadNeedles("")
	if err != nil {
		t.Fatal(err)
	}
	sel, err := SelectMapSigsImage(img, ns)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"common.yaml", "24bcd.yaml", "24bcd-nl-lp-cb.yaml"}
	if sel.Block != "24BCD" || !slices.Equal(sel.Shards, want) {
		t.Fatalf("%#v", sel)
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
