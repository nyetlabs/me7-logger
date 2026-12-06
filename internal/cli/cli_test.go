package cli

import (
	"io"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		args []string
		ok   bool
	}{
		{[]string{"--maps", "-o", "x", "img"}, true},
		{[]string{"-a", "d", "--core=a", "img"}, true},
		{[]string{"--alias", "d", "img"}, true},
		{[]string{"-o", "-maps", "img"}, true},
		{[]string{"img", "--maps"}, true},
		{[]string{"--", "-maps"}, true},
		{[]string{"-maps", "img"}, false},
		{[]string{"-core=a", "img"}, false},
		{[]string{"--a", "d", "img"}, false},
	} {
		fs := NewFlagSet("t", "t", "", "")
		fs.SetOutput(io.Discard)
		fs.Bool("maps", false, "")
		fs.String("core", "", "")
		fs.StringP("output", "o", "", "")
		alias := fs.StringP("alias", "a", "", "")
		err := fs.Parse(tc.args)
		if (err == nil) != tc.ok {
			t.Fatalf("%q: err %v, want ok %v", tc.args, err, tc.ok)
		}
		if err == nil && *alias != "" && !fs.Changed("alias") {
			t.Fatalf("%q: --alias %q not marked changed", tc.args, *alias)
		}
	}
}

func TestExpandCountShorthand(t *testing.T) {
	got := ExpandCountShorthand([]string{"-vvv", "-p", "x", "--verbose"}, 'v')
	want := []string{"-v", "-v", "-v", "-p", "x", "--verbose"}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%q", got)
		}
	}
	if ExpandCountShorthand([]string{"-vs", "-v"}, 'v')[0] != "-vs" {
		t.Fatal("mixed short left alone")
	}
}
