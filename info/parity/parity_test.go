package parity

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.nyet.org/me7-logger/config"
	"go.nyet.org/me7-logger/info/generate"
	"go.nyet.org/me7-logger/internal/ecucorpus"
	"go.nyet.org/me7-logger/needle"
	"go.nyet.org/me7-logger/record"
)

func TestMatchMapsFileOffset(t *testing.T) {
	got := []Map{{Name: "KFZW", Addr: needleBase + 0x1234}}
	want := []Map{{Name: "KFZW", Addr: 0x1234}, {Name: "LAMFA", Addr: 0x2000}}
	hit, n := matchMaps(got, want)
	if hit != 1 || n != 2 {
		t.Fatalf("%d/%d", hit, n)
	}
}

const needleBase = 0x800000

func TestTitleNamer(t *testing.T) {
	for _, tc := range []struct{ third, want string }{
		{"Software Version", "CWDLSU TC6LDPC5 Software Version"},
		{"Axis: RPM (PID)", "CWDLSU TC6LDPC5 PID"},
	} {
		titles := []string{"Codewort für DLSU (CWDLSU)", "(TC6LDPC5)", tc.third}
		nameOf := titleNamer(titles)
		var names []string
		for _, s := range titles {
			names = append(names, nameOf(s))
		}
		if s := strings.Join(names, " "); s != tc.want {
			t.Errorf("%q: got %q, want %q", tc.third, s, tc.want)
		}
	}
	if got := titleNamer([]string{"KRKTE", "Axis: RPM (PID)"})("Axis: RPM (PID)"); got != "Axis: RPM (PID)" {
		t.Fatalf("minority file renamed: %q", got)
	}
}

func TestMatchAxes(t *testing.T) {
	got := []Axis{{Name: "LAMFA", ID: "x", Addr: needleBase + 0x100FF, Count: 12, Bits: 8}}
	want := []Axis{
		{Name: "LAMFA", ID: "x", Addr: 0x100FF, Count: 12, Bits: 8},
		{Name: "LAMFA", ID: "y", Addr: 0x100C2, Count: 16, Bits: 8},
	}
	hit, n := matchAxes(got, want)
	if hit != 1 || n != 2 {
		t.Fatalf("%d/%d", hit, n)
	}
	got[0].Bits = 16
	hit, n = matchAxes(got, want)
	if hit != 0 || n != 2 {
		t.Fatalf("width %d/%d", hit, n)
	}
}

func TestCoverCountsNameOnce(t *testing.T) {
	got := cover([]string{"nmot", "rl"}, [][]string{{"nmot"}, {"nmot"}})
	if got.String() != "50.0% (1/2)" {
		t.Fatal(got)
	}
}

func TestCoverMissUntilLocated(t *testing.T) {
	miss := cover([]string{"wkrdy"}, [][]string{{"nmot"}})
	if miss.String() != "0.0% (0/1)" {
		t.Fatal(miss)
	}
	hit := cover([]string{"wkrdy"}, [][]string{{"nmot"}, {"wkrdy"}})
	if hit.String() != "100.0% (1/1)" {
		t.Fatal(hit)
	}
}

func TestScoreTunerOneAddress(t *testing.T) {
	maps := []record.Map{
		{Name: "KFZW", Addr: needleBase + 0x10, X: &record.Axis{Addr: needleBase + 0x11, Count: 8, Bits: 8}},
		{Name: "KFZW", Addr: needleBase + 0x10},
		{Name: "LAMFA", Addr: needleBase + 0x20, X: &record.Axis{Addr: needleBase + 0x21, Count: 4, Bits: 8}},
		{Name: "LAMFA", Addr: needleBase + 0x30, X: &record.Axis{Addr: needleBase + 0x31, Count: 4, Bits: 8}},
		{Name: "KFKHFM", Addr: needleBase + 0x40},
	}
	got := scoreTuner([]string{"KFZW", "LAMFA", "KFKHFM"}, nil, maps, nil)
	if got.String() != "33.3% (1/3)" {
		t.Fatal(got)
	}
	got = scoreTuner([]string{"KFZW", "LAMFA", "KFKHFM"}, map[string]int{"KFKHFM": 0}, maps, nil)
	if got.String() != "66.7% (2/3)" {
		t.Fatal(got)
	}
}

