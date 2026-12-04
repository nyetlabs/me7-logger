package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSanitizeTag(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""}, {"pull2", "pull2"}, {"pull 2!", "pull-2"}, {"---", ""}, {"a_b-c", "a_b-c"},
	} {
		if got := sanitizeTag(tc.in); got != tc.want {
			t.Errorf("sanitizeTag(%q) = %q; want %q", tc.in, got, tc.want)
		}
	}
}

func TestOpenCSV(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 10, 30, 0, 0, time.Local)
	cfg := filepath.Join("cfgs", "session.cfg")

	w, closer, path, err := openCSV("-", cfg, "", dir, now)
	if err != nil || w != os.Stdout || closer != nil || path != "" {
		t.Fatalf("stdout: w=%v closerNil=%v path=%q err=%v", w, closer == nil, path, err)
	}

	explicit := filepath.Join(dir, "out.csv")
	w, closer, path, err = openCSV(explicit, cfg, "", dir, now)
	if err != nil || path != explicit || closer == nil {
		t.Fatalf("explicit: path=%q closerNil=%v err=%v", path, closer == nil, err)
	}
	w.Write([]byte("a\n"))
	closer()
	w, closer, _, err = openCSV(explicit, cfg, "", dir, now)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("b\n"))
	closer()
	if body, _ := os.ReadFile(explicit); string(body) != "a\nb\n" {
		t.Fatalf("append = %q", body)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 || ents[0].Name() != "out.csv" {
		t.Fatalf("explicit created extra: %#v", ents)
	}

	auto := filepath.Join(dir, "logs")
	want := filepath.Join(auto, "session_2026-12-04_10-30-00_pull-2.csv")
	_, closer, path, err = openCSV("", cfg, "pull 2!", auto, now)
	if err != nil || path != want {
		t.Fatalf("auto = %q err=%v; want %q", path, err, want)
	}
	closer()
	_, closer, path, err = openCSV("", cfg, "pull 2!", auto, now)
	want2 := filepath.Join(auto, "session_2026-12-04_10-30-00_pull-2_2.csv")
	if err != nil || path != want2 {
		t.Fatalf("collision = %q err=%v; want %q", path, err, want2)
	}
	closer()
}
