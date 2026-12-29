package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/info/parity"
	"go.nyet.org/me7-logger/internal/cli"
	"go.nyet.org/me7-logger/internal/ecucorpus"
)

const onboardHelp = `
Lists corpus images that are not in the parity set yet.
Columns are name, family, score, and add. Score is how many
stage and benchmark names sit at one address. add is yes when
--submit would write the image. A score does not hold it out.
An unreadable bin stays off the list. Generate detects the layout.
A layouts.yaml id is only for an image that fails detection.
Without one, generate guesses the closest layout.

` + nameArg

const statusUnsupported = "unsupported"

func cmdOnboard(args []string) error {
	fs := cli.NewFlagSet("me7parity", "onboard", "[--submit] [NAME...]", onboardHelp)
	data := fs.StringP("data", "d", "testdata/parity", "parity root `<dir>`")
	corpus := fs.String("corpus", ecucorpus.Dir("."), "ecu-corpus checkout `<dir>`: corpus.tsv and images/<part>/<stem>.bin; XDFKIT_CORPUS sets the default")
	submit := fs.Bool("submit", false, "add each image whose bin opens")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := ecucorpus.Load(*corpus)
	if err != nil {
		return err
	}
	o := &onboard{data: *data, c: c}
	only := fs.Args()
	if len(only) > 0 {
		if only, err = o.resolve(only); err != nil {
			return err
		}
	}
	return o.all(only, *submit)
}

func (o *onboard) all(only []string, submit bool) error {
	cands, err := o.picked(only)
	if err != nil {
		return err
	}
	var score []string
	add := map[string]bool{}
	for _, row := range cands {
		if row.status == statusUnsupported {
			continue
		}
		score = append(score, row.name)
		add[row.name] = true
	}
	rows, err := o.triage(score)
	if err != nil {
		return err
	}
	scored := map[string]triageRow{}
	for _, row := range rows {
		scored[row.name] = row
	}
	o.printWork(cands, scored, add)
	if !submit {
		return nil
	}
	return o.writeAdded(score)
}

type onboard struct {
	data string
	c    *ecucorpus.Corpus
}

type candidate struct {
	name, status, family string
}

func (o *onboard) resolve(args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, nil
	}
	rows, err := o.picked(args)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.name
	}
	return out, nil
}

func (o *onboard) picked(only []string) ([]candidate, error) {
	rows, err := o.candidates()
	if err != nil {
		return nil, err
	}
	if len(only) == 0 {
		return rows, nil
	}
	names := make([]string, len(rows))
	by := map[string]candidate{}
	for i, row := range rows {
		names[i], by[row.name] = row.name, row
	}
	hit, err := matchStems(names, only)
	if err != nil {
		return nil, err
	}
	out := make([]candidate, len(hit))
	for i, n := range hit {
		out[i] = by[n]
	}
	return out, nil
}