func TestScoreTunerAxisMatchesReference(t *testing.T) {
	maps := []record.Map{{
		Name: "KFZW", Addr: 0x10,
		X: &record.Axis{Addr: 0x20, Count: 8, Bits: 8},
		Y: &record.Axis{Addr: 0x30, Count: 6, Bits: 16},
	}}
	row := refRow{
		name: "KFZW", addr: 0x10,
		axes: map[string]axisSig{
			"x": {id: "x", addr: 0x20, count: 8, bits: 8},
			"y": {id: "y", addr: 0x30, count: 6, bits: 16},
		},
	}
	if got := scoreTuner([]string{"KFZW"}, nil, maps, []refRow{row}); got.String() != "100.0% (1/1)" {
		t.Fatal(got)
	}
	row.axes["y"] = axisSig{id: "y", addr: 0x30, count: 3, bits: 16}
	if got := scoreTuner([]string{"KFZW"}, nil, maps, []refRow{row}); got.Hit != 1 {
		t.Fatal(got)
	}
	dims := map[string]int{"KFZW": 2}
	_, axes := tunerScore([]string{"KFZW"}, dims, maps, []refRow{row})
	if axes.Hit != 2 || axes.Total != 2 {
		t.Fatal(axes)
	}
	maps[0].Y = nil
	if got := scoreTuner([]string{"KFZW"}, dims, maps, nil); got.Hit != 0 {
		t.Fatal(got)
	}
	_, axes = tunerScore([]string{"KFZW"}, dims, maps, nil)
	if axes.Hit != 0 || axes.Total != 0 {
		t.Fatal(axes)
	}
	other := []refRow{{name: "OTHER", addr: 0x10}}
	if got := scoreTuner([]string{"KFZW"}, nil, maps, other); got.Hit != 1 {
		t.Fatal(got)
	}
	_, axes = tunerScore([]string{"KFZW", "KFKHFM"}, map[string]int{"KFZW": 2, "KFKHFM": 0}, []record.Map{
		{Name: "KFZW", Addr: 0x10, X: &record.Axis{Addr: 0x20, Count: 8, Bits: 8}, Y: &record.Axis{Addr: 0x30, Count: 6, Bits: 16}},
		{Name: "KFKHFM", Addr: 0x40},
	}, nil)
	if axes.Hit != 2 || axes.Total != 2 {
		t.Fatal(axes)
	}
	_, axes = tunerScore([]string{"KFKHFM"}, map[string]int{"KFKHFM": 0}, []record.Map{
		{Name: "KFKHFM", Addr: 0x40},
	}, nil)
	if axes.Total != 0 {
		t.Fatal(axes)
	}
}

func TestOneCellListedCurve(t *testing.T) {
	dims, want := map[string]int{"LDRQ0DY": 1}, []string{"LDRQ0DY"}
	check := func(maps []record.Map, hit, axes int) {
		t.Helper()
		if got := scoreTuner(want, dims, maps, nil); got.Hit != hit {
			t.Fatalf("hit %s", got)
		}
		_, a := tunerScore(want, dims, maps, nil)
		if a.Hit != axes || a.Total != axes {
			t.Fatalf("axes %s", a)
		}
	}
	check([]record.Map{{Name: "LDRQ0DY", Addr: 0x10, Rows: 1, Cols: 1, Bits: 16, Unit: "%/100hPa"}}, 1, 0)
	check([]record.Map{{Name: "LDRQ0DY", Addr: 0x10, Bits: 16, Unit: "%/100hPa"}}, 0, 0)
	curve := []record.Map{{Name: "LDRQ0DY", Addr: 0x10, Rows: 1, Cols: 16, Bits: 16, Unit: "%/100hPa"}}
	check(curve, 0, 0)
	curve[0].X = &record.Axis{Addr: 0x20, Count: 16, Bits: 8, Unit: "Upm"}
	check(curve, 1, 1)
}

func TestReferenceHitPad(t *testing.T) {
	row := refRow{name: "LAMFA", addr: 0x2B, axes: map[string]axisSig{
		"x": {id: "x", addr: 0x1F, count: 6, bits: 16},
	}}
	if !referenceHit(record.Map{Name: "LAMFA", Addr: 0x2C}, []refRow{row}) {
		t.Fatal("pad shifted body did not match")
	}
	// 8D0907551G: even X ends on our body; DAMOS listed the prior byte.
	row.axes["x"] = axisSig{id: "x", addr: 0x20, count: 6, bits: 16}
	if !referenceHit(record.Map{Name: "LAMFA", Addr: 0x2C}, []refRow{row}) {
		t.Fatal("even axis ending on body did not match")
	}
	if referenceHit(record.Map{Name: "LAMFA", Addr: 0x2D}, []refRow{row}) {
		t.Fatal("body past the axis end matched")
	}
}

func TestRunLayout(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.bin", "")
	write("b.bin", "")
	write("names/memory.yaml", "benchmark:\n  names: [nmot]\nstages:\n  1:\n    names: [nmot]\n")
	write("names/tuner.yaml", "tiers:\n  D:\n    2: [KFZW, LAMFA]\n")
	write("defs/a.json", modelJSON("damos", 3))
	defOf := func(stem string) string {
		if stem == "a" {
			return filepath.Join(dir, "defs/a.json")
		}
		return ""
	}
	gen := func(name string, _ []byte) ([]record.Item, []record.Map, string, string, error) {
		switch name {
		case "a.bin":
			return []record.Item{{Name: "nmot", Addr: 0xF878, Size: 1}, {Name: "ti_avg", Addr: 0x10, Size: 2}},
				[]record.Map{{Name: "KFZW", Addr: needleBase + 0x10, X: &record.Axis{Addr: needleBase + 0x11, Count: 8, Bits: 8}, Y: &record.Axis{Addr: needleBase + 0x19, Count: 6, Bits: 8}}}, "24BCD", "layout: 24BCD", nil
		case "b.bin":
			return []record.Item{{Name: "nmot", Addr: 0xF900, Size: 1}, {Name: "wkrdy", Addr: 1, Size: 1}},
				[]record.Map{{Name: "KFZW", Addr: needleBase + 0x99}}, "24BCD", "layout: 24BCD", nil
		default:
			t.Fatalf("unexpected %s", name)
			return nil, nil, "", "", nil
		}
	}
	got, err := run(dir, []string{filepath.Join(dir, "a.bin"), filepath.Join(dir, "b.bin")}, defOf, gen)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ME7Info) != 2 || got.ME7Info[0].Name != "a.bin" || got.ME7Info[0].String() != "100.0% (1/1)" || got.ME7Info[0].Ram != "A" {
		t.Fatalf("benchmark %+v", got.ME7Info)
	}
	if got.ME7Info[0].Corpus.Hit != 1 || got.ME7Info[0].Corpus.Total <= 1 {
		t.Fatalf("catalog %+v", got.ME7Info[0].Corpus)
	}
	if got.ME7Info[1].Name != "b.bin" || got.ME7Info[1].String() != "100.0% (1/1)" || got.ME7Info[1].Corpus.Total == 0 {
		t.Fatalf("benchmark %+v", got.ME7Info[1])
	}
	if len(got.Tuner) != 2 || got.Tuner[0].Name != "a.bin" || got.Tuner[1].Name != "b.bin" {
		t.Fatalf("tuner %+v", got.Tuner)
	}
	if got.Tuner[0].String() != "50.0% (1/2)" || got.Tuner[1].String() != "0.0% (0/2)" {
		t.Fatalf("tuner %+v", got.Tuner)
	}
	if len(got.XDF) != 1 || got.XDF[0].Name != "a.bin" || got.XDF[0].String() != "0.0% (0/3)" || got.XDF[0].Axis.Total != 0 {
		t.Fatalf("xdf %+v", got.XDF)
	}
}

