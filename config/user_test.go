package config

import (
	"os"
	"path/filepath"
	"testing"

	"go.nyet.org/me7-logger/mapfile"
)

func TestMeasureRejectsAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.yaml")
	body := "measurements:\n- name: dzwb\n  address: \"0x1\"\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMeasures(path, ""); err == nil {
		t.Fatal("address was accepted")
	}
}

func TestNeedleNeedsPattern(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.yaml")
	body := "measurements:\n- name: nope\n  unique: true\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMeasures(path, ""); err == nil {
		t.Fatal("needle without needle_hex was accepted")
	}
}

func TestFactorRatio(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"1/256", 1.0 / 256},
		{"10/256", 10.0 / 256},
		{"100/256", 100.0 / 256},
		{"100/0x10000", 100.0 / 0x10000},
		{"1/0x10000", 1.0 / 0x10000},
		{"1/0xffff", 1.0 / 0xffff},
		{"-3/4", -0.75},
		{"1/36", 1.0 / 36},
	}
	for _, c := range cases {
		got, err := mapfile.ParseRatio(c.in)
		if err != nil || got != c.want {
			t.Fatalf("%s: got %v err %v", c.in, got, err)
		}
	}
	path := filepath.Join(t.TempDir(), "m.yaml")
	body := "measurements:\n- name: byte\n  size: 1\n  factor: 1/256\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ms, err := LoadMeasures(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].Name != "byte" || ms[0].A != 1.0/256 {
		t.Fatalf("%+v", ms)
	}
}

func TestConversionOmitsSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.yaml")
	body := "conversions:\n- unit: custom2\n  factor: 7\nmeasurements:\n- name: word\n  unit: custom2\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ms, err := LoadMeasures(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].Name != "word" || ms[0].Size != DefaultSize || ms[0].A != 7 {
		t.Fatalf("%+v", ms)
	}
}

func TestNamedConversionKeepsBlankUnit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.yaml")
	body := "conversions:\n- name: blank\n  unit: \"\"\n  factor: 7\nmeasurements:\n- name: word\n  conversion: blank\n- name: kept\n  conversion: blank\n  unit: \"%\"\n  signed: true\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ms, err := LoadMeasures(path, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Measure{}
	for _, m := range ms {
		got[m.Name] = m
	}
	word := got["word"]
	if word.Size != DefaultSize || word.Unit != "" || word.A != 7 {
		t.Fatalf("%+v", word)
	}
	kept := got["kept"]
	if kept.Unit != "%" || !kept.Signed || kept.A != 7 {
		t.Fatalf("%+v", kept)
	}
}