func (o *onboard) printWork(rows []candidate, scored map[string]triageRow, add map[string]bool) {
	if len(rows) == 0 {
		return
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
	nameW, famW := len("name"), len("family")
	for _, row := range rows {
		nameW = max(nameW, len(row.name))
		famW = max(famW, len(row.family))
	}
	fmt.Printf("%-*s  %-*s  score  add\n", nameW, "name", famW, "family")
	for _, row := range rows {
		fam := row.family
		if fam == "" {
			fam = "-"
		}
		score := "-"
		if got, ok := scored[row.name]; ok && got.frac != "" {
			score = got.frac
		}
		yn := "no"
		if add[row.name] {
			yn = "yes"
		}
		fmt.Printf("%-*s  %-*s  %-5s  %s\n", nameW, row.name, famW, fam, score, yn)
	}
}

func (o *onboard) candidates() ([]candidate, error) {
	scored, err := yamlNames(filepath.Join(o.data, "images.yaml"))
	if err != nil {
		return nil, err
	}
	scoredSet := map[string]struct{}{}
	for _, n := range scored {
		scoredSet[n] = struct{}{}
	}
	var rows []candidate
	for _, n := range o.c.Names() {
		if _, ok := scoredSet[n]; ok {
			continue
		}
		row, err := o.oneCandidate(n)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (o *onboard) oneCandidate(name string) (candidate, error) {
	row := candidate{name: name}
	path, err := o.c.Path(name)
	if err != nil {
		return row, err
	}
	st, err := os.Stat(path)
	if err != nil {
		row.status = statusUnsupported
		return row, nil
	}
	img, err := os.ReadFile(path)
	if err != nil {
		row.status = statusUnsupported
		return row, nil
	}
	row.family, err = config.Family(img)
	if err != nil {
		return row, err
	}
	if st.Size() != 512*1024 && st.Size() != 1024*1024 {
		row.status = statusUnsupported
	}
	return row, nil
}

type triageRow struct {
	name, frac string
}

func (o *onboard) triage(names []string) ([]triageRow, error) {
	if len(names) == 0 {
		return nil, nil
	}
	return o.scoreNames(names)
}

func (o *onboard) scoreNames(names []string) ([]triageRow, error) {
	tmp, err := os.MkdirTemp("", "me7-onboard-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for _, name := range []string{"names", "datasets.yaml", "confidence.yaml"} {
		if err := os.Symlink(absJoin(o.data, name), filepath.Join(tmp, name)); err != nil {
			return nil, err
		}
	}
	var list strings.Builder
	for _, n := range names {
		fmt.Fprintf(&list, "- %s\n", n)
	}
	if err := os.WriteFile(filepath.Join(tmp, "images.yaml"), []byte(list.String()), 0o644); err != nil {
		return nil, err
	}
	rep, err := parity.Run(tmp, o.c)
	if err != nil {
		return nil, err
	}
	got := map[string]parity.Image{}
	for _, im := range rep.ME7Info {
		got[strings.TrimSuffix(im.Name, ".bin")] = im
	}
	var out []triageRow
	for _, n := range names {
		im, ok := got[n]
		row := triageRow{name: n, frac: "0/0"}
		if ok {
			row.frac = fmt.Sprintf("%d/%d", im.Hit, im.Total)
		}
		out = append(out, row)
	}
	return out, nil
}

func absJoin(elem ...string) string {
	p := filepath.Join(elem...)
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

// writeAdded puts every name in images.yaml. This command does not write
// layouts.yaml. Detection runs first; an override is only for detection failure.
func (o *onboard) writeAdded(names []string) error {
	if len(names) == 0 {
		return nil
	}
	imgPath := filepath.Join(o.data, "images.yaml")
	imgBak, err := os.ReadFile(imgPath)
	if err != nil {
		return err
	}
	images := string(imgBak)
	for _, name := range names {
		images, err = insertSorted(images, name, "- "+name)
		if err != nil {
			return err
		}
	}
	if err := os.WriteFile(imgPath, []byte(images), 0o644); err != nil {
		_ = os.WriteFile(imgPath, imgBak, 0o644)
		return err
	}
	for _, name := range names {
		fmt.Printf("added %s\n", name)
	}
	return nil
}

func yamlNames(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(b), "\n") {
		if key, ok := listKey(line); ok {
			names = append(names, key)
		}
	}
	return names, nil
}

func listKey(line string) (string, bool) {
	s := strings.TrimSpace(line)
	if !strings.HasPrefix(s, "- ") {
		return "", false
	}
	s, _, _ = strings.Cut(strings.TrimSpace(s[2:]), " #")
	s = strings.Trim(strings.TrimSpace(s), `"`)
	return s, s != ""
}

func insertSorted(text, key, line string) (string, error) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	at := len(lines)
	for i, ln := range lines {
		k, ok := listKey(ln)
		if !ok {
			continue
		}
		if k == key {
			return "", fmt.Errorf("%s already listed", key)
		}
		if k > key {
			at = i
			for at > 0 && strings.HasPrefix(strings.TrimSpace(lines[at-1]), "#") {
				at--
			}
			// A comment above the first entry is the file header.
			if at == 0 {
				at = i
			}
			break
		}
	}
	return splice(lines, at, line), nil
}

func splice(lines []string, at int, line string) string {
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, line)
	out = append(out, lines[at:]...)
	return strings.Join(out, "\n") + "\n"
}