func TestSortImages(t *testing.T) {
	ims := []Image{{Name: "c"}, {Name: "b"}, {Name: "a"}, {Name: "d"}}
	sortImages(ims, map[string]int{"a": 2, "b": 0, "c": 0})
	var got []string
	for _, im := range ims {
		got = append(got, im.Name)
	}
	if want := []string{"b", "c", "a", "d"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestReportText(t *testing.T) {
	rep := &Report{
		ME7Info: []Image{
			{Name: "a.bin", Fraction: Fraction{1, 2}, Corpus: Fraction{2, 10}, Ram: "A+", LayoutLine: "layout: 24BCD"},
			{Name: "b.bin", Corpus: Fraction{1, 10}, Ram: "D", LayoutLine: "layout: 24BCD"},
		},
		Tuner: []Image{
			{
				Name: "a.bin", Fraction: Fraction{1, 2}, Tier: "S",
				Axis: Fraction{1, 2}, Confidence: FileConf{Pct: 100, Scored: true}, Block: Fraction{3, 40},
				LayoutLine: "layout: 24BCD",
			},
			{Name: "bb.bin", Fraction: Fraction{0, 2}, NoDef: true, LayoutLine: "layout: 24BCD"},
		},
		XDF:      []Image{{Name: "a.bin", Fraction: Fraction{0, 3}, Axis: Fraction{1, 4}, LayoutLine: "layout: 24BCD"}},
		Manual:   []Image{{Name: "bb.bin", Fraction: Fraction{2, 3}, Axis: Fraction{0, 0}, LayoutLine: "layout: 24BCD"}},
		Disagree: []Disagreement{{Image: "bb.bin", Name: "KFZW", Ours: 0x12, XDF: []uint32{0x13, 0x20}}},
	}
	got := rep.Text()
	want := "" +
		"measurements    benchmark  tier     vs corpus\n" +
		"  a           1/2   50.0%  A+    2/10   20.0%  layout: 24BCD\n" +
		"  b                     -  D     1/10   10.0%  layout: 24BCD\n" +
		"\n" +
		"maps                       tier         axis  confidence         block\n" +
		"  a           1/2   50.0%  S     1/2   50.0%      100.0%  3/40    7.5%  layout: 24BCD\n" +
		"  bb          0/2    0.0%  *     0/0    0.0%           -                layout: 24BCD\n" +
		"\n" +
		"xdf damos                         axis\n" +
		"  a           0/3    0.0%  1/4   25.0%  layout: 24BCD\n" +
		"\n" +
		"xdf handmade                      axis\n" +
		"  bb          2/3   66.7%  0/0    0.0%  layout: 24BCD\n" +
		"\n" +
		"handmade xdf disagrees\n" +
		"  bb  KFZW  ours 0x12  xdf 0x13,0x20\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestDetail(t *testing.T) {
	rep := &Report{
		Tuner: []Image{
			{
				Name: "8D0907551H-0003.bin", Fraction: Fraction{1, 3}, Tier: "D",
				Open:      []OpenName{{Name: "LAMFA", Tier: "D"}, {Name: "NFS2M", Tier: "C", By: "NFSM"}, {Name: "KFZW", Tier: "C", Absent: true}},
				BlockOpen: []OpenName{{Name: "KFLDRQ1", Absent: true}},
				ConfByName: map[string]Conf{
					"KFLDIMX": {Pct: 50, Reason: "peer-diff 8/16 peerA", Scored: true},
					"KFZW":    {Pct: 100, Reason: "peer-same peerA", Scored: true},
					"LAMFA":   {Pct: 87.5, Reason: "peer-diff 2/16 peerA", Scored: true},
				},
			},
			{Name: "8D0907551L-0001.bin", Fraction: Fraction{3, 3}, Tier: "S"},
		},
		Disagree: []Disagreement{{Image: "8D0907551L-0001.bin", Name: "KFZW", Ours: 0x12, XDF: []uint32{0x13}}},
	}
	got := rep.Detail([]string{"8D0907551H-0003"})
	if strings.Contains(got, "8D0907551L") || strings.Contains(got, "handmade xdf disagrees") {
		t.Fatalf("other image leaked\n%s", got)
	}
	for _, want := range []string{"8D0907551H-0003", "open\n", "  D    LAMFA\n", "  C    NFS2M  met by NFSM\n", "  C    KFZW  absent\n", "block\n", "  -    KFLDRQ1  absent\n", "confidence\n", "  50.0% KFLDIMX  differs from peerA by 8/16 cells\n", "  87.5% LAMFA  differs from peerA by 2/16 cells\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q\n%s", want, got)
		}
	}
	both := rep.Detail([]string{"8D0907551H-0003", "8D0907551L-0001"})
	if !strings.Contains(both, "8D0907551H-0003  D    LAMFA") || !strings.Contains(both, "handmade xdf disagrees") {
		t.Fatalf("both\n%s", both)
	}
	if strings.Contains(got, "KFZW  peer-same") || strings.Contains(got, "100.0% KFZW") {
		t.Fatalf("high map listed\n%s", got)
	}
}

