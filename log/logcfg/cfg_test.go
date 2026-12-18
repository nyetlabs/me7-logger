package logcfg

import "testing"

func TestParse(t *testing.T) {
	text := "; comment\nECUCharacteristics = m.ecu\nSamplesPerSecond = 20\n\nnmot\nrl {EngineLoad}\n"
	f, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if f.ECU != "m.ecu" || f.SamplesPerSecond != 20 || len(f.Vars) != 2 {
		t.Fatalf("%+v", f)
	}
	if f.Vars[1].Name != "rl" || f.Vars[1].Alias != "EngineLoad" {
		t.Fatalf("%+v", f.Vars[1])
	}
	semi, err := Parse("nmot            ;EngineSpeed                         ; comment\nrl_w            ;                                     ;\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(semi.Vars) != 2 || semi.Vars[0].Name != "nmot" || semi.Vars[0].Alias != "EngineSpeed" || semi.Vars[1].Name != "rl_w" || semi.Vars[1].Alias != "" {
		t.Fatalf("%+v", semi.Vars)
	}
	g, err := Parse("[Configuration]\n[LogVariables]\n@Boost\n@ Fuel\nnmot\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Vars) != 1 || g.Vars[0].Name != "nmot" || len(g.Groups) != 2 || g.Groups[0] != "Boost" || g.Groups[1] != "Fuel" {
		t.Fatalf("%+v", g)
	}
	if _, err := Parse("SamplesPerSecond = 0\n"); err == nil {
		t.Fatal("expected range error")
	}
}
