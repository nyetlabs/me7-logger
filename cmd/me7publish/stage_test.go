package main

import (
	"os"
	"path/filepath"
	"testing"

	"go.nyet.org/me7-logger/internal/ecucorpus"
)

func TestExpandCommon(t *testing.T) {
	vehicles := map[string]vehicle{
		"8D0907551M-0002":  {Engine: "2.7T", Code: "APB", Vehicle: "S4", Year: "2001.5", Gearbox: "manual", Market: "NA"},
		"4D1907558-0002":   {Engine: "4.2T", Code: "BCY", Vehicle: "RS6", Market: "EU"},
		"8D0907551AA-4000": {Engine: "2.7T", Code: "APB", Vehicle: "S4", Gearbox: "automatic", Market: "NA"},
		"PART-0001":        {Engine: "1.8T", Code: "A", Vehicle: "X"},
		"PART-0002":        {Engine: "1.8T", Code: "B", Vehicle: "X"},
	}
	expandCommon([]string{
		"8D0907551M-0001",
		"8D0907551M-0002",
		"4D1907558-0004",
		"8D0907551AA-0001",
		"PART-0003",
		"ODD-0001",
	}, vehicles)
	got := vehicles["8D0907551M-0001"]
	if got.Code != "APB" || got.Gearbox != "manual" || got.Year != "2001.5" {
		t.Fatalf("M-0001 %+v", got)
	}
	if vehicles["8D0907551M-0002"].Year != "2001.5" {
		t.Fatalf("source year %q", vehicles["8D0907551M-0002"].Year)
	}
	if vehicles["4D1907558-0004"].Code != "BCY" {
		t.Fatalf("0004 %+v", vehicles["4D1907558-0004"])
	}
	if _, ok := vehicles["8D0907551AA-0001"]; ok {
		t.Fatal("4000 copied onto a -0xxx name")
	}
	if _, ok := vehicles["PART-0003"]; ok {
		t.Fatal("disagreement copied")
	}
	if _, ok := vehicles["ODD-0001"]; ok {
		t.Fatal("copied without a source row")
	}
}

func TestExpandCanonicalFile(t *testing.T) {
	root, err := ecucorpus.ModuleRoot()
	if err != nil {
		t.Fatal(err)
	}
	yamlPath := filepath.Join(root, "..", "ecu-shape", "vehicles.yaml")
	corpusPath := filepath.Join(root, "..", "ecu-corpus")
	if _, err := os.Stat(yamlPath); err != nil {
		t.Skip(yamlPath)
	}
	c, err := ecucorpus.Load(corpusPath)
	if err != nil {
		t.Skip(err)
	}
	vehicles, err := loadVehicles(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	expandCommon(corpusNames(c), vehicles)
	if vehicles["8D0907551M-0002"].Year != "2001.5" {
		t.Fatalf("M-0002 year %q", vehicles["8D0907551M-0002"].Year)
	}
	if vehicles["8D0907551M-0001"].Year != "2001.5" {
		t.Fatalf("M-0001 year %q", vehicles["8D0907551M-0001"].Year)
	}
	for _, name := range []string{
		"06A906032HN-0001",
		"4B0906018DH-0004",
		"4B0906018DQ-0060",
		"4D1907558-0004",
		"8D0907551M-0001",
		"8E0909518AK-0003",
		"8N0906018BB-0003",
	} {
		v, ok := vehicles[name]
		if !ok || v.Code == "" {
			t.Errorf("%s: %+v present=%v", name, v, ok)
		}
	}
}