func TestOpenMetBy(t *testing.T) {
	scored := map[string]record.Map{
		"NFSM":      {Name: "NFSM", Unit: "x"},
		"KFPED":     {Name: "KFPED", Unit: "x"},
		"NLL2M_0_A": {Name: "NLL2M_0_A", Unit: "x"},
		"NLL2M_1_A": {Name: "NLL2M_1_A", Unit: "x"},
	}
	families := []family{
		{names: []string{"NFSM", "NFS2M", "NFS2M_0_A"}},
		{names: []string{"KFPED", "KFPED_0_A", "KFPED_1_A"}, rule: config.RuleBoth},
		{names: []string{"NLL2M", "NLL2M_0_A", "NLL2M_1_A"}},
		{names: []string{"NLLM", "NLLM_0_A"}},
	}
	absent := map[string]bool{"KFZW2_0_A": true}
	got := openNames([]string{"NFS2M", "KFPED_0_A", "KFPED_1_A", "NLL2M", "NLLM", "LAMFA", "KFZW2_0_A"},
		map[string]string{"NFS2M": "C", "KFPED_0_A": "S", "KFPED_1_A": "S", "NLL2M": "S", "NLLM": "C", "LAMFA": "D", "KFZW2_0_A": "D"},
		scored, absent, families, nil, nil)
	by := map[string]OpenName{}
	for _, n := range got {
		by[n.Name] = n
	}
	if by["NFS2M"].By != "NFSM" || by["KFPED_0_A"].By != "KFPED" || by["KFPED_1_A"].By != "KFPED" {
		t.Fatalf("pair and any %+v", by)
	}
	if by["NLL2M"].By != "NLL2M_0_A, NLL2M_1_A" {
		t.Fatalf("several %q", by["NLL2M"].By)
	}
	if by["NLLM"].By != "" || by["LAMFA"].By != "" {
		t.Fatalf("unmet %+v", by)
	}
	if !by["KFZW2_0_A"].Absent || by["KFZW2_0_A"].Note() != "  absent" {
		t.Fatalf("absent %+v", by["KFZW2_0_A"])
	}
	if by["NFS2M"].Note() != "  met by NFSM" {
		t.Fatalf("note %q", by["NFS2M"].Note())
	}
}

func TestTierNeedsEveryAxis(t *testing.T) {
	dims := map[string]int{"MAP": 2, "CURVE": 1}
	tierOf := map[string]string{"MAP": "D", "CURVE": "C", "LATER": "B"}
	x := &record.Axis{Addr: 0x10, Count: 4, Unit: "x"}
	partial := map[string]record.Map{
		"MAP":   {Name: "MAP", Unit: "x", X: x},
		"CURVE": {Name: "CURVE", Unit: "x", X: x},
	}
	if got := nameGrade(tierOf, nil, nil, tierHit(partial, dims, nil, nil)); got != "-" {
		t.Fatalf("map missing a row axis: %s", got)
	}
	full := map[string]record.Map{
		"MAP":   {Name: "MAP", Unit: "x", X: x, Y: &record.Axis{Count: 6}},
		"CURVE": {Name: "CURVE", Unit: "x", X: x},
	}
	if got := nameGrade(tierOf, nil, nil, tierHit(full, dims, nil, nil)); got != "C" {
		t.Fatalf("ordinal row axis: %s", got)
	}
	got := openNames([]string{"MAP", "CURVE"}, tierOf, partial, nil, nil, dims, nil)
	if len(got) != 1 || got[0].Name != "MAP" || got[0].Note() != "  axis" {
		t.Fatalf("open %+v", got)
	}
	raw := map[string]record.Map{"CURVE": {Name: "CURVE", X: x}}
	if got := nameGrade(tierOf, nil, nil, tierHit(raw, dims, nil, nil)); got != "-" {
		t.Fatalf("curve with no scale: %s", got)
	}
	open := openNames([]string{"CURVE"}, tierOf, raw, nil, nil, dims, nil)
	if len(open) != 1 || open[0].Note() != "  scale" {
		t.Fatalf("scale open %+v", open)
	}
	wide := record.Map{Name: "KFMIOP", X: x, Y: &record.Axis{Addr: 0x20, Unit: "y"}}
	if !scaled(wide) {
		t.Fatal("unset cell width")
	}
	img := []byte{1, 3, 2, 4}
	turned := map[string]record.Map{
		"MAP":   {Name: "MAP", Addr: needleBase, Unit: "x", X: &record.Axis{Addr: needleBase, Count: 4, Bits: 8, Unit: "x"}, Y: &record.Axis{Count: 6}},
		"CURVE": {Name: "CURVE", Unit: "x", X: x},
	}
	if got := nameGrade(tierOf, nil, nil, tierHit(turned, dims, nil, img)); got != "-" {
		t.Fatalf("turned axis: %s", got)
	}
	if _, ok := tunerMaps([]string{"MAP"}, dims, []record.Map{turned["MAP"]}, nil, img)["MAP"]; ok {
		t.Fatal("turned axis counted as a hit")
	}
	if !scaled(record.Map{Name: "CWLAMFAW", Bits: 8}) {
		t.Fatal("codeword")
	}
}

