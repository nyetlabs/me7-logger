// Package cli holds the flag conventions shared by the programs:
// pflag, so a one-letter flag takes one hyphen and a long flag takes two.
package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/pflag"
)

// NewFlagSet returns a flag set for "prog name" whose -h prints synopsis,
// the flags, and detail. An empty name is omitted, so the report command
// prints "prog synopsis".
func NewFlagSet(prog, name, synopsis, detail string) *pflag.FlagSet {
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.SortFlags = false
	fs.Usage = func() {
		head := prog
		if name != "" {
			head += " " + name
		}
		fmt.Fprintf(fs.Output(), "Usage: %s %s\n\nFlags:\n%s%s", head, synopsis, fs.FlagUsages(), detail)
	}
	return fs
}

// ExpandCountShorthand turns -vvv into -v -v -v for letter (e.g. 'v') so
// pflag CountP accepts stacked short flags. Long flags and other shorts are
// left alone.
func ExpandCountShorthand(args []string, letter byte) []string {
	out := make([]string, 0, len(args))
	flag := "-" + string(letter)
	let := string(letter)
	for _, a := range args {
		if len(a) >= 2 && a[0] == '-' && a[1] != '-' && strings.Trim(a[1:], let) == "" {
			for range a[1:] {
				out = append(out, flag)
			}
			continue
		}
		out = append(out, a)
	}
	return out
}
