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
	detected := 0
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
		if sel.Guess == nil {
			if sel.Note != "" {
				t.Fatalf("%s used override", stem)
			}
			detected++
		}
	}
	if detected == 0 {
		t.Fatal("no parity image detected a shard set")
	}
}

func TestSelectMapSigsImageGuess(t *testing.T) {
	ns, err := LoadNeedles("")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		stem, line string
		shards     []string
	}{
		{"06A906032HF-0006", "24BCD", []string{"common.yaml", "24bcd.yaml", "24bcd-nl-lp-cb.yaml"}},
		{"8D0907551F-0001", "23g", []string{"common.yaml", "family.yaml", "23g.yaml"}},
		{"06A906032S-0004", "X22", []string{"common.yaml", "family.yaml", "x22.yaml"}},
		{"8N0906018Q-0004", "X22", []string{"common.yaml", "family.yaml", "x22.yaml"}},
		{"4B0907551AH-0002", "22N (guess, 1 needle off)", []string{"common.yaml", "family.yaml", "22n.yaml", "22m.yaml"}},
	} {
		img := readCorpusBin(t, c.stem)
		if img == nil {
			t.Skip("ecu-corpus images missing")
		}
		sel, err := SelectMapSigsImage(img, ns)
		if err != nil {
			t.Fatal(err)
		}
		if LayoutLine(sel.Block, sel.Note) != "layout: "+c.line || len(sel.Parts) != len(sel.Shards) ||
			!slices.Equal(sel.Shards[:min(len(c.shards), len(sel.Shards))], c.shards) {
			t.Fatalf("%s %#v", c.stem, sel)
		}
		if g := sel.Guess; g == nil && len(sel.Shards) != len(c.shards) ||
			g != nil && (sel.Block != "" || g.Own != 3 || slices.Contains(sel.Shards, "me78.yaml")) {
			t.Fatalf("%s guess %#v", c.stem, sel)
		}
	}
}

func TestLayoutLine(t *testing.T) {
	for want, got := range map[string]string{
		"layout: X22":                        LayoutLine("X22", ""),
		"layout: X22 (override)":             LayoutLine("X22", "(override)"),
		"layout: X22 (guess, 2 needles off)": LayoutLine("", "X22 (guess, 2 needles off)"),
	} {
		if got != want {
			t.Fatalf("%q, want %q", got, want)
		}
	}
}

func TestRefineEGKS(t *testing.T) {
	for want, c := range map[string][2]string{"24E": {"", "NMAXF"}, "24G": {"", "SNM16OPUW"}, "24KS": {"", ""}, "05A": {"05A", "NMAXF"}} {
		if got := RefineEGKS(c[0], []string{"common.yaml", "24egks.yaml"}, func(n string) bool { return n == c[1] }); got != want {
			t.Fatalf("%q, want %q", got, want)
		}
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