func TestDisagreements(t *testing.T) {
	rows := []refRow{{name: "KFZW", addr: 0x20}, {name: "LAMFA", addr: 0x30}}
	scored := map[string]record.Map{
		"KFZW":  {Name: "KFZW", Addr: needleBase + 0x10},
		"LAMFA": {Name: "LAMFA", Addr: needleBase + 0x30},
		"KRKTE": {Name: "KRKTE", Addr: needleBase + 0x40},
	}
	got := disagreements("a.bin", []string{"KFZW", "KRKTE", "LAMFA"}, scored, rows)
	if len(got) != 1 || got[0].Name != "KFZW" || got[0].Ours != 0x10 || !slices.Equal(got[0].XDF, []uint32{0x20}) {
		t.Fatalf("%+v", got)
	}
}

// modelJSON is a model JSON of the given origin with KRKTE at 0x10 and n-1
// other constants.
func modelJSON(origin string, n int) string {
	objs := []string{`{"key":"KRKTE","id":"KRKTE","shape":"value","address":"0x10"}`}
	for i := 1; i < n; i++ {
		objs = append(objs, fmt.Sprintf(`{"key":"EXTRA%d","id":"EXTRA%d","shape":"value","address":"0x%X"}`, i, i, 0x20+i))
	}
	return `{"schema":"xdfkit-model/1","provenance":{"format":"kp","origin":"` + origin + `"},"objects":[` + strings.Join(objs, ",") + `]}`
}

func TestLoadOracleKind(t *testing.T) {
	dir := t.TempDir()
	for origin, want := range map[string]string{"damos": damosXDF, "a2l": damosXDF, "handmade": handmadeXDF, "": handmadeXDF, "kp": "", "detected": "skip"} {
		p := filepath.Join(dir, "o"+origin+".json")
		if err := os.WriteFile(p, []byte(modelJSON(origin, 2)), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, rows, kind, prov, err := loadOracle(p)
		gotOrigin := originOf(prov)
		if want == "skip" {
			if err != nil || kind != "" || gotOrigin != origin {
				t.Fatalf("%q: %q %q %v", origin, kind, gotOrigin, err)
			}
			continue
		}
		if want == "" {
			if err == nil {
				t.Fatalf("%q: want an error", origin)
			}
			continue
		}
		if err != nil || kind != want || gotOrigin != origin || len(rows) != 2 {
			t.Fatalf("%q: %d %q %q %v", origin, len(rows), kind, gotOrigin, err)
		}
	}
	if _, _, _, kind, prov, err := loadOracle(""); err != nil || kind != "" || prov != nil {
		t.Fatalf("none: %q %v %v", kind, prov, err)
	}
}

func TestParseModel(t *testing.T) {
	b := []byte(`{"schema":"xdfkit-model/1","objects":[
{"key":"KFLDRQ2","id":"KFLDRQ2 (AR 27C02)","shape":"2d","address":"0x40","rows":4,"cols":6,
 "x":{"source":"image","stored":"absolute","address":"0x20","data":{"bits":16}},
 "y":{"source":"image","stored":"subtract","address":"0x30","data":{"bits":8}}},
{"key":"obj-2","id":"","description":"Kennlinie (KFX)","shape":"1d","address":"0x60","rows":1,"cols":3,
 "x":{"source":"editable","address":"0x58","data":{"bits":8}}},
{"key":"obj-3","id":"","description":"Codewort (CWDLSU)","shape":"value","address":"0x10"},
{"key":"obj-4","id":"","description":"Faktor (FKAT)","shape":"1d","address":"0x50","rows":1,"cols":3,
 "x":{"source":"ordinal"}}]}`)
	maps, axes, rows, prov, err := parseModel(b)
	if err != nil || prov != nil {
		t.Fatal(prov, err)
	}
	if len(maps) != 4 || maps[0] != (Map{Name: "KFLDRQ2", Addr: 0x40}) || maps[1] != (Map{Name: "KFX", Addr: 0x60}) ||
		maps[2] != (Map{Name: "CWDLSU", Addr: 0x10}) || maps[3] != (Map{Name: "FKAT", Addr: 0x50}) {
		t.Fatalf("maps %+v", maps)
	}
	if len(axes) != 2 || axes[0] != (Axis{Name: "KFLDRQ2", ID: "x", Addr: 0x20, Count: 6, Bits: 16}) ||
		axes[1] != (Axis{Name: "KFLDRQ2", ID: "y", Addr: 0x30, Count: 4, Bits: 8}) {
		t.Fatalf("axes %+v", axes)
	}
	if len(rows[0].axes) != 2 || len(rows[1].axes) != 0 || rows[2].axes != nil || len(rows[3].axes) != 0 {
		t.Fatalf("rows %+v", rows)
	}
}

func TestNameGrade(t *testing.T) {
	tierOf := map[string]string{"s": "S", "a": "A", "b": "B", "c": "C", "d": "D"}
	for _, tc := range []struct {
		hit  string
		want string
	}{
		{"sabcd", "S"}, {"abcd", "A"}, {"bcd", "B"}, {"cd", "C"}, {"d", "D"}, {"sabc", "-"}, {"sabd", "D"},
	} {
		got := nameGrade(tierOf, nil, nil, func(n string) (bool, bool) {
			ok := strings.Contains(tc.hit, n)
			return ok, ok
		})
		if got != tc.want {
			t.Errorf("hit %q: %s, want %s", tc.hit, got, tc.want)
		}
	}
	for hit, want := range map[string]string{"sabcdx": "S+", "sabcd": "S", "abcdx": "A"} {
		if got := nameGrade(tierOf, []string{"x"}, nil, func(n string) (bool, bool) {
			ok := strings.Contains(hit, n)
			return ok, ok
		}); got != want {
			t.Errorf("rest, hit %q: %s, want %s", hit, got, want)
		}
	}
	famOf := map[string]string{"d": "D", "v": "D", "c": "C", "b": "B", "a": "A", "s": "S"}
	fam := []family{{tier: "D", names: []string{"d", "v"}}}
	grade := func(located, absent string) string {
		return nameGrade(famOf, nil, fam, func(n string) (bool, bool) {
			loc := strings.Contains(located, n)
			abs := strings.Contains(absent, n)
			return loc || abs, loc
		})
	}
	for _, tc := range []struct{ rule, loc, abs, want string }{
		{"any", "dv", "", "D"}, {"any", "d", "", "D"}, {"any", "v", "", "D"}, {"any", "", "dv", "D"}, {"any", "", "d", "-"}, {"any", "", "", "-"},
		{"base", "dv", "", "D"}, {"base", "d", "", "D"}, {"base", "v", "", "-"}, {"base", "", "d", "D"}, {"base", "v", "d", "D"}, {"base", "", "v", "-"}, {"base", "", "", "-"},
	} {
		fam[0].rule = tc.rule
		if got := grade(tc.loc, tc.abs); got != tc.want {
			t.Errorf("%s loc %q abs %q: %s, want %s", tc.rule, tc.loc, tc.abs, got, tc.want)
		}
	}
	pairOf := map[string]string{"p": "D", "a": "D", "b": "D", "c": "C"}
	pair := []family{{tier: "D", names: []string{"p", "a", "b"}, rule: config.RuleBoth}}
	pairGrade := func(located, absent string) string {
		return nameGrade(pairOf, nil, pair, func(n string) (bool, bool) {
			loc := strings.Contains(located, n)
			abs := strings.Contains(absent, n)
			return loc || abs, loc
		})
	}
	for _, tc := range []struct{ loc, abs, want string }{
		{"p", "", "D"}, {"ab", "", "D"}, {"pab", "", "-"}, {"a", "", "-"}, {"b", "", "-"},
		{"pa", "", "-"}, {"pb", "", "-"}, {"", "pab", "D"}, {"", "p", "-"}, {"", "", "-"},
	} {
		if got := pairGrade(tc.loc, tc.abs); got != tc.want {
			t.Errorf("pair loc %q abs %q: %s, want %s", tc.loc, tc.abs, got, tc.want)
		}
	}
}

func TestLoadNames(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	blocks := map[string][]string{"b1": {"1"}, "b2": {"2"}}
	write("names/tuner.yaml", "tiers:\n  D:\n    0: [MLHFM]\n    2: [KFZW]\n")
	write("names/absent.yaml", "absent: {}\n")
	write("names/cb.yaml", "block: b1\nnames:\n  0: [KRKTE]\n  1: [MLHFM]\n  2: [LAMFA]\n")
	l, err := loadNames(dir, blocks)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.forBlock("b1"); !slices.Equal(got, []string{"KFZW", "MLHFM", "KRKTE", "LAMFA"}) {
		t.Fatalf("b1 %v", got)
	}
	if got := l.forBlock("b2"); !slices.Equal(got, l.tuner) {
		t.Fatalf("b2 %v", got)
	}
	if l.dims["MLHFM"] != 0 || l.dims["LAMFA"] != 2 || l.tier["KFZW"] != "D" {
		t.Fatalf("dims %v tier %v", l.dims, l.tier)
	}
	write("names/cb.yaml", "block: b1\nnames:\n  0: [KRKTE, KRKTE]\n")
	if _, err := loadNames(dir, blocks); err == nil {
		t.Fatal("repeated name accepted")
	}
	write("names/tuner.yaml", "tiers:\n  Z:\n    0: [MLHFM]\n")
	if _, err := loadNames(dir, blocks); err == nil {
		t.Fatal("unknown tier accepted")
	}
	write("names/tuner.yaml", "tiers:\n  D:\n    0: [MLHFM]\n")
	write("names/cb.yaml", "block: nope\nnames:\n  0: [KRKTE]\n")
	if _, err := loadNames(dir, blocks); err == nil {
		t.Fatal("unknown block accepted")
	}
}

func TestSetFamilies(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "parity")
	blocks, err := loadBlocks()
	if err != nil {
		t.Fatal(err)
	}
	lists, err := loadNames(dir, blocks)
	if err != nil {
		t.Fatal(err)
	}
	if len(lists.any) != 10 {
		t.Fatalf("%d families", len(lists.any))
	}
	by := map[string]family{}
	for _, f := range lists.any {
		by[f.names[0]] = f
	}
	if by["KFPED"].rule != config.RuleBoth || by["KFPED"].tier != "S" || by["KFPEDR"].tier != "S" {
		t.Fatalf("pedal %+v %+v", by["KFPED"], by["KFPEDR"])
	}
	if by["KFZW2"].rule != config.RuleAny || by["KFZWOP"].rule != config.RuleBase || by["CLAATS"].rule != config.RuleBase || by["CLAHSH"].rule != config.RuleBase || by["KFZW2"].tier != "D" || by["KFZWOP"].tier != "D" || by["NLLM"].tier != "C" || by["NLL2M"].tier != "S" || by["NFSM"].tier != "C" || by["VMAXNB"].tier != "D" {
		t.Fatalf("any %+v", by)
	}
}

func TestConfidenceSkipFile(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "parity")
	skip, err := loadConfidenceSkip(dir)
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := loadBlocks()
	if err != nil {
		t.Fatal(err)
	}
	lists, err := loadNames(dir, blocks)
	if err != nil {
		t.Fatal(err)
	}
	tuner := lists.tuner
	have := map[string]struct{}{}
	for _, n := range tuner {
		have[n] = struct{}{}
	}
	if len(skip) == 0 {
		t.Fatal("empty skip")
	}
	for n := range skip {
		if _, ok := have[n]; !ok {
			t.Errorf("%s is not a tuner name", n)
		}
	}
}

func TestLayoutBlocks(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "parity")
	blocks, err := loadBlocks()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadLayoutOrder(blocks); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "needles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	ns, err := needle.Parse(raw, "needles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var variants []needle.Needle
	for _, n := range ns {
		if len(n.Pats) == 0 {
			variants = append(variants, needle.Needle{Pattern: n.Pattern, Mask: n.Mask})
		}
		for i := range n.Pats {
			variants = append(variants, needle.Needle{Pattern: n.Pats[i], Mask: n.Masks[i]})
		}
	}

	bins, err := ecucorpus.Open(t).List(filepath.Join(dir, "images.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	hits := map[string][]bool{}
	members := map[string][]string{}
	count := make([]int, len(variants))
	nBlock := 0
	var mu sync.Mutex
	t.Run("images", func(t *testing.T) {
		for _, b := range bins {
			t.Run(filepath.Base(b), func(t *testing.T) {
				t.Parallel()
				img, err := os.ReadFile(b)
				if err != nil {
					t.Fatal(err)
				}
				stem := strings.TrimSuffix(filepath.Base(b), ".bin")
				fam, _, err := config.RomFamily(img)
				if err != nil {
					t.Fatal(err)
				}
				if fam != "" {
					return
				}
				res, err := generate.Generate(generate.Options{Image: img, ImageName: filepath.Base(b), Scale: "off"})
				if err != nil {
					t.Fatal(err)
				}
				blk := res.Layout
				if blk == "" {
					return
				}
				if _, ok := blocks[blk]; !ok {
					t.Fatalf("%s: layout %q is not a catalog block", stem, blk)
				}
				h := make([]bool, len(variants))
				for i, v := range variants {
					if len(v.Find(img)) > 0 {
						h[i] = true
					}
				}
				mu.Lock()
				nBlock++
				for i, ok := range h {
					if ok {
						count[i]++
					}
				}
				hits[stem] = h
				members[blk] = append(members[blk], stem)
				mu.Unlock()
			})
		}
	})
	varying := func(stem string) map[int]bool {
		out := map[int]bool{}
		for i, ok := range hits[stem] {
			if ok && count[i] < nBlock {
				out[i] = true
			}
		}
		return out
	}

	for label, stems := range members {
		var core map[int]bool
		for _, stem := range stems {
			v := varying(stem)
			if core == nil {
				core = v
				continue
			}
			for i := range core {
				if !v[i] {
					delete(core, i)
				}
			}
		}
		if len(stems) > 1 && len(core) == 0 {
			t.Errorf("%s: members share no varying needle", label)
		}
	}
}

func TestBenchmarkParity(t *testing.T) {
	rep, err := Run(filepath.Join("..", "..", "testdata", "parity"), ecucorpus.Open(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.ME7Info) == 0 || len(rep.ME7Info) != len(rep.Tuner) {
		t.Fatalf("benchmark %d tuner %d", len(rep.ME7Info), len(rep.Tuner))
	}
	mem, err := loadMemory(filepath.Join("..", "..", "testdata", "parity"))
	if err != nil || len(mem.stages) == 0 {
		t.Fatal(err)
	}
	want := len(mem.all.names)
	tuner := map[string]Image{}
	for _, im := range rep.Tuner {
		tuner[strings.TrimSuffix(im.Name, ".bin")] = im
	}
	for _, im := range rep.ME7Info {
		if im.Total != want {
			t.Errorf("%s benchmark %s", im.Name, im.Fraction)
		}
		if im.Corpus.Total == 0 {
			t.Errorf("%s corpus empty", im.Name)
		}
	}
	// KFFLLDE is absent on the 05A image and open on the 1.8T. The hit count is not part of this.
	na, i4 := tuner["006410010A0-0000"], tuner["06A906032DL-0006"]
	if na.Name == "" || !markedAbsent(na, "KFFLLDE") {
		t.Fatalf("05A %s absent %v", na.Name, markedAbsent(na, "KFFLLDE"))
	}
	// A romsys family with geometry is graded like a layout block.
	if me72 := tuner["0261204790-67303621"]; !markedAbsent(me72, "KFFLLDE") {
		t.Fatalf("ME7.2 %q KFFLLDE not absent", me72.Name)
	}
	if i4.Name == "" || markedAbsent(i4, "KFFLLDE") {
		t.Fatalf("1.8T %s", i4.Name)
	}
}

func markedAbsent(im Image, name string) bool {
	for _, n := range im.Open {
		if n.Name == name {
			return n.Absent
		}
	}
	return false
}

func TestFraction(t *testing.T) {
	if (Fraction{1, 4}).String() != "25.0% (1/4)" {
		t.Fatal((Fraction{1, 4}).String())
	}
	if (Fraction{}).String() != "0.0% (0/0)" {
		t.Fatal((Fraction{}).String())
	}
}

func TestRAMGrade(t *testing.T) {
	mem, err := loadMemory(filepath.Join("..", "..", "testdata", "parity"))
	if err != nil {
		t.Fatal(err)
	}
	if len(mem.stages) != 4 || mem.stages[0].names[0] != "nmot_w" || len(mem.all.names) != 232 {
		t.Fatalf("stages %+v bench %d all %d", mem.stages, len(mem.bench.names), len(mem.all.names))
	}
	if g := ramGrade(mem, nil, nil); g != "-" {
		t.Fatalf("open %q", g)
	}
	s := mem.stages[0]
	names := append(append([]string{}, s.names...), s.any[0][0], s.any[1][0])
	var items []record.Item
	for _, n := range names[1:] {
		items = append(items, record.Item{Name: n, Addr: 0x10, ResultType: 1})
	}
	if g := ramGrade(mem, ramAddrs(items), nil); g != "-" {
		t.Fatalf("partial %q", g)
	}
	items = append(items, record.Item{Name: names[0], Addr: 0x10, ResultType: 1})
	located := ramAddrs(items)
	if g := ramGrade(mem, located, nil); g != "D" {
		t.Fatalf("stage 1 %q", g)
	}
	full := locateStages(mem.stages)
	if g := ramGrade(mem, full, nil); g != "B" {
		t.Fatalf("stages %q", g)
	}
	for _, n := range mem.bench.names {
		if len(full[n]) == 0 {
			full[n] = map[uint32]struct{}{0x10: {}}
		}
	}
	if g := ramGrade(mem, full, nil); g != "S" {
		t.Fatalf("bench %q", g)
	}
	for _, n := range mem.stages[3].names {
		delete(full, n)
	}
	if g := ramGrade(mem, full, nil); g != "A" {
		t.Fatalf("without torque %q", g)
	}
	i4 := mem.absentHW(mem.geom["24BCD"])
	if !i4["wkr_7"] || !i4["fzabg_w_7"] || !i4["te2_w"] || !i4["fr2_w"] || !i4["lamsoni2_w"] || !i4["usvk2"] || i4["lamsoni_w"] || i4["usvk"] || i4["wkr_3"] || i4["fzabg_w_3"] || i4["ldtv"] || i4["pvdks_w"] || i4["rlmx_w"] {
		t.Fatalf("1.8T %v", i4)
	}
	n22 := mem.absentHW(mem.geom["22N"])
	if !n22["lamsoni_w"] || !n22["uulsuv_w"] || !n22["usvkk_w"] || !n22["dynlsu2_w"] || n22["usvk"] || n22["usvk2"] || n22["lamsbg_w"] || n22["te_w"] {
		t.Fatalf("22N narrow %v", n22)
	}
	for n := range i4 {
		delete(full, n)
	}
	if g := ramGrade(mem, full, i4); g != "A" {
		t.Fatalf("1.8T grade %q", g)
	}
	v8 := mem.absentHW(mem.geom["05A"])
	if v8["wkr_7"] || v8["ti_b2"] || !v8["plsol_w"] || !v8["pvdks_w"] || !v8["rlmx_w"] {
		t.Fatalf("4.2 %v", v8)
	}
	i5 := mem.absentHW(mem.geom["S11038"])
	if i5["wkr_4"] || !i5["wkr_5"] || !i5["ti_b2"] || !i5["plsol_w"] || !i5["pvdks_w"] || !i5["rlmx_w"] {
		t.Fatalf("07K %v", i5)
	}
	items = append(items, record.Item{Name: names[0], Addr: 0x20, ResultType: 1})
	if g := ramGrade(mem, ramAddrs(items), nil); g != "-" {
		t.Fatalf("second address %q", g)
	}
}

func locateStages(stages []ramStage) map[string]map[uint32]struct{} {
	var items []record.Item
	for _, s := range stages {
		for _, n := range s.names {
			items = append(items, record.Item{Name: n, Addr: 0x10, ResultType: 1})
		}
		for _, fam := range s.any {
			items = append(items, record.Item{Name: fam[0], Addr: 0x10, ResultType: 1})
		}
	}
	return ramAddrs(items)
}

func TestScoredShape(t *testing.T) {
	path, err := ecucorpus.Open(t).Path("4Z7907551R-0003")
	if err != nil {
		t.Fatal(err)
	}
	img, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, maps, _, _, err := generateImage("4Z7907551R-0003", img)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]record.Axis{"LDRXN": {Addr: 0x2845A, Count: 16, Bits: 16}, "LDRQ0DY": {Addr: 0x100B7, Count: 16, Bits: 8}}
	for _, m := range maps {
		if w, ok := want[m.Name]; ok {
			if m.X == nil || m.X.Addr != w.Addr || m.X.Count != w.Count || m.X.Bits != w.Bits {
				t.Errorf("%s X %+v, want %+v", m.Name, m.X, w)
			}
			delete(want, m.Name)
		}
	}
	if len(want) > 0 {
		t.Errorf("not scored: %v", want)
	}
}
